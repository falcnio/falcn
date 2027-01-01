"""Opt-in measurement for plan §6.9.1: how many gifts one Telegram read reveals.

Reads a few resale pages and random gift numbers, then the gifts their owners
show on their profiles, and optionally holds a request rate for a while. Owner
peers, names and gift slugs stay in memory for the run. Only counts are written,
through a closed schema. Gift senders, dates and messages are never read.

By default the login is interactive and the session is logged out afterwards.
With --envelope-path it uses a saved server session (custody broker), connects
and disconnects only, and never logs it out. Hold that account's worker lock
while it runs.
"""

import argparse
import asyncio
import datetime as dt
import json
import math
import os
from pathlib import Path
import random
import sys
import time

import probe_sources as probe

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))
from falcn_tg_ingest.adapter import Adapter

SCHEMA = ROOT / "api/schemas/gift-coverage-measurement.schema.json"
MAX_REPORT_BYTES = 65536
PAGE = 100
# About 10 million gifts were not reachable from the chain on 2027-01-01.
ASSUMED_GIFTS = 10_000_000
AUTH_ERRORS = {"session_not_authorized", "session_revoked", "session_expired", "account_unavailable", "phone_number_banned"}
MAX_REFUSALS_IN_A_ROW = 10


def utc_now():
    return dt.datetime.now(dt.UTC).isoformat(timespec="seconds").replace("+00:00", "Z")


class Stop(Exception):
    def __init__(self, outcome, code, wait=None):
        self.outcome, self.code, self.wait = outcome, code, wait


class Refused(Exception):
    """Telegram rejected this one request, such as an unreadable peer."""


def config(rate=1, collections=5, numbers=60, owners=30, pages=3, soak_minutes=0):
    values = {"rate_rps": rate, "collections": collections, "numbers": numbers, "owners_per_source": owners,
              "pages_per_owner": pages, "soak_minutes": soak_minutes}
    limits = {"rate_rps": (1, 3), "collections": (1, 20), "numbers": (0, 500), "owners_per_source": (1, 200),
              "pages_per_owner": (1, 10), "soak_minutes": (0, 240)}
    if any(type(values[key]) is not int or not low <= values[key] <= high for key, (low, high) in limits.items()):
        raise ValueError("Invalid bounded measurement configuration")
    return values


def owner_of(gift, response, types):
    """Classify a gift's owner. The second value is a readable peer, or None."""
    peer = getattr(gift, "owner_id", None)
    if peer is not None:
        if isinstance(peer, types.PeerUser):
            for user in response.users:
                if user.id == peer.user_id and not getattr(user, "min", False) and user.access_hash is not None:
                    return "telegram", types.InputPeerUser(user.id, user.access_hash)
        elif isinstance(peer, types.PeerChannel):
            for chat in response.chats:
                if chat.id == peer.channel_id and not getattr(chat, "min", False) and getattr(chat, "access_hash", None) is not None:
                    return "telegram", types.InputPeerChannel(chat.id, chat.access_hash)
        return "telegram", None
    if getattr(gift, "owner_address", None):
        return "wallet", None
    return ("name_only", None) if getattr(gift, "owner_name", None) else ("none", None)


def empty_owners():
    return {"gifts": 0, "owner_telegram": 0, "owner_wallet": 0, "owner_name_only": 0, "owner_none": 0,
            "owner_unreadable": 0}


def empty_profiles():
    return {"sampled": 0, "read": 0, "refused": 0, "empty": 0, "requests": 0, "collectibles_returned": 0,
            "collectibles_reported": 0, "already_known": 0, "hosted": 0, "unfinished": 0,
            "size": {"one": 0, "two_to_five": 0, "six_to_twenty": 0, "twenty_one_to_hundred": 0, "over_hundred": 0},
            "new_gifts_per_request": None}


def bucket(total):
    for name, top in (("one", 1), ("two_to_five", 5), ("six_to_twenty", 20), ("twenty_one_to_hundred", 100)):
        if total <= top:
            return name
    return "over_hundred"


def days(new_per_request, rate):
    if not new_per_request:
        return None
    return round(ASSUMED_GIFTS / (new_per_request * rate * 86400), 1)


class Coverage:
    def __init__(self, settings, clock=time.perf_counter, sleep=asyncio.sleep, chooser=None):
        self.settings, self.clock, self.sleep = settings, clock, sleep
        self.chooser = chooser or random.SystemRandom()
        self.adapter = Adapter()
        self.listed = {"pages": 0, **empty_owners()}
        self.numbers = {"reads": 0, "refused": 0, **empty_owners()}
        self.profiles = {"listed": empty_profiles(), "numbers": empty_profiles()}
        self.soak = {"target_rps": settings["rate_rps"], "seconds": 0, "requests": 0, "achieved_rps": None,
                     "flood_wait_after_seconds": None}
        # Held in memory only: never written, logged or printed.
        self.owners = {"listed": {}, "numbers": {}}
        self.seen = set()
        self.collections = []
        self.source_calls = 0
        self.refusals_in_a_row = 0
        self.last_start = None
        self.stop = None
        self.started_at = utc_now()

    async def request(self, client, request):
        """One paced read. A refused request raises Refused; anything else stops the run."""
        from telethon import errors
        if self.last_start is not None:
            while (delay := self.last_start + 1 / self.settings["rate_rps"] - self.clock()) > 0:
                await self.sleep(delay)
        self.last_start = self.clock()
        self.source_calls += 1
        try:
            response = await asyncio.wait_for(client(request), 15)
        except Exception as error:
            wait = probe.telegram_wait_seconds(error, errors)
            if wait is not None:
                raise Stop("flood_wait", "flood_wait", wait) from None
            if isinstance(error, errors.BadRequestError):
                self.refusals_in_a_row += 1
                if self.refusals_in_a_row >= MAX_REFUSALS_IN_A_ROW:
                    raise Stop("unavailable", "too_many_refusals") from None
                raise Refused() from None
            if isinstance(error, errors.RPCError):
                code = probe.RPC_FAILURES.get(type(error).__name__, "telegram_rpc_error")
                raise Stop("auth_quarantined" if code in AUTH_ERRORS else "unavailable", code) from None
            code = ("timeout" if isinstance(error, asyncio.TimeoutError)
                    else "connection_failed" if isinstance(error, OSError) else "unsupported_client_response")
            raise Stop("unavailable", code) from None
        self.refusals_in_a_row = 0
        return response

    def note(self, counts, source, gift, response):
        from telethon import types
        kind, peer = owner_of(gift, response, types)
        counts["gifts"] += 1
        counts["owner_" + kind] += 1
        self.seen.add(gift.slug)
        if kind == "telegram":
            if peer is None:
                counts["owner_unreadable"] += 1
            else:
                key = (type(peer).__name__, getattr(peer, "user_id", None) or getattr(peer, "channel_id", None))
                if key not in self.owners["listed"]:
                    self.owners[source].setdefault(key, peer)

    async def read_listed(self, client, catalog):
        from telethon import functions, types
        candidates = [gift for gift in catalog.gifts
                      if type(getattr(gift, "availability_resale", None)) is int and gift.availability_resale > 0]
        if not candidates:
            raise Stop("unavailable", "no_listed_collection")
        for gift in self.chooser.sample(candidates, min(self.settings["collections"], len(candidates))):
            try:
                response = await self.request(client, functions.payments.GetResaleStarGiftsRequest(
                    gift_id=gift.id, offset="", limit=PAGE, attributes_hash=0))
            except Refused:
                continue
            self.adapter.expect(response, "payments.resaleStarGifts")
            self.listed["pages"] += 1
            issued, prefix = 0, None
            for item in response.gifts:
                if isinstance(item, types.StarGiftUnique):
                    self.note(self.listed, "listed", item, response)
                    prefix = item.slug.rsplit("-", 1)[0]
                    issued = max(issued, item.availability_issued, item.num)
            if prefix:
                self.collections.append((prefix, issued))

    async def read_number(self, client):
        """One random number of a sampled collection, listed or not."""
        from telethon import functions, types
        prefix, issued = self.chooser.choice(self.collections)
        self.numbers["reads"] += 1
        try:
            response = await self.request(client, functions.payments.GetUniqueStarGiftRequest(
                slug=f"{prefix}-{self.chooser.randint(1, issued)}"))
        except Refused:
            self.numbers["refused"] += 1
            return
        self.adapter.expect(response, "payments.uniqueStarGift")
        if not isinstance(response.gift, types.StarGiftUnique):
            raise Stop("unavailable", "unsupported_client_response")
        self.note(self.numbers, "numbers", response.gift, response)

    async def read_profile(self, client, source, peer):
        from telethon import functions, types
        counts = self.profiles[source]
        counts["sampled"] += 1
        offset, total, returned, known, hosted, finished = "", 0, 0, 0, 0, False
        slugs = set()
        for _ in range(self.settings["pages_per_owner"]):
            counts["requests"] += 1
            try:
                # Collectible gifts only.
                response = await self.request(client, functions.payments.GetSavedStarGiftsRequest(
                    peer=peer, offset=offset, limit=PAGE, exclude_unlimited=True, exclude_upgradable=True,
                    exclude_unupgradable=True))
            except Refused:
                counts["refused"] += 1
                return
            if not isinstance(response, types.payments.SavedStarGifts):
                raise Stop("unavailable", "unsupported_client_response")
            total = response.count
            for saved in response.gifts:
                # Only the gift itself is read, never who sent it or why.
                gift = saved.gift
                if not isinstance(gift, types.StarGiftUnique):
                    continue
                returned += 1
                slugs.add(gift.slug)
                hosted += getattr(gift, "host_id", None) is not None
            offset = response.next_offset
            if not offset:
                finished = True
                break
        known = len(slugs & self.seen)
        self.seen |= slugs
        counts["read"] += 1
        counts["collectibles_returned"] += returned
        counts["collectibles_reported"] += max(total, returned)
        counts["already_known"] += known
        counts["hosted"] += hosted
        counts["unfinished"] += not finished
        if max(total, returned):
            counts["size"][bucket(max(total, returned))] += 1
        else:
            counts["empty"] += 1

    def finish_profiles(self):
        for counts in self.profiles.values():
            # Only pages actually read count, so a long profile is not overstated.
            if counts["requests"]:
                counts["new_gifts_per_request"] = round(
                    max(counts["collectibles_returned"] - counts["already_known"], 0) / counts["requests"], 3)

    async def hold_rate(self, client):
        seconds = self.settings["soak_minutes"] * 60
        if not seconds or not self.collections:
            return
        started, first = self.clock(), self.source_calls
        try:
            while self.clock() - started < seconds:
                await self.read_number(client)
        except Stop as stop:
            if stop.outcome == "flood_wait":
                self.soak["flood_wait_after_seconds"] = round(self.clock() - started)
            raise
        finally:
            elapsed = self.clock() - started
            self.soak["seconds"] = round(elapsed)
            self.soak["requests"] = self.source_calls - first
            self.soak["achieved_rps"] = round(self.soak["requests"] / elapsed, 3) if elapsed > 0 else None

    async def __call__(self, client, catalog):
        # The login helper has just read the catalog.
        self.source_calls, self.last_start = 1, self.clock()
        try:
            self.adapter.sanitize_catalog(catalog)
            await self.read_listed(client, catalog)
            if not self.collections:
                raise Stop("unavailable", "no_listed_gift")
            for _ in range(self.settings["numbers"]):
                await self.read_number(client)
            for source in ("listed", "numbers"):
                peers = list(self.owners[source].values())
                for peer in self.chooser.sample(peers, min(self.settings["owners_per_source"], len(peers))):
                    await self.read_profile(client, source, peer)
            await self.hold_rate(client)
        except Stop as stop:
            self.stop = stop
        except Exception:
            self.stop = Stop("unavailable", "unsupported_client_response")
        finally:
            self.finish_profiles()
        return {"status": "unavailable" if self.stop else "connected"}

    def report(self, connection):
        from telethon.tl.alltlobjects import LAYER
        stop = self.stop
        if stop is None and connection["status"] != "connected":
            code = connection.get("error_code", "unsupported_client_response")
            outcome = ("auth_quarantined" if code in AUTH_ERRORS
                       else "flood_wait" if connection["status"] == "flood_wait" else "unavailable")
            stop = Stop(outcome, code, connection.get("wait_seconds"))
        yields = {source: counts["new_gifts_per_request"] for source, counts in self.profiles.items()}
        requests = sum(counts["requests"] for counts in self.profiles.values())
        new = sum(max(counts["collectibles_returned"] - counts["already_known"], 0) for counts in self.profiles.values())
        overall = round(new / requests, 3) if requests else None
        return {"schema_version": 1, "scope": "gift_coverage_measurement", "started_at": self.started_at,
                "finished_at": utc_now(), "client_layer": LAYER, "config": self.settings,
                "outcome": stop.outcome if stop else "completed", "error_code": stop.code if stop else None,
                "wait_seconds": stop.wait if stop else None, "source_calls": self.source_calls,
                "logout": connection["logout"], "listed": self.listed, "numbers": self.numbers,
                "profiles": self.profiles, "rate": self.soak,
                "projection": {"assumed_gifts": ASSUMED_GIFTS, "new_gifts_per_request": overall,
                               "from_listed_owners": yields["listed"], "from_number_owners": yields["numbers"],
                               "days_at_1_rps": days(overall, 1), "days_at_3_rps": days(overall, 3)},
                "safe_rate_rps": None}


def validate_report(report):
    from jsonschema import Draft202012Validator, FormatChecker
    Draft202012Validator(json.loads(SCHEMA.read_text(encoding="utf-8")), format_checker=FormatChecker()).validate(report)
    if (report["outcome"] == "completed") != (report["error_code"] is None):
        raise ValueError()
    if (report["outcome"] == "flood_wait") != (report["wait_seconds"] is not None):
        raise ValueError()


def saved_session(envelope_path, broker_url, environ, factory=None):
    """A client on a saved session. The session string stays inside the broker
    projection and the client; nothing is written back."""
    from falcn_tg_ingest.resale_adapter import BrokerSessionProvider, _default_client_factory

    subject = json.loads(Path(envelope_path).read_text(encoding="utf-8"))["subject_id"]
    made = []

    def keep(session_string, api_id, api_hash):
        made.append((factory or _default_client_factory)(session_string, api_id, api_hash))
        return made[0]

    BrokerSessionProvider(
        base_url=broker_url, subject_id=subject, envelope_path=envelope_path, client_factory=keep,
        api_id=int(environ["LOCHIN_TELEGRAM_API_ID"]), api_hash=environ["LOCHIN_TELEGRAM_API_HASH"]).get_client()
    return made[0]


async def run_saved(runner, client):
    """Never log out: that would end the saved session for the backfill too."""
    from telethon import errors, functions

    connection = {"status": "unavailable", "logout": "not_needed"}
    try:
        await asyncio.wait_for(client.connect(), 30)
        catalog = await asyncio.wait_for(client(functions.payments.GetStarGiftsRequest(hash=0)), 30)
        connection.update(await runner(client, catalog))
    except Exception as error:
        wait = probe.telegram_wait_seconds(error, errors)
        if wait is not None:
            connection.update(status="flood_wait", error_code="flood_wait", wait_seconds=wait)
        else:
            code = probe.RPC_FAILURES.get(type(error).__name__, "connection_failed")
            connection["error_code"] = code
    finally:
        try:
            await client.disconnect()
        except Exception:
            pass
    return connection


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--credentials", type=Path, default=probe.default_credentials())
    parser.add_argument("--output", type=Path, help="New report file; counts only")
    parser.add_argument("--check", type=Path, help="Validate a report offline")
    parser.add_argument("--envelope-path", type=Path, help="Use a saved server session instead of logging in")
    parser.add_argument("--broker-url", default="http://127.0.0.1:8091")
    parser.add_argument("--rate", type=int, default=1, help="1 to 3 requests a second")
    parser.add_argument("--collections", type=int, default=5, help="resale pages of 100 listed gifts to read")
    parser.add_argument("--numbers", type=int, default=60, help="random gift numbers to read")
    parser.add_argument("--owners", type=int, default=30, help="profiles to read from each of the two sources")
    parser.add_argument("--pages", type=int, default=3, help="pages of 100 gifts per profile, at most")
    parser.add_argument("--soak-minutes", type=int, default=0, help="afterwards, hold --rate for this long")
    args = parser.parse_args()
    try:
        if args.check:
            data = args.check.read_bytes()
            if len(data) > MAX_REPORT_BYTES:
                raise ValueError()
            report = json.loads(data)
            validate_report(report)
            print(json.dumps({"status": "validated", "outcome": report["outcome"]}, indent=2))
            return 0
        settings = config(args.rate, args.collections, args.numbers, args.owners, args.pages, args.soak_minutes)
        if (args.output is None or args.output.exists() or args.output.resolve() == args.credentials.resolve()
                or args.output.resolve().is_relative_to(ROOT / "api") or args.output.resolve().is_relative_to(ROOT / "ops")):
            parser.error("Choose a new --output file outside api/ and ops/")
        runner = Coverage(settings)
        if args.envelope_path:
            async def saved():
                return await run_saved(runner, saved_session(args.envelope_path, args.broker_url, os.environ))
            connection = asyncio.run(saved())
        else:
            connection = asyncio.run(probe.probe_telegram(probe.load_credentials(args.credentials), after_catalog=runner))
        report = runner.report(connection)
        try:
            validate_report(report)
            checked = True
        except ImportError:
            # The server environment has no jsonschema; check with --check.
            checked = False
        data = (json.dumps(report, indent=2, allow_nan=False) + "\n").encode("utf-8")
        if len(data) > MAX_REPORT_BYTES:
            raise ValueError()
        args.output.parent.mkdir(parents=True, exist_ok=True)
        with args.output.open("xb") as stream:
            stream.write(data)
        result = {"status": "recorded", "outcome": report["outcome"], "error_code": report["error_code"],
                  "wait_seconds": report["wait_seconds"], "source_calls": report["source_calls"],
                  "logout": report["logout"], "projection": report["projection"], "schema_checked": checked}
    except (KeyboardInterrupt, EOFError):
        result = {"status": "cancelled"}
    except Exception:
        # Exception text can contain private request or response data.
        result = {"status": "unavailable", "error_code": "invalid_or_unavailable_measurement"}
    print(json.dumps(result, indent=2))
    return 0 if result.get("outcome") == "completed" else 2


if __name__ == "__main__":
    sys.exit(main())
