"""Bounded server-side Telegram resale trial runner (plan 6.2.2/6.2.3).

Default mode is a dry run: it prints the exact trial plan and exits 0
without constructing a client or touching the network.  ``--live``
requires every guard below and refuses (exit 2, zero network) when any
is missing:

- ``LOCHIN_TRIAL_CONFIRM=1`` in the environment;
- an explicit session source: ``--session broker`` (loopback broker
  URL, subject id, envelope path, ``LOCHIN_CUSTODY_TOKEN`` of at least
  32 chars) or ``--session memory`` (API credentials plus a session
  string, each from the environment or an external file -- this runner
  never performs an interactive login);
- explicit ``--max-collections`` and ``--max-pages`` bounds;
- ``--output`` inside ``--results-dir`` (exclusive create).

Live behaviour: resale pages come from
``lochin_tg_ingest.resale_adapter.ResalePageSource`` (shared 1 rps
token bucket, one request in flight, adapter-enforced).  Only
aggregates are accumulated and written: per-collection page/listing
counts, distinct counts, typed error counts, coverage-gap estimate
inputs, wall time and achieved start rate.  Listings themselves are
never written, and no session material, custody token, API secret or
raw TL payload can enter the report (all messages are static strings).
A flood wait stops the whole trial with a typed summary and no retry;
other per-collection errors are isolated; page, listings and seconds
caps are hard stops.  SIGINT (or an injected stop) still writes the
aggregate summary.

Exit codes: 0 = dry-run plan printed, or live trial completed;
2 = refused before any network use; 3 = live trial stopped early
(flood wait, interruption, time/listings cap) with report written.
"""

import argparse
import asyncio
import datetime as dt
import json
import math
import os
import re
import signal
import subprocess
import sys
import threading
import time
import urllib.parse
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))

from lochin_tg_ingest.resale_adapter import (  # noqa: E402
    BrokerSessionProvider,
    MemorySessionProvider,
    ResaleAdapterError,
    ResaleConfigError,
    ResaleFloodWaitError,
    ResalePageSource,
    ResaleProtocolError,
    ResaleSanitizationError,
    ResaleSourceError,
    ResaleTimeoutError,
    ResaleValidationError,
    TelethonResaleClient,
    DEFAULT_PAGE_SIZE,
    MAX_PAGE_SIZE,
)

MAX_RPS = 1.0
DEFAULT_MAX_LISTINGS = 20000
DEFAULT_MAX_SECONDS = 900.0
_CONFIRM_ENV = "LOCHIN_TRIAL_CONFIRM"
_TOKEN_ENV = "LOCHIN_CUSTODY_TOKEN"
_SESSION_ENV = "LOCHIN_TELEGRAM_SESSION_STRING"
_CODE_VERSION_ENV = "LOCHIN_TRIAL_CODE_VERSION"
_GIFT_ID = re.compile(r"[1-9][0-9]{0,18}")
_SLUG_PREFIX = re.compile(r"[A-Za-z][A-Za-z0-9]*")
_API_HASH = re.compile(r"[0-9a-f]{32}")
_UUID4 = re.compile(r"^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")
_LOOPBACK_HOSTS = ("127.0.0.1", "localhost", "::1")
_MAX_COLLECTIONS_FILE_BYTES = 1024 * 1024
_MAX_SNAPSHOT_BYTES = 16 * 1024 * 1024
_MAX_SECRET_FILE_BYTES = 4096
_MAX_COLLECTIONS = 10000


class TrialConfigError(ValueError):
    """Refused trial configuration. Messages are static; never echo secrets."""


# --- small validators (static messages only) --------------------------------


def _valid_gift_id(value):
    if not isinstance(value, str) or _GIFT_ID.fullmatch(value) is None:
        raise TrialConfigError("gift_id must be a canonical positive decimal string")
    if int(value) > (1 << 63) - 1:
        raise TrialConfigError("gift_id must be a canonical positive decimal string")
    return value


def _valid_slug_prefix(value):
    if not isinstance(value, str) or len(value) > 200 or _SLUG_PREFIX.fullmatch(value) is None:
        raise TrialConfigError("slug_prefix must be an observed slug prefix (case preserved)")
    return value


def _clean_secret_text(value):
    return (isinstance(value, str) and bool(value)
            and not any(c.isspace() or ord(c) < 0x20 or ord(c) == 0x7f for c in value))


def _loopback_ok(url):
    if not isinstance(url, str) or not url:
        return False
    if any(c.isspace() or ord(c) < 0x20 or ord(c) == 0x7f for c in url):
        return False
    try:
        parts = urllib.parse.urlsplit(url)
        parts.port
    except ValueError:
        return False
    return (parts.scheme == "http" and parts.username is None and parts.password is None
            and parts.hostname in _LOOPBACK_HOSTS
            and parts.path in ("", "/") and not parts.query and not parts.fragment)


def _read_bounded(path, limit):
    try:
        resolved = Path(path).resolve()
    except (OSError, RuntimeError):
        raise TrialConfigError("input file is unavailable") from None
    try:
        with resolved.open("rb") as stream:
            raw = stream.read(limit + 1)
    except OSError:
        raise TrialConfigError("input file is unavailable") from None
    if len(raw) > limit:
        raise TrialConfigError("input file exceeds its byte budget")
    return raw


def _read_external_secret(path):
    """Secret files must live outside the source checkout (probe rule)."""
    try:
        resolved = Path(path).resolve()
    except (OSError, RuntimeError):
        raise TrialConfigError("secret file is unavailable") from None
    if resolved.is_relative_to(ROOT):
        raise TrialConfigError("secret file must live outside the source checkout")
    raw = _read_bounded(resolved, _MAX_SECRET_FILE_BYTES)
    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError:
        raise TrialConfigError("secret file is malformed") from None
    return text.rstrip("\r\n")


def _load_json_file(path, limit):
    raw = _read_bounded(path, limit)
    try:
        return json.loads(raw.decode("utf-8"))
    except (ValueError, UnicodeDecodeError):
        raise TrialConfigError("input file is not valid JSON") from None


# --- collection and snapshot inputs ------------------------------------------


def _parse_collection_rows(rows):
    if not isinstance(rows, list) or len(rows) > _MAX_COLLECTIONS:
        raise TrialConfigError("collections must be a bounded list")
    out, seen = [], set()
    for row in rows:
        if not isinstance(row, dict) or set(row) != {"gift_id", "slug_prefix"}:
            raise TrialConfigError("each collection needs exactly gift_id and slug_prefix")
        gift_id = _valid_gift_id(row["gift_id"])
        prefix = _valid_slug_prefix(row["slug_prefix"])
        if gift_id in seen:
            raise TrialConfigError("duplicate gift_id in collections input")
        seen.add(gift_id)
        out.append({"gift_id": gift_id, "slug_prefix": prefix})
    return out


def load_collections(path=None, cli_rows=()):
    collections = []
    if path is not None:
        data = _load_json_file(path, _MAX_COLLECTIONS_FILE_BYTES)
        if isinstance(data, dict):
            if set(data) != {"schema_version", "collections"} or data["schema_version"] != 1:
                raise TrialConfigError("collections file shape is unsupported")
            collections.extend(_parse_collection_rows(data["collections"]))
        else:
            collections.extend(_parse_collection_rows(data))
    if cli_rows:
        parsed = []
        for item in cli_rows:
            gift_id, sep, prefix = item.partition(":")
            if not sep:
                raise TrialConfigError("each --collection must be GIFT_ID:SLUG_PREFIX")
            parsed.append({"gift_id": _valid_gift_id(gift_id),
                           "slug_prefix": _valid_slug_prefix(prefix)})
        merged = {row["gift_id"] for row in collections}
        for row in parsed:
            if row["gift_id"] in merged:
                raise TrialConfigError("duplicate gift_id in collections input")
            merged.add(row["gift_id"])
            collections.append(row)
    return collections


def load_snapshot(path):
    """Map gift_id -> {issued, known(set)}; malformed input fails closed."""
    if path is None:
        return None
    data = _load_json_file(path, _MAX_SNAPSHOT_BYTES)
    if not isinstance(data, dict) or set(data) != {"schema_version", "collections"} \
            or data["schema_version"] != 1 or not isinstance(data["collections"], list):
        raise TrialConfigError("snapshot shape is unsupported")
    out = {}
    for row in data["collections"]:
        if not isinstance(row, dict) or set(row) != {"gift_id", "issued", "known_nums"}:
            raise TrialConfigError("snapshot collection shape is unsupported")
        gift_id = _valid_gift_id(row["gift_id"])
        if gift_id in out:
            raise TrialConfigError("duplicate gift_id in snapshot")
        issued = row["issued"]
        if issued is not None and (type(issued) is not int or not 0 <= issued <= 0xFFFFFFFF):
            raise TrialConfigError("snapshot issued supply is malformed")
        known = row["known_nums"]
        if not isinstance(known, list) or len(known) > 1000000 \
                or any(type(n) is not int or not 1 <= n <= 0xFFFFFFFF for n in known):
            raise TrialConfigError("snapshot known_nums are malformed")
        out[gift_id] = {"issued": issued, "known": set(known)}
    return out


def coverage_for(gift_id, observed_nums, snapshot):
    """Mirror libs/completeness gap inputs; null denominator stays unavailable."""
    observed = {n for n in observed_nums if type(n) is int and n >= 1}
    entry = snapshot.get(gift_id) if snapshot else None
    if entry is None or entry["issued"] is None:
        return {"status": "denominator_unavailable", "issued": None,
                "snapshot_known_distinct": None, "observed_distinct": len(observed),
                "known_after_distinct": None, "coverage_gap_estimate": None}
    issued = entry["issued"]
    known_in_supply = {n for n in entry["known"] if 1 <= n <= issued}
    known_after = known_in_supply | {n for n in observed if n <= issued}
    return {"status": "available", "issued": issued,
            "snapshot_known_distinct": len(known_in_supply),
            "observed_distinct": len(observed),
            "known_after_distinct": len(known_after),
            "coverage_gap_estimate": max(issued - len(known_after), 0)}


# --- credential / session resolution (values never echoed) --------------------


def _valid_api_credentials(api_id, api_hash):
    ok_id = (type(api_id) is int and 1 <= api_id <= 9_999_999_999) or \
        (isinstance(api_id, str) and re.fullmatch(r"[1-9][0-9]{0,9}", api_id) is not None)
    if not ok_id or not isinstance(api_hash, str) or _API_HASH.fullmatch(api_hash) is None:
        raise TrialConfigError("Telegram application credentials are unavailable or malformed")
    return int(api_id), api_hash


def resolve_api_credentials(args, environ):
    if getattr(args, "credentials_file", None):
        # External file must not live inside the checkout (probe rule);
        # check before reading so a checkout path is never opened as secrets.
        try:
            resolved = Path(args.credentials_file).resolve()
        except (OSError, RuntimeError):
            raise TrialConfigError("credentials file is unavailable") from None
        if resolved.is_relative_to(ROOT):
            raise TrialConfigError("credentials file must live outside the source checkout")
        data = _load_json_file(args.credentials_file, _MAX_COLLECTIONS_FILE_BYTES)
        telegram = data.get("telegram") if isinstance(data, dict) else None
        if not isinstance(data, dict) or data.get("schema_version") != 1 \
                or not isinstance(telegram, dict):
            raise TrialConfigError("Telegram application credentials are unavailable or malformed")
        return _valid_api_credentials(telegram.get("api_id"), telegram.get("api_hash"))
    api_id = environ.get(args.api_id_env)
    api_hash = environ.get(args.api_hash_env)
    if not api_id or not api_hash:
        raise TrialConfigError("Telegram application credentials are unavailable or malformed")
    return _valid_api_credentials(api_id, api_hash)


def resolve_memory_session_string(args, environ):
    if getattr(args, "session_string_file", None):
        value = _read_external_secret(args.session_string_file)
    else:
        value = environ.get(_SESSION_ENV, "")
    if not _clean_secret_text(value) or len(value) > 1024:
        raise TrialConfigError("memory-mode Telegram session string is unavailable")
    return value


def _custody_token_ok(environ):
    value = environ.get(_TOKEN_ENV, "")
    return _clean_secret_text(value) and 32 <= len(value) <= 512


# --- CLI -----------------------------------------------------------------------


def build_parser():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--live", action="store_true",
                        help="Run the bounded trial (default: dry-run plan only)")
    parser.add_argument("--session", choices=["broker", "memory"], default=None)
    parser.add_argument("--collections-file", type=Path, default=None)
    parser.add_argument("--collection", action="append", default=[],
                        metavar="GIFT_ID:SLUG_PREFIX",
                        help="Observed collection (repeatable)")
    parser.add_argument("--snapshot", type=Path, default=None,
                        help="Completeness-shape snapshot JSON (issued/known_nums)")
    parser.add_argument("--max-collections", type=int, default=None)
    parser.add_argument("--max-pages", type=int, default=None,
                        help="Per-collection page cap")
    parser.add_argument("--max-listings", type=int, default=DEFAULT_MAX_LISTINGS)
    parser.add_argument("--max-seconds", type=float, default=DEFAULT_MAX_SECONDS)
    parser.add_argument("--page-size", type=int, default=DEFAULT_PAGE_SIZE)
    parser.add_argument("--broker-url", default=None)
    parser.add_argument("--subject-id", default=None)
    parser.add_argument("--envelope-path", type=Path, default=None)
    parser.add_argument("--api-id-env", default="LOCHIN_TELEGRAM_API_ID")
    parser.add_argument("--api-hash-env", default="LOCHIN_TELEGRAM_API_HASH")
    parser.add_argument("--credentials-file", type=Path, default=None,
                        help="External probe-shape credentials JSON (outside checkout)")
    parser.add_argument("--session-string-file", type=Path, default=None,
                        help="External session-string file for memory mode (outside checkout)")
    parser.add_argument("--results-dir", type=Path, default=Path("results"))
    parser.add_argument("--output", type=Path, default=None)
    return parser


def _bounds_problems(args):
    problems = []
    if args.max_collections is None or type(args.max_collections) is not int \
            or not 1 <= args.max_collections <= 1000:
        problems.append("--max-collections must be explicit (1..1000)")
    if args.max_pages is None or type(args.max_pages) is not int \
            or not 1 <= args.max_pages <= 1000:
        problems.append("--max-pages must be explicit (1..1000)")
    if type(args.page_size) is not int or not 1 <= args.page_size <= MAX_PAGE_SIZE:
        problems.append("--page-size must be an integer between 1 and the adapter cap")
    if type(args.max_listings) is not int or args.max_listings < 1:
        problems.append("--max-listings must be a positive integer")
    if not isinstance(args.max_seconds, float) or not math.isfinite(args.max_seconds) \
            or args.max_seconds <= 0:
        problems.append("--max-seconds must be a positive number of seconds")
    return problems


def live_guard_reasons(args, environ, collections, snapshot):
    """All live-mode refusals, checked before any client construction."""
    reasons = []
    if environ.get(_CONFIRM_ENV) != "1":
        reasons.append("LOCHIN_TRIAL_CONFIRM=1 is required for --live")
    reasons.extend(_bounds_problems(args))
    if not collections:
        reasons.append("at least one collection is required (--collections-file or --collection)")
    if args.session is None:
        reasons.append("--session must be explicit (broker or memory)")
    elif args.session == "broker":
        if not _loopback_ok(args.broker_url):
            reasons.append("--broker-url must be a loopback http origin")
        if not isinstance(args.subject_id, str) or _UUID4.fullmatch(args.subject_id) is None:
            reasons.append("--subject-id must be a UUIDv4 custody subject")
        if args.envelope_path is None:
            reasons.append("--envelope-path is required for broker mode")
        if not _custody_token_ok(environ):
            reasons.append("LOCHIN_CUSTODY_TOKEN (>=32 chars) is required for broker mode")
    else:  # memory
        if args.session_string_file is None and not environ.get(_SESSION_ENV):
            reasons.append("memory mode requires a session string (env or external file)")
    try:
        resolve_api_credentials(args, environ)
    except TrialConfigError:
        reasons.append("Telegram API credentials are unavailable (env or external file)")
    if args.session == "memory" and args.session_string_file is not None:
        try:
            resolve_memory_session_string(args, environ)
        except TrialConfigError:
            reasons.append("memory-mode Telegram session string is unavailable")
    if args.output is None:
        reasons.append("--output is required for --live")
    else:
        try:
            inside = args.output.resolve().is_relative_to(args.results_dir.resolve())
            exists = args.output.resolve().exists()
        except (OSError, RuntimeError):
            inside, exists = False, False
        if not inside:
            reasons.append("--output must be under --results-dir")
        elif exists:
            reasons.append("--output already exists; choose a new report path")
    return reasons


def bounded_collections(collections, max_collections):
    if max_collections is None:
        return list(collections), False
    return list(collections[:max_collections]), len(collections) > max_collections


def build_plan(args, collections, snapshot):
    planned, truncated = bounded_collections(collections, args.max_collections)
    return {
        "schema_version": 1,
        "kind": "tg-live-trial-plan",
        "mode": "dry-run",
        "network": "none",
        "client_constructed": False,
        "session_mode": args.session,
        "collections": planned,
        "collections_truncated": truncated,
        "limits": {
            "max_collections": args.max_collections,
            "max_pages_per_collection": args.max_pages,
            "max_listings_total": args.max_listings,
            "max_seconds": args.max_seconds,
            "page_size": args.page_size,
        },
        "pacing": {"max_rps": MAX_RPS, "one_in_flight": True},
        "snapshot": "supplied" if snapshot is not None else "absent",
        "coverage_without_snapshot": "denominator_unavailable",
        "output": str(args.output) if args.output else None,
        "results_dir": str(args.results_dir),
        "live_requirements": [
            "LOCHIN_TRIAL_CONFIRM=1",
            "--session broker|memory (explicit)",
            "--max-collections and --max-pages (explicit)",
            "--output under --results-dir (new file)",
        ],
    }


# --- live source construction (lazy Telethon; live path only) ------------------


def _memory_client(api_id, api_hash, session_string):
    from telethon import TelegramClient
    from telethon.sessions import StringSession

    import logging
    logger = logging.getLogger("lochin.tg_ingest.trial")
    logger.handlers = [logging.NullHandler()]
    logger.propagate = False
    session = StringSession(session_string)
    try:
        session.save_entities = False
    except Exception:
        pass
    return TelegramClient(
        session, api_id, api_hash,
        receive_updates=False, request_retries=0, connection_retries=0,
        auto_reconnect=False, flood_sleep_threshold=0, timeout=15,
        base_logger=logger)


def build_live_source(args, environ, monotonic=None, sleep=None, wall_now=None):
    api_id, api_hash = resolve_api_credentials(args, environ)
    if args.session == "broker":
        provider = BrokerSessionProvider(
            base_url=args.broker_url, subject_id=args.subject_id,
            envelope_path=args.envelope_path, api_id=api_id, api_hash=api_hash)
    else:
        session_string = resolve_memory_session_string(args, environ)
        try:
            raw = _memory_client(api_id, api_hash, session_string)
        finally:
            session_string = None
        provider = MemorySessionProvider(TelethonResaleClient(raw))
    return ResalePageSource(session_provider=provider, max_rps=MAX_RPS,
                            monotonic=monotonic, sleep=sleep, wall_now=wall_now)


def code_version(environ):
    override = environ.get(_CODE_VERSION_ENV)
    if override and _clean_secret_text(override) and len(override) <= 64:
        return override
    try:
        proc = subprocess.run(["git", "rev-parse", "--short", "HEAD"], cwd=str(ROOT),
                              capture_output=True, text=True, timeout=5)
        value = proc.stdout.strip()
        if proc.returncode == 0 and re.fullmatch(r"[0-9a-f]{7,40}", value):
            return value
    except (OSError, subprocess.SubprocessError):
        pass
    return "uncommitted"


# --- the bounded trial (aggregates only) ----------------------------------------


def _error_kind(exc):
    if isinstance(exc, ResaleFloodWaitError):
        return "flood_wait"
    if isinstance(exc, ResaleTimeoutError):
        return "timeout"
    if isinstance(exc, ResaleProtocolError):
        return "protocol"
    if isinstance(exc, ResaleSanitizationError):
        return "sanitization"
    if isinstance(exc, ResaleValidationError):
        return "validation"
    if isinstance(exc, ResaleSourceError):
        return "source"
    return "source"


def _iso_z(value):
    return value.isoformat(timespec="seconds").replace("+00:00", "Z")


async def _maybe_await(func):
    result = func()
    if asyncio.iscoroutine(result):
        await result


async def run_trial(source, collections, *, max_pages, max_listings, max_seconds,
                    page_size, snapshot, monotonic, wall_now, stop_requested=None,
                    session_mode=None, code_ver="uncommitted"):
    """Probe each collection sequentially; accumulate aggregates only.

    Listings are counted and their nums folded into coverage inputs in
    memory, then discarded -- nothing listing-shaped is retained.
    """
    monotonic = monotonic or time.monotonic
    wall_now = wall_now or (lambda: dt.datetime.now(dt.UTC))
    stop_requested = stop_requested or (lambda: False)
    started_at = wall_now()
    start = float(monotonic())
    rows = []
    starts = []
    totals = {"pages_fetched": 0, "listings_seen": 0, "distinct_listings": 0,
              "errors_by_kind": {}}
    outcome = "completed"
    stopped = False
    disconnect = "not_attempted"

    def bump(kind):
        totals["errors_by_kind"][kind] = totals["errors_by_kind"].get(kind, 0) + 1

    try:
        try:
            await _maybe_await(source.connect)
        except Exception:
            outcome = "unavailable"
            stopped = True
        for collection in collections:
            gift_id = collection["gift_id"]
            prefix = collection["slug_prefix"]
            row = {"gift_id": gift_id, "slug_prefix": prefix, "pages_fetched": 0,
                   "listings_seen": 0, "distinct_listings": 0,
                   "errors_by_kind": {}, "outcome": "not_run", "wait_seconds": None}
            observed_nums = set()
            seen_slugs = set()
            rows.append(row)
            if stopped:
                row["coverage"] = coverage_for(gift_id, observed_nums, snapshot)
                continue
            offset = ""
            row["outcome"] = "completed"
            while True:
                if stop_requested():
                    row["outcome"], outcome, stopped = "interrupted", "interrupted", True
                    break
                if float(monotonic()) - start >= float(max_seconds):
                    row["outcome"] = "time_budget_stopped"
                    outcome, stopped = "time_budget_stopped", True
                    break
                if row["pages_fetched"] >= max_pages:
                    row["outcome"] = "page_cap"
                    break
                # Sample the page time at return in the finally below:
                # the bucket may sleep inside resale_page, so a pre-call
                # sample would understate the true start spacing.
                try:
                    page = await source.resale_page(gift_id, offset, page_size)
                except ResaleFloodWaitError as exc:
                    row["errors_by_kind"]["flood_wait"] = \
                        row["errors_by_kind"].get("flood_wait", 0) + 1
                    bump("flood_wait")
                    row["outcome"] = "flood_wait_stopped"
                    row["wait_seconds"] = int(exc.seconds)
                    outcome, stopped = "flood_wait_stopped", True
                    break
                except asyncio.CancelledError:
                    row["outcome"], outcome, stopped = "interrupted", "interrupted", True
                    break
                except ResaleAdapterError as exc:
                    kind = _error_kind(exc)
                    row["errors_by_kind"][kind] = row["errors_by_kind"].get(kind, 0) + 1
                    bump(kind)
                    row["outcome"] = "error"
                    break
                except Exception:
                    row["errors_by_kind"]["source"] = row["errors_by_kind"].get("source", 0) + 1
                    bump("source")
                    row["outcome"] = "error"
                    break
                finally:
                    starts.append(float(monotonic()))
                row["pages_fetched"] += 1
                totals["pages_fetched"] += 1
                mismatch = False
                for listing in page["listings"]:
                    row["listings_seen"] += 1
                    totals["listings_seen"] += 1
                    slug = listing.get("slug", "")
                    if slug in seen_slugs:
                        continue
                    seen_slugs.add(slug)
                    if not slug.startswith(prefix + "-"):
                        mismatch = True
                    num = listing.get("num")
                    if type(num) is int:
                        observed_nums.add(num)
                row["distinct_listings"] = len(seen_slugs)
                if mismatch:
                    row["errors_by_kind"]["protocol"] = \
                        row["errors_by_kind"].get("protocol", 0) + 1
                    bump("protocol")
                    row["outcome"] = "error"
                    break
                if totals["listings_seen"] >= max_listings:
                    row["outcome"] = "listings_cap"
                    outcome, stopped = "listings_cap_stopped", True
                    break
                if not page["has_more"]:
                    row["outcome"] = "completed"
                    break
                offset = page["next_offset"]
            row["distinct_listings"] = len(seen_slugs)
            row["coverage"] = coverage_for(gift_id, observed_nums, snapshot)
        totals["distinct_listings"] = sum(r["distinct_listings"] for r in rows)
    finally:
        try:
            await _maybe_await(source.aclose)
            disconnect = "ok"
        except Exception:
            disconnect = "failed"
    elapsed = max(float(monotonic()) - start, 0.0)
    achieved = None
    if len(starts) >= 2 and starts[-1] > starts[0]:
        achieved = round((len(starts) - 1) / (starts[-1] - starts[0]), 6)
    return {
        "schema_version": 1,
        "kind": "tg-live-trial-report",
        "code_version": code_ver,
        "started_at": _iso_z(started_at),
        "finished_at": _iso_z(wall_now()),
        "session_mode": session_mode or getattr(source, "mode", None),
        "dry_run": False,
        "outcome": outcome,
        "limits": {"max_collections": len(collections),
                   "max_pages_per_collection": max_pages,
                   "max_listings_total": max_listings,
                   "max_seconds": max_seconds,
                   "page_size": page_size, "max_rps": MAX_RPS,
                   "one_in_flight": True},
        "collections": rows,
        "totals": {**totals,
                   "collections_probed": sum(1 for r in rows if r["outcome"] != "not_run")},
        "elapsed_seconds": round(elapsed, 6),
        "achieved_rps": achieved,
        "disconnect": disconnect,
    }


def write_report(path, report):
    data = (json.dumps(report, indent=2, allow_nan=False) + "\n").encode("utf-8")
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("xb") as stream:
        stream.write(data)


# --- entry point ------------------------------------------------------------------


def main(argv=None, *, environ=None, source_factory=None, monotonic=None,
         sleep=None, wall_now=None, stop_requested=None):
    environ = os.environ if environ is None else environ
    wall_now = wall_now or (lambda: dt.datetime.now(dt.UTC))
    args = build_parser().parse_args(argv)
    try:
        collections = load_collections(args.collections_file, args.collection)
        snapshot = load_snapshot(args.snapshot)
    except TrialConfigError:
        print(json.dumps({"mode": "refused",
                          "reasons": ["collections/snapshot input is invalid"]}, indent=2))
        return 2
    if not args.live:
        print(json.dumps(build_plan(args, collections, snapshot), indent=2))
        return 0
    reasons = live_guard_reasons(args, environ, collections, snapshot)
    if reasons:
        print(json.dumps({"mode": "refused", "reasons": reasons}, indent=2))
        return 2
    planned, _truncated = bounded_collections(collections, args.max_collections)
    stop_event = threading.Event()
    effective_stop = stop_requested
    if effective_stop is None:
        def _handler(_signum, _frame):
            stop_event.set()
        try:
            signal.signal(signal.SIGINT, _handler)
            effective_stop = stop_event.is_set
        except (ValueError, OSError):
            effective_stop = lambda: stop_event.is_set()
    try:
        if source_factory is not None:
            source = source_factory(args, environ)
        else:
            source = build_live_source(args, environ, monotonic=monotonic,
                                       sleep=sleep, wall_now=wall_now)
    except (TrialConfigError, ResaleConfigError):
        print(json.dumps({"mode": "refused",
                          "reasons": ["live session source is unavailable"]}, indent=2))
        return 2
    report = asyncio.run(run_trial(
        source, planned, max_pages=args.max_pages, max_listings=args.max_listings,
        max_seconds=args.max_seconds, page_size=args.page_size, snapshot=snapshot,
        monotonic=monotonic, wall_now=wall_now, stop_requested=effective_stop,
        session_mode=args.session, code_ver=code_version(environ)))
    if report["outcome"] == "unavailable":
        print(json.dumps({"mode": "refused",
                          "reasons": ["Telegram client connect failed"]}, indent=2))
        return 2
    try:
        write_report(args.output, report)
    except OSError:
        print(json.dumps({"mode": "refused",
                          "reasons": ["report output could not be written"]}, indent=2))
        return 2
    print(json.dumps({"mode": "trial-recorded", "outcome": report["outcome"],
                      "output": str(args.output),
                      "totals": report["totals"]}, indent=2))
    return 0 if report["outcome"] == "completed" else 3


if __name__ == "__main__":
    sys.exit(main())
