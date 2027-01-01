"""Full-universe backfill runner (plan 6.9, ADR 0042).

Algorithm, in plan order and within the single-account 1 rps budget
(shared bucket in ResalePageSource; one call in flight):

  0. Catalog: one unconditional getStarGifts -> collection universe.
  1. Per collection, sweep the resale list to exhaustion (100/page
     default order), retaining complete gift objects + listings.
     Listed gifts are the cheapest bulk facts in the system.
  2. Supply: issued/total carried on every gift object; the
     collection denominator is the max observed (supply only grows;
     a mid-sweep mint reconciles on the next run).
  3. Gaps: numbers 1..issued not seen in the sweep, probed one by one
     with getUniqueStarGift using the slug prefix *observed* in this
     collection's sweep (never guessed from a title). Found gifts join
     the bundle (with their resale listing if any); STARGIFT_SLUG_INVALID
     is recorded as an absent-attempt fact for the planner's retry
     schedule (libs/completeness), not treated as an error.
  4. Emit one closed bundle (complete=false unless every sweep
     exhausted AND every gap was probed) for
     `scheduler -mode bundle`.

Bounds are explicit and required (--max-collections/-pages/-probes):
hitting one yields a partial bundle (complete=false), never a silent
truncation. A flood wait stops the run: facts already fetched are
written with complete=false so nothing observed is lost and nothing
partial can fabricate removals downstream. Other per-collection
source/protocol failures are isolated to that collection the same
way and the run continues with the next collection (a static-kind
error record is journaled, never upstream text), unless three
collections fail back to back, which aborts the run as a likely
session-level failure.

Resumption: with --journal-dir, every page/probe outcome is appended
to a per-collection JSONL journal (fsync per record) before moving
on; a restarted run replays the journal and continues where it
stopped instead of re-probing. Completed collections are skipped
entirely (their journal facts are re-emitted into the bundle).
Flood waits are reported via --park-file (park_until_epoch) so a
supervisor can honor the full provider wait across process restarts
— pacing state never resets into a banned account.

Sharding: --shard-index/--shard-count split the catalog by position
so two account workers (each own session, each own 1 rps bucket)
cover disjoint collections in parallel.

Live runs need an authorized session (broker envelope or memory
string, same guards as run_telegram_trial) plus
LOCHIN_BACKFILL_CONFIRM=1. Without --live this prints a dry-run plan
and constructs no client.
"""

import argparse
import asyncio
import datetime as dt
import json
import os
import re
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))
sys.path.insert(0, str(ROOT / "ops"))

from falcn_tg_ingest.resale_adapter import (  # noqa: E402
    BrokerSessionProvider,
    MemorySessionProvider,
    ResaleAdapterError,
    ResaleConfigError,
    ResaleFloodWaitError,
    ResalePageSource,
    ResaleProtocolError,
    ResaleSanitizationError,
    ResaleSlugInvalidError,
    ResaleSourceError,
    ResaleTimeoutError,
    TelethonResaleClient,
)

MAX_PAGE_SIZE = 200
DEFAULT_PAGE_SIZE = 100
_CONFIRM_ENV = "LOCHIN_BACKFILL_CONFIRM"
_GIFT_ID = re.compile(r"[1-9][0-9]{0,18}")
_SLUG = re.compile(r"[A-Za-z][A-Za-z0-9]*-[1-9][0-9]*")
_UUIDISH = re.compile(r"[0-9a-fA-F-]{36,64}")


def _utc_now():
    return dt.datetime.now(dt.UTC)


def _iso(when):
    return when.astimezone(dt.UTC).isoformat(timespec="seconds").replace("+00:00", "Z")


def slug_prefix(slug):
    """Observed case-sensitive prefix of a validated gift slug."""
    if not isinstance(slug, str) or _SLUG.fullmatch(slug) is None:
        raise ResaleProtocolError("observed gift slug is malformed")
    return slug.rsplit("-", 1)[0]


def gap_numbers(issued, known):
    """Missing numbers in 1..issued (sorted). issued None -> no gaps known."""
    if issued is None:
        return []
    return [n for n in range(1, issued + 1) if n not in known]


_ERROR_KINDS = frozenset({"protocol", "sanitization", "source_error", "timeout", "skip_rate", "floor_order"})


def _error_kind(exc):
    """Static journal kind for an adapter error (never exception text)."""
    if isinstance(exc, ResaleSanitizationError):
        return "sanitization"
    if isinstance(exc, ResaleProtocolError):
        return "protocol"
    if isinstance(exc, ResaleTimeoutError):
        return "timeout"
    if isinstance(exc, ResaleSourceError):
        return "source_error"
    return "source_error"


# --- per-collection journal (crash-safe resume) -------------------------------


class CollectionJournal:
    """Append-only JSONL facts for one collection.

    Records: page {gifts,listings,next_offset,has_more}, probe_found
    {gift,listing}, probe_invalid {gift_id,num,observed_at},
    sweep_done {}, done {issued,total,slug_prefix,blocked},
    emitted {gifts,invalid} (the first so many of each are stored),
    error {kind} (static kind only; does not mark the collection done).
    Replay stops at the first corrupt/partial line (a crash mid-write)
    and truncates it, so a torn tail never poisons the resume.
    """

    def __init__(self, path):
        self.path = Path(path)
        self.gifts = []
        self.listings = []
        self.invalid = []
        self.sweep_complete = False
        self.next_offset = ""
        self.done = None
        self.emitted_gifts = 0
        self.emitted_invalid = 0
        self.pages = 0
        self.skipped_gifts = 0
        self.last_count = None
        self.last_error_kind = None
        self.error_kind = None
        self.error_count = 0
        self._seen_gifts = set()
        self._seen_listings = set()
        self._invalid_nums = set()
        self._fh = None
        self._load()

    def _apply(self, record):
        kind = record.get("type")
        if kind == "page":
            for gift in record.get("gifts", []):
                if gift["slug"] not in self._seen_gifts:
                    self._seen_gifts.add(gift["slug"])
                    self.gifts.append(gift)
            for listing in record.get("listings", []):
                key = listing["slug"] + "\x00" + listing["market"]
                if key not in self._seen_listings:
                    self._seen_listings.add(key)
                    self.listings.append(listing)
            self.pages += 1
            try:
                self.skipped_gifts += int(record.get("skipped_gifts") or 0)
            except (TypeError, ValueError):
                pass
            if type(record.get("count")) is int and record["count"] >= 0:
                self.last_count = record["count"]
            self.next_offset = record.get("next_offset", "")
            if not record.get("has_more", False):
                self.sweep_complete = True
        elif kind == "probe_found":
            gift = record["gift"]
            if gift["slug"] not in self._seen_gifts:
                self._seen_gifts.add(gift["slug"])
                self.gifts.append(gift)
            listing = record.get("listing")
            if listing is not None:
                key = listing["slug"] + "\x00" + listing["market"]
                if key not in self._seen_listings:
                    self._seen_listings.add(key)
                    self.listings.append(listing)
        elif kind == "probe_invalid":
            if record["num"] not in self._invalid_nums:
                self._invalid_nums.add(record["num"])
                self.invalid.append({
                    "gift_id": record["gift_id"], "num": record["num"],
                    "observed_at": record["observed_at"],
                })
        elif kind == "emitted":
            gifts, invalid = record["gifts"], record["invalid"]
            if not (type(gifts) is int and type(invalid) is int
                    and 0 <= gifts <= len(self.gifts) and 0 <= invalid <= len(self.invalid)):
                raise ValueError("journal marker outside the journal")
            self.emitted_gifts, self.emitted_invalid = gifts, invalid
        elif kind == "sweep_done":
            self.sweep_complete = True
        elif kind == "done":
            self.done = record
        elif kind == "error":
            error_kind = record.get("kind")
            if error_kind not in _ERROR_KINDS:
                raise ValueError("unknown journal error kind")
            self.last_error_kind = error_kind
            self.error_kind = error_kind
            self.error_count += 1
        else:
            raise ValueError("unknown journal record")

    def _load(self):
        if not self.path.exists():
            self.path.parent.mkdir(parents=True, exist_ok=True)
            self.path.touch()
        data = self.path.read_bytes()
        valid_len, pos = 0, 0
        for line in data.splitlines(keepends=True):
            if not line.strip():
                valid_len = pos + len(line)
                pos += len(line)
                continue
            try:
                self._apply(json.loads(line))
            except Exception:
                break
            pos += len(line)
            valid_len = pos
        if valid_len < len(data):
            with open(self.path, "r+b") as fh:
                fh.truncate(valid_len)
        self._fh = open(self.path, "a", encoding="utf-8")

    def append(self, record):
        self._fh.write(json.dumps(record) + "\n")
        self._fh.flush()
        os.fsync(self._fh.fileno())
        self._apply(record)

    def close(self):
        if self._fh is not None:
            self._fh.close()
            self._fh = None

    def record_page(self, gifts, listings, next_offset, has_more, skipped_gifts=0, count=None):
        self.append({"type": "page", "gifts": gifts, "listings": listings,
                     "next_offset": next_offset, "has_more": has_more,
                     "skipped_gifts": int(skipped_gifts or 0), "count": count})

    def record_probe_found(self, gift, listing):
        self.append({"type": "probe_found", "gift": gift, "listing": listing})

    def record_probe_invalid(self, gift_id, num, observed_at):
        self.append({"type": "probe_invalid", "gift_id": gift_id,
                     "num": num, "observed_at": observed_at})

    def record_emitted(self, gifts, invalid):
        self.append({"type": "emitted", "gifts": gifts, "invalid": invalid})

    def record_done(self, issued, total, prefix, blocked):
        self.append({"type": "done", "issued": issued, "total": total,
                     "slug_prefix": prefix, "blocked": blocked})

    def record_error(self, kind):
        if kind not in _ERROR_KINDS:
            raise ValueError("unknown journal error kind")
        self.append({"type": "error", "kind": kind})


# A sweep that saw at least this share of Telegram's reported count may remove
# listings, after two misses. Measured 2027-01-01 over 272 saved sweeps: today's
# full sweeps saw 97-99%, and a still-listed gift was missed twice in a row in
# 0.036% of cases.
SWEEP_SEEN_PERCENT = 95


class Pauses:
    """Wait out short flood waits inside a run instead of ending it.

    A wait longer than ``longest`` seconds, or ``per_hour`` waits within an
    hour, still ends the run, and the worker's own stop rules apply. Gift
    reads are spaced further apart after each pause and eased back after a
    long clean stretch, so a run settles just under what Telegram allows.
    The provider's full wait is always served: the source parks its bucket.
    """

    FASTEST, SLOWEST, CLEAN = 1.0, 10.0, 300

    def __init__(self, longest, per_hour, interval=1.1, clock=time.monotonic, sleep=asyncio.sleep):
        self.longest, self.per_hour = longest, per_hour
        self.interval = min(max(float(interval), self.FASTEST), self.SLOWEST)
        self.clock, self.sleep = clock, sleep
        self.waited = 0
        self._recent = []
        self._last = None
        self._clean = 0

    def allow(self, seconds):
        now = self.clock()
        self._recent = [at for at in self._recent if now - at < 3600]
        if not 0 <= seconds <= self.longest or len(self._recent) >= self.per_hour:
            return False
        self._recent.append(now)
        self.waited += 1
        return True

    async def space(self):
        """Hold gift reads ``interval`` seconds apart."""
        if self._last is not None:
            delay = self._last + self.interval - self.clock()
            if delay > 0:
                await self.sleep(delay)
        self._last = self.clock()

    def slow(self):
        self.interval = min(self.interval * 1.3, self.SLOWEST)
        self._clean = 0

    def read(self):
        self._clean += 1
        if self._clean >= self.CLEAN:
            self.interval = max(self.interval * 0.95, self.FASTEST)
            self._clean = 0


def load_pace(path):
    """The spacing the last run settled on, or None."""
    try:
        value = json.loads(Path(path).read_text(encoding="utf-8"))["interval_seconds"]
    except (OSError, ValueError, KeyError, TypeError):
        return None
    return value if type(value) in (int, float) and 0 < value < 3600 else None


def save_pace(path, interval):
    Path(path).write_text(json.dumps({"interval_seconds": round(interval, 3)}), encoding="utf-8")


async def _probe(source, slug, pauses):
    """One gap read, paced, waiting out a short flood wait and asking again."""
    while True:
        if pauses is not None:
            await pauses.space()
        try:
            detail = await source.gift_detail(slug)
        except ResaleFloodWaitError as exc:
            if pauses is None or not pauses.allow(exc.seconds):
                raise
            pauses.slow()
            continue
        except ResaleSlugInvalidError:
            if pauses is not None:
                pauses.read()
            raise
        if pauses is not None:
            pauses.read()
        return detail


async def sweep_collection(source, gift_id, *, page_size, max_pages, max_items,
                           journal=None, sort_by_price=False, pauses=None):
    """Page the resale list to exhaustion or an explicit bound.

    Returns (gifts, listings, complete, pages, aborted, flood_seconds,
    error_kind, skipped_gifts_fresh, last_count). A flood wait returns aborted=True with flood_seconds
    set and error_kind=None (the caller stops the whole run). Any other
    adapter/protocol failure mid-sweep — including a duplicate or
    out-of-scope gift raised by this loop — returns the facts fetched
    so far with aborted=True and error_kind set to a static kind
    ("sanitization"/"protocol"/"timeout"/"source_error", never upstream
    text); with a journal an "error" record is appended for it. The
    caller keeps those facts as valid partial observations and may
    continue with the next collection. With a journal, facts are
    persisted per page and an exhausted sweep resumes without network
    calls.
    """
    gifts = list(journal.gifts) if journal else []
    listings = list(journal.listings) if journal else []
    seen_gifts = {g["slug"] for g in gifts}
    seen_listings = {l["slug"] + "\x00" + l["market"] for l in listings}
    pages = journal.pages if journal else 0
    if journal and journal.sweep_complete:
        return gifts, listings, True, pages, False, None, None, 0, journal.last_count, True
    offset = journal.next_offset if journal else ""
    complete, aborted, flood_seconds = False, False, None
    error_kind = None
    skipped_fresh = 0
    last_count = journal.last_count if journal else None
    last_price_by_currency = {}
    order_ok = True
    while True:
        if pages >= max_pages:
            break
        try:
            if sort_by_price:
                page = await source.resale_page(
                    gift_id, offset, page_size, sort_by_price=True)
            else:
                page = await source.resale_page(gift_id, offset, page_size)
        except ResaleFloodWaitError as exc:
            if pauses is not None and pauses.allow(exc.seconds):
                continue
            aborted, flood_seconds = True, exc.seconds
            break
        except ResaleAdapterError as exc:
            aborted = True
            error_kind = _error_kind(exc)
            if journal:
                journal.record_error(error_kind)
            break
        pages += 1
        if sort_by_price:
            # Empirically verify Telegram's ascending-price order on
            # this very page. Measured 2026-12-13: most collections
            # sort by the unified STARS price (primary STARS, else the
            # STARS secondary of a dual listing), NOT per currency —
            # GRAM minor amounts descend freely. At least one GRAM
            # collection violates even the unified STARS order (probable
            # internal USD conversion), so a violation only disables
            # stale marking for THIS collection (order_ok=False rides
            # into the bundle); facts and the run continue.
            for listing in page["listings"]:
                stars_price = None
                if listing["currency"] == "STARS":
                    stars_price = listing["price_native"]
                elif listing.get("currency_2") == "STARS":
                    stars_price = listing.get("price_native_2")
                if stars_price is None:
                    continue
                try:
                    price = int(stars_price)
                except (TypeError, ValueError):
                    continue
                if "STARS" in last_price_by_currency and price < last_price_by_currency["STARS"]:
                    order_ok = False
                    break
                last_price_by_currency["STARS"] = price
        # Skip-rate protection (owner direction 2026-12-13): if more
        # than 5% of this page's gifts were skipped by the sanitizer,
        # the page shape is suspect — discard the whole page (never
        # journaled), record the static error, and abort the run so
        # the supervisor stops the worker for manual review.
        skipped_page = int(page.get("skipped_gifts") or 0)
        total_page = len(page.get("gifts", [])) + skipped_page
        if total_page > 0 and skipped_page * 20 > total_page:
            aborted = True
            error_kind = "skip_rate"
            skipped_fresh += skipped_page
            if journal:
                journal.record_error(error_kind)
            break
        try:
            for gift_fact in page.get("gifts", []):
                if gift_fact["slug"] in seen_gifts:
                    raise ResaleProtocolError("duplicate gift within one sweep")
                if gift_fact["gift_id"] != gift_id:
                    raise ResaleProtocolError("gift outside the swept collection")
            for listing in page["listings"]:
                key = listing["slug"] + "\x00" + listing["market"]
                if key in seen_listings:
                    raise ResaleProtocolError("duplicate listing within one sweep")
        except ResaleProtocolError as exc:
            aborted = True
            error_kind = _error_kind(exc)
            if journal:
                journal.record_error(error_kind)
            break
        skipped_fresh += int(page.get("skipped_gifts") or 0)
        if type(page.get("count")) is int and page["count"] >= 0:
            last_count = page["count"]
        if journal:
            journal.record_page(page.get("gifts", []), page["listings"],
                                page["next_offset"], page["has_more"],
                                skipped_gifts=int(page.get("skipped_gifts") or 0),
                                count=page.get("count"))
        for gift_fact in page.get("gifts", []):
            seen_gifts.add(gift_fact["slug"])
            gifts.append(gift_fact)
        for listing in page["listings"]:
            seen_listings.add(listing["slug"] + "\x00" + listing["market"])
            listings.append(listing)
        if len(listings) > max_items:
            break
        if not page["has_more"]:
            complete = True
            break
        offset = page["next_offset"]
    return gifts, listings, complete, pages, aborted, flood_seconds, error_kind, skipped_fresh, last_count, order_ok


def _supply_from_gifts(gifts):
    """(issued, total) = max observed per field, None when never observed."""
    issued = total = None
    for gift in gifts:
        if gift.get("issued") is not None:
            issued = gift["issued"] if issued is None else max(issued, gift["issued"])
        if gift.get("total") is not None:
            total = gift["total"] if total is None else max(total, gift["total"])
    return issued, total


async def run_backfill(source, catalog_collections, *, page_size=DEFAULT_PAGE_SIZE,
                       max_pages=10000, max_items=None, max_probes=1000000,
                       max_collections=None, shard_index=0, shard_count=1,
                       journal_dir=None, park_out=None, wall_now=None,
                       listing_only=False, floor_only=False, stats_out=None,
                       replay_done=True, priority_collections=None,
                       delta=False, emitted_out=None, pauses=None):
    """Run steps 1-3 over this shard's catalog slice; return the bundle dict.

    catalog_collections: normalized catalog rows ({gift_id, title, ...}).
    Sharding applies by catalog position (index % shard_count);
    max_collections bounds newly processed collections (journal-done
    collections replay for free). A flood wait stops the whole
    backfill and sets park_out["seconds"]. Any other per-collection
    ResaleAdapterError is isolated: the interrupted collection's
    facts journaled/fetched so far are returned with complete=false
    (plus a static-kind journal "error" record when journaled) and
    the run continues with the next collection — unless three
    collections fail back to back, which aborts the run as a likely
    session-level failure. The counter resets on any collection that
    completes without an error abort; journal-done replays neither
    increment nor reset it (no network evidence either way).
    """
    now = wall_now or _utc_now
    if max_items is None:
        max_items = page_size * max_pages
    if shard_count < 1 or not 0 <= shard_index < shard_count:
        raise ResaleProtocolError("invalid shard configuration")
    shard = [c for i, c in enumerate(catalog_collections) if i % shard_count == shard_index]
    if listing_only or floor_only:
        # Listing-only / floor campaigns (owner direction 2026-12-13):
        # resale stock first (availability_resale descending, catalog
        # order breaks ties); zero/unknown-stock collections never called.
        shard = sorted(shard, key=lambda c: -(c.get("availability_resale") or 0))
    if priority_collections:
        # Move matching collections (by exact gift_id or case-insensitive title)
        # to the front of the shard in caller-specified priority order.
        priorities = [p.strip().lower() for p in priority_collections if p and p.strip()]
        if priorities:
            rank = {p: idx for idx, p in enumerate(priorities)}
            def _prio_key(c):
                gid = (c.get("gift_id") or "").strip().lower()
                title = (c.get("title") or "").strip().lower()
                r = rank.get(gid)
                if r is None:
                    r = rank.get(title)
                return (0, r) if r is not None else (1, 0)
            shard = sorted(shard, key=_prio_key)
    positive_ids = [c.get("gift_id") for c in shard
                    if (c.get("availability_resale") or 0) > 0] if (listing_only or floor_only) else []
    floor_done_ids = set()
    done_ids = set()
    skipped_total = 0
    # max_collections bounds NEWLY processed collections per invocation;
    # journal-done collections replay their facts into the bundle for
    # free (no network) and do not consume the budget, so a supervisor
    # can apply bundles every few collections on multi-day runs.
    collections_out, gifts_out, listings_out, invalid_out = [], [], [], []
    complete = True
    probes_used = 0
    aborted = False
    newly_processed = 0
    consecutive_errors = 0

    for entry in shard:
        gift_id = entry.get("gift_id")
        if not isinstance(gift_id, str) or _GIFT_ID.fullmatch(gift_id) is None or str(int(gift_id)) != gift_id:
            raise ResaleProtocolError("catalog entry has a malformed gift_id")
        if (listing_only or floor_only) and not (entry.get("availability_resale") or 0) > 0:
            # No resale stock reported: never called in listing/floor mode.
            collections_out.append({
                "gift_id": gift_id, "title": entry.get("title"),
                "issued": None, "total": entry.get("total"), "slug_prefix": None,
                "sweep_complete": False, "floor_pass": bool(floor_only),
            })
            continue
        journal = None
        if journal_dir is not None and not floor_only:
            journal = CollectionJournal(Path(journal_dir) / ("%s.jsonl" % gift_id))
        gifts_c, listings_c, invalid_c = [], [], []
        issued = total = None
        prefix = None
        collection_error_kind = None
        sweep_complete_out = False
        order_ok = True
        try:
            if journal is not None and journal.done is not None:
                done = journal.done
                if stats_out is not None and journal.last_count is not None:
                    stats_out.setdefault("reported_counts", {})[gift_id] = journal.last_count
                done_ids.add(gift_id)
                if done.get("blocked"):
                    complete = False
                if replay_done:
                    journal_slugs = {g["slug"] for g in journal.gifts}
                    replay_sweep_complete = bool(
                        journal.skipped_gifts == 0
                        and journal.last_count is not None
                        and len(journal_slugs) * 100 >= journal.last_count * SWEEP_SEEN_PERCENT)
                    collections_out.append({
                        "gift_id": gift_id, "title": entry.get("title"),
                        "issued": done.get("issued"), "total": done.get("total"),
                        "slug_prefix": done.get("slug_prefix"),
                        "sweep_complete": replay_sweep_complete,
                        "floor_pass": False,
                    })
                    gifts_out.extend(journal.gifts)
                    listings_out.extend(journal.listings)
                    invalid_out.extend(journal.invalid)
                    skipped_total += journal.skipped_gifts
                else:
                    # Omitting previously completed collections keeps bundles
                    # bounded to newly processed collections (no replay bloat);
                    # bundle-level complete stays False because not all shard
                    # collections are included in this delta bundle.
                    complete = False
                journal.close()
                continue
            if max_collections is not None and not floor_only and newly_processed >= max_collections:
                complete = False
                break
            newly_processed += 1
            pages_before = journal.pages if journal else 0
            (gifts_c, listings_c, sweep_complete, _pages, sweep_aborted,
             flood, sweep_error_kind, skipped_fresh, last_count, order_ok) = (
                await sweep_collection(
                    source, gift_id, page_size=page_size,
                    max_pages=1 if floor_only else max_pages,
                    max_items=max_items, journal=journal,
                    sort_by_price=floor_only, pauses=pauses))
            skipped_total += skipped_fresh
            if sweep_error_kind == "skip_rate":
                if stats_out is not None:
                    stats_out["skip_abort"] = True
                aborted = True
            if not order_ok and stats_out is not None:
                stats_out["floor_order_bad_collections"] = (
                    stats_out.get("floor_order_bad_collections", 0) + 1)
            if floor_only and not sweep_aborted and sweep_error_kind is None:
                floor_done_ids.add(gift_id)
            collection_error_kind = sweep_error_kind
            total_skipped_hist = journal.skipped_gifts if journal else skipped_fresh
            unique_slugs = {g["slug"] for g in gifts_c}
            count_ok = (
                last_count is not None
                and len(unique_slugs) * 100 >= last_count * SWEEP_SEEN_PERCENT)
            sweep_complete_out = bool(
                sweep_complete and not sweep_aborted
                and sweep_error_kind is None and total_skipped_hist == 0
                and pages_before == 0 and count_ok)
            if journal is not None and journal.last_count is not None and stats_out is not None:
                stats_out.setdefault("reported_counts", {})[gift_id] = journal.last_count
            invalid_c = list(journal.invalid) if journal else []
            if flood is not None and park_out is not None:
                park_out["seconds"] = flood
            if flood is not None:
                # Flood semantics unchanged: abort the whole run.
                complete = False
                aborted = True
            elif sweep_aborted:
                # Isolated per-collection failure: keep the facts swept
                # so far, mark incomplete, and continue with the next
                # collection (the consecutive-error guard below may
                # still abort the run at three).
                complete = False
            if not sweep_complete:
                complete = False
            issued, total = _supply_from_gifts(gifts_c)
            prefix = slug_prefix(gifts_c[0]["slug"]) if gifts_c else None
            known = {g["num"] for g in gifts_c}
            invalid_done = {inv["num"] for inv in invalid_c}
            blocked = None
            if listing_only or floor_only:
                # Listing-only / floor pass: getUniqueStarGift is never
                # called and the collection is never marked complete
                # (bundle complete stays false). A swept listing-only
                # collection journals done with blocked="listing_only"
                # so resume does not re-sweep it this campaign; floor
                # passes never journal (fresh page every invocation).
                if sweep_complete and not sweep_aborted:
                    blocked = "floor_pass" if floor_only else "listing_only"
            elif sweep_aborted:
                pass  # partial facts only; no probing after an abort
            elif issued is None:
                # No denominator observed (empty sweep): completeness
                # cannot be claimed for this collection.
                complete = False
                blocked = "denominator_unavailable"
            elif prefix is None and gap_numbers(issued, known):
                # Nowhere to probe from: no slug was ever observed.
                complete = False
                blocked = "prefix_unobserved"
            else:
                for num in gap_numbers(issued, known):
                    if num in invalid_done:
                        continue
                    if probes_used >= max_probes:
                        complete = False
                        break
                    probes_used += 1
                    try:
                        detail = await _probe(source, "%s-%d" % (prefix, num), pauses)
                    except ResaleSlugInvalidError:
                        record = {"gift_id": gift_id, "num": num,
                                  "observed_at": _iso(now())}
                        invalid_c.append(record)
                        invalid_done.add(num)
                        if journal:
                            journal.record_probe_invalid(gift_id, num, record["observed_at"])
                        continue
                    except ResaleFloodWaitError as exc:
                        if park_out is not None:
                            park_out["seconds"] = exc.seconds
                        complete = False
                        aborted = True
                        break
                    probed = detail["gift"]
                    if probed["gift_id"] != gift_id or probed["num"] != num:
                        raise ResaleProtocolError("detail probe returned a different gift")
                    gifts_c.append(probed)
                    if detail.get("listing") is not None:
                        listings_c.append(detail["listing"])
                    if journal:
                        journal.record_probe_found(probed, detail.get("listing"))
                    p_issued, p_total = _supply_from_gifts([probed])
                    if p_issued is not None:
                        issued = max(issued, p_issued)
                    if p_total is not None:
                        total = p_total if total is None else max(total, p_total)
            if journal and not aborted and collection_error_kind is None:
                # Done = swept (or blocked with no denominator/prefix —
                # nothing more this method can learn; bundle stays
                # complete=false). Probe-bound stops are NOT done.
                probe_exhausted = (
                    blocked is not None
                    or issued is None
                    or prefix is None
                    or all(n in {g["num"] for g in gifts_c} or n in invalid_done
                           for n in gap_numbers(issued, known)))
                if sweep_complete and probe_exhausted:
                    journal.record_done(issued, total, prefix, blocked)
                    done_ids.add(gift_id)
        except ResaleAdapterError as exc:
            # Flood-outside-sweep: stop the run (unchanged). Any other
            # failure is isolated to this collection: keep every fact
            # journaled so far, journal a static-kind error record, and
            # continue with the next collection (the consecutive-error
            # guard below may still abort the run at three).
            complete = False
            gifts_c = list(journal.gifts) if journal else []
            listings_c = list(journal.listings) if journal else []
            invalid_c = list(journal.invalid) if journal else []
            issued, total = _supply_from_gifts(gifts_c)
            prefix = None
            prefix_failed = False
            if gifts_c:
                try:
                    prefix = slug_prefix(gifts_c[0]["slug"])
                except ResaleProtocolError:
                    prefix_failed = True
            if isinstance(exc, ResaleFloodWaitError):
                aborted = True
                if park_out is not None:
                    park_out["seconds"] = exc.seconds
            else:
                new_error_kind = (
                    "protocol" if prefix_failed else _error_kind(exc))
                # A sweep failure already journaled its error record;
                # never journal a second one for the same collection.
                if journal and collection_error_kind is None:
                    journal.record_error(new_error_kind)
                if collection_error_kind is None:
                    collection_error_kind = new_error_kind
        if collection_error_kind is not None:
            consecutive_errors += 1
            complete = False
            if consecutive_errors >= 3:
                aborted = True
        elif not aborted:
            consecutive_errors = 0
        if delta and journal is not None and journal.emitted_gifts:
            sweep_complete_out = False
        collections_out.append({
            "gift_id": gift_id,
            "title": entry.get("title"),
            "issued": issued,
            "total": total,
            "slug_prefix": prefix,
            "sweep_complete": sweep_complete_out if not floor_only else False,
            "floor_pass": bool(floor_only),
            "floor_order_ok": bool(order_ok),
        })
        if delta and journal is not None:
            # Only facts not yet stored. The collection's supply above still
            # comes from everything ever seen.
            fresh = journal.gifts[journal.emitted_gifts:]
            fresh_slugs = {g["slug"] for g in fresh}
            gifts_out.extend(fresh)
            listings_out.extend(l for l in listings_c if l["slug"] in fresh_slugs)
            invalid_out.extend(journal.invalid[journal.emitted_invalid:])
            if emitted_out is not None:
                emitted_out.append({"journal": str(journal.path), "gifts": len(journal.gifts),
                                    "invalid": len(journal.invalid)})
        else:
            gifts_out.extend(gifts_c)
            listings_out.extend(listings_c)
            invalid_out.extend(invalid_c)
        if journal:
            journal.close()
        if aborted:
            break

    if stats_out is not None:
        stats_out["skipped_gifts"] = skipped_total
        stats_out["campaign_complete"] = bool(
            listing_only and positive_ids
            and all(gid in done_ids for gid in positive_ids))
        stats_out["floor_complete"] = bool(
            floor_only and positive_ids
            and all(gid in floor_done_ids for gid in positive_ids)
            and not stats_out.get("floor_order_bad"))
    return {
        "schema_version": 1,
        "observed_at": _iso(now()),
        # Listing-only / floor passes never claim completeness: unlisted
        # items were deliberately not probed this campaign.
        # A delta bundle holds only new facts, so it never claims completeness
        # either (a complete bundle removes what it does not list).
        "complete": bool(complete and not aborted and not listing_only and not floor_only and not delta),
        "collections": collections_out,
        "gifts": gifts_out,
        "listings": listings_out,
        "invalid_nums": invalid_out,
    }


def mark_applied(sidecar):
    """Record that a delta bundle reached the database, then drop its sidecar."""
    entries = json.loads(Path(sidecar).read_text(encoding="utf-8"))
    for entry in entries:
        journal = CollectionJournal(entry["journal"])
        try:
            journal.record_emitted(entry["gifts"], entry["invalid"])
        finally:
            journal.close()
    Path(sidecar).unlink()
    return len(entries)


def _sidecar(output):
    return output.with_name(output.name + ".emitted.json")


# --- CLI -----------------------------------------------------------------------


def build_parser():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--live", action="store_true",
                        help="Run the backfill (default: dry-run plan only)")
    parser.add_argument("--session", choices=["broker", "memory"], default=None)
    parser.add_argument("--max-collections", type=int, default=None)
    parser.add_argument("--max-pages", type=int, default=None,
                        help="Per-collection resale page cap (explicit)")
    parser.add_argument("--max-probes", type=int, default=None,
                        help="Total getUniqueStarGift probe cap (explicit)")
    parser.add_argument("--page-size", type=int, default=DEFAULT_PAGE_SIZE)
    parser.add_argument("--journal-dir", type=Path, default=None,
                        help="Per-collection journal dir (required for --live)")
    parser.add_argument("--shard-index", type=int, default=0)
    parser.add_argument("--shard-count", type=int, default=1)
    parser.add_argument("--park-file", type=Path, default=None,
                        help="On flood wait, write {flood_seconds, park_until_epoch} here")
    parser.add_argument("--listing-only", action="store_true",
                        help="Resale listings only: no getUniqueStarGift probes, "
                             "collections never marked complete, largest "
                             "availability_resale first, zero-stock skipped")
    parser.add_argument("--floor-only", action="store_true",
                        help="Floor pass: one sort_by_price page per collection, "
                             "no journal, no probes, never complete")
    parser.add_argument("--new-only", action="store_true",
                        help="Do not replay journal-done collections into the output bundle "
                             "(emits only newly processed collections to avoid repeated conflict replay)")
    parser.add_argument("--pause-longest", type=int, default=0,
                        help="Wait out flood waits up to this many seconds inside the run (0: end it)")
    parser.add_argument("--pauses-per-hour", type=int, default=20,
                        help="End the run after this many waited flood waits in an hour")
    parser.add_argument("--pace-file", type=Path, default=None,
                        help="Keeps the gap-read spacing between runs")
    parser.add_argument("--delta", action="store_true",
                        help="Emit only journal facts not yet marked as stored")
    parser.add_argument("--mark-applied", type=Path, default=None,
                        help="Mark a stored delta bundle from its .emitted.json sidecar; no network")
    parser.add_argument("--priority-collections", default=None,
                        help="Comma-separated collection titles or gift_ids to process first within this shard")
    parser.add_argument("--broker-url", default="http://127.0.0.1:8091")
    parser.add_argument("--subject-id", default=None,
                        help="Broker subject (default: read from envelope file)")
    parser.add_argument("--envelope-path", type=Path, default=None)
    parser.add_argument("--api-id-env", default="LOCHIN_TELEGRAM_API_ID")
    parser.add_argument("--api-hash-env", default="LOCHIN_TELEGRAM_API_HASH")
    parser.add_argument("--credentials-file", type=Path, default=None,
                        help="External probe-shape credentials JSON (outside checkout)")
    parser.add_argument("--session-string-file", type=Path, default=None,
                        help="External session-string file for memory mode (outside checkout)")
    parser.add_argument("--results-dir", type=Path, default=Path("results"))
    parser.add_argument("--output", type=Path, default=None,
                        help="Bundle JSON output under --results-dir (new file)")
    return parser


def _bounds_problems(args):
    problems = []
    if args.max_collections is None or type(args.max_collections) is not int \
            or not 1 <= args.max_collections <= 1000:
        problems.append("--max-collections must be explicit (1..1000)")
    if args.max_pages is None or type(args.max_pages) is not int \
            or not 1 <= args.max_pages <= 100000:
        problems.append("--max-pages must be explicit (1..100000)")
    if args.max_probes is None or type(args.max_probes) is not int \
            or not 0 <= args.max_probes <= 20000000:
        problems.append("--max-probes must be explicit (0..20000000)")
    if type(args.page_size) is not int or not 1 <= args.page_size <= MAX_PAGE_SIZE:
        problems.append("--page-size must be an integer between 1 and the adapter cap")
    if type(args.shard_count) is not int or not 1 <= args.shard_count <= 16 \
            or type(args.shard_index) is not int \
            or not 0 <= args.shard_index < max(args.shard_count, 1):
        problems.append("--shard-index/--shard-count invalid")
    return problems


def live_guard_reasons(args, environ):
    """All live-mode refusals, checked before any client construction."""
    reasons = []
    if environ.get(_CONFIRM_ENV) != "1":
        reasons.append("%s=1 is required for --live" % _CONFIRM_ENV)
    reasons.extend(_bounds_problems(args))
    if args.session is None:
        reasons.append("--session must be explicit (broker or memory)")
    elif args.session == "broker" and args.envelope_path is None and args.subject_id is None:
        reasons.append("--envelope-path (or --subject-id) is required for broker mode")
    if args.journal_dir is None:
        reasons.append("--journal-dir is required for --live (crash-safe resume)")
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
            reasons.append("--output already exists; choose a new bundle path")
    return reasons


def _build_source(args, environ):
    """One account's paced source. Broker subject is read from the
    envelope file itself when --subject-id is not given, so no account
    identifier needs to travel through argv or logs."""
    from run_telegram_trial import (
        _memory_client,
        resolve_api_credentials,
        resolve_memory_session_string,
    )

    api_id, api_hash = resolve_api_credentials(args, environ)
    if args.session == "broker":
        subject_id = args.subject_id
        if subject_id is None:
            try:
                envelope = json.loads(Path(args.envelope_path).read_text(encoding="utf-8"))
            except (OSError, ValueError):
                raise ResaleConfigError("session envelope is unavailable") from None
            subject_id = envelope.get("subject_id")
        if not isinstance(subject_id, str) or _UUIDISH.fullmatch(subject_id) is None:
            raise ResaleConfigError("broker subject binding is unavailable")
        provider = BrokerSessionProvider(
            base_url=args.broker_url, subject_id=subject_id,
            envelope_path=args.envelope_path, api_id=api_id, api_hash=api_hash)
    else:
        session_string = resolve_memory_session_string(args, environ)
        try:
            raw = _memory_client(api_id, api_hash, session_string)
        finally:
            session_string = None
        provider = MemorySessionProvider(TelethonResaleClient(raw))
    return ResalePageSource(session_provider=provider, max_rps=1.0)


async def _live_main(args, environ):
    source = _build_source(args, environ)
    park_out = {}
    stats_out = {}
    emitted = []
    bundle = None
    pauses = None
    if args.pause_longest > 0:
        saved = load_pace(args.pace_file) if args.pace_file else None
        pauses = Pauses(args.pause_longest, args.pauses_per_hour, **({"interval": saved} if saved else {}))
    try:
        await source.connect()
        catalog = await source.catalog()
        priority_list = [p.strip() for p in (args.priority_collections or "").split(",") if p.strip()]
        bundle = await run_backfill(
            source, catalog["collections"],
            page_size=args.page_size,
            max_pages=args.max_pages,
            max_probes=args.max_probes,
            max_collections=args.max_collections,
            shard_index=args.shard_index,
            shard_count=args.shard_count,
            journal_dir=args.journal_dir,
            park_out=park_out,
            listing_only=bool(args.listing_only),
            floor_only=bool(args.floor_only),
            stats_out=stats_out,
            replay_done=not bool(args.new_only),
            priority_collections=priority_list or None,
            delta=bool(args.delta),
            emitted_out=emitted,
            pauses=pauses,
        )
        stats_out["emitted"] = emitted
        if pauses is not None:
            stats_out["pauses"] = pauses.waited
            stats_out["read_spacing_seconds"] = round(pauses.interval, 3)
            if args.pace_file:
                save_pace(args.pace_file, pauses.interval)
        # Preserve the full catalog even when the resale sweep is sharded
        # or skipped. Its observation time precedes the sweep watermark.
        bundle["catalog"] = catalog
    finally:
        await source.aclose()
    return bundle, park_out.get("seconds"), stats_out


def main(argv=None, environ=None):
    environ = os.environ if environ is None else environ
    args = build_parser().parse_args(argv)
    if args.mark_applied is not None:
        print(json.dumps({"mode": "mark-applied", "collections": mark_applied(args.mark_applied)}))
        return 0
    if not args.live:
        print(json.dumps({
            "mode": "dry-run",
            "network": "none",
            "client_constructed": False,
            "bounds_problems": _bounds_problems(args),
            "live_requirements": [
                "%s=1" % _CONFIRM_ENV,
                "--session broker|memory (explicit)",
                "--max-collections, --max-pages, --max-probes (explicit)",
                "--journal-dir (crash-safe resume)",
                "--output under --results-dir (new file)",
            ],
            "algorithm": "catalog -> resale sweep to exhaustion -> gap probing 1..issued (plan 6.9)",
        }, indent=2))
        return 0
    reasons = live_guard_reasons(args, environ)
    if reasons:
        print(json.dumps({"mode": "refused", "reasons": reasons}, indent=2))
        return 2
    try:
        bundle, park_seconds, stats_out = asyncio.run(_live_main(args, environ))
    except Exception:
        # Catalog-stage failure: nothing was observed, no bundle written.
        # Static summary only — exception text may carry upstream bytes.
        print(json.dumps({"mode": "failed", "error_kind": "source_error"}, indent=2))
        return 1
    if bundle is None:
        print(json.dumps({"mode": "failed", "error_kind": "source_error"}, indent=2))
        return 1
    args.output.write_text(json.dumps(bundle), encoding="utf-8")
    if args.delta:
        _sidecar(args.output).write_text(json.dumps(stats_out.get("emitted") or []), encoding="utf-8")
    parked = park_seconds is not None
    if parked and args.park_file is not None:
        args.park_file.write_text(json.dumps({
            "flood_seconds": int(park_seconds),
            "park_until_epoch": int(time.time()) + int(park_seconds) + 30,
        }), encoding="utf-8")
    skip_abort = bool(stats_out.get("skip_abort"))
    floor_order_bad = int(stats_out.get("floor_order_bad_collections") or 0)
    print(json.dumps({
        "mode": "live",
        "complete": bundle["complete"],
        "campaign_complete": bool(stats_out.get("campaign_complete")),
        "floor_complete": bool(stats_out.get("floor_complete")),
        "floor_order_ok": floor_order_bad == 0,
        "floor_order_bad_collections": floor_order_bad,
        "skipped_gifts": int(stats_out.get("skipped_gifts") or 0),
        "stop_reason": "skip_rate_exceeded" if skip_abort else None,
        "parked": parked,
        "park_seconds": int(park_seconds) if parked else None,
        "pauses_waited": stats_out.get("pauses"),
        "read_spacing_seconds": stats_out.get("read_spacing_seconds"),
        "collections": len(bundle["collections"]),
        "gifts": len(bundle["gifts"]),
        "listings": len(bundle["listings"]),
        "invalid_nums": len(bundle["invalid_nums"]),
        "output": str(args.output),
    }, indent=2))
    if skip_abort:
        return 4
    return 3 if parked else 0


if __name__ == "__main__":
    raise SystemExit(main())
