"""Bounded Telegram live-trial runner contracts (offline fakes only).

No live Telegram auth, broker or network is used.  The trial runs
against the real ``ResalePageSource`` over a fake ``fetch_resale_page``
client with a fake clock, exactly like test_tg_resale_adapter.py, and
the runner's own guards are exercised through ``main`` with a spy
source factory so any accidental client construction fails the test.
"""

import contextlib
import datetime as dt
import io
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "ops"))
sys.path.insert(0, str(ROOT / "services/tg-ingest"))

from telethon import types

import run_telegram_trial as trial
from lochin_tg_ingest.resale_adapter import ResalePageSource

GIFT_ID = "5000000000000000001"
OTHER_GIFT_ID = "5000000000000000009"
SUBJECT = "123e4567-e89b-42d3-a456-426614174000"
SESSION_SENTINEL = "synthetic-trial-session-string-value"
API_HASH = "0123456789abcdef0123456789abcdef"

COLL_A = {"gift_id": GIFT_ID, "slug_prefix": "FixtureBloom"}
COLL_B = {"gift_id": OTHER_GIFT_ID, "slug_prefix": "SecondBloom"}


class FloodWaitError(Exception):
    def __init__(self, seconds, message="synthetic-wait"):
        super().__init__(message)
        self.seconds = seconds


def _no_serialize():
    raise AssertionError("Whole TL serialization is forbidden")


def make_document(tag):
    document = types.Document(
        id=6000000000000000000 + tag, access_hash=777,
        file_reference=b"PRIVATE_SECRET_REFERENCE", date=dt.datetime(2026, 12, 1, tzinfo=dt.UTC),
        mime_type="application/x-tgsticker", size=100, dc_id=1, attributes=[])
    document.to_dict = _no_serialize
    return document


def make_gift(num, *, price=100, currency="STARS", gift_id=5000000000000000001,
              listed=True, prefix="FixtureBloom"):
    document = make_document(num)
    attributes = [
        types.StarGiftAttributeModel("Alpha", document, types.StarGiftAttributeRarity(15)),
        types.StarGiftAttributePattern("Orbit", document, types.StarGiftAttributeRarityRare()),
        types.StarGiftAttributeBackdrop("Charcoal", 77, 0x2c2c2c, 0xb0b0b, 0x4a4a4a, 0xffffff,
                                        types.StarGiftAttributeRarityLegendary()),
        types.StarGiftAttributeOriginalDetails(
            recipient_id=types.PeerUser(8800001),
            date=dt.datetime(2026, 12, 1, tzinfo=dt.UTC), sender_id=types.PeerUser(8800002),
            message=types.TextWithEntities("PRIVATE_SECRET_MESSAGE", [])),
    ]
    gift = types.StarGiftUnique(
        id=7000000000000000000 + num, gift_id=gift_id,
        title="A display name", slug="%s-%d" % (prefix, num), num=num, attributes=attributes,
        availability_issued=3, availability_total=100,
        owner_id=types.PeerUser(8800003), owner_name="PRIVATE_SECRET_OWNER",
        owner_address="PRIVATE_SECRET_WALLET", released_by=types.PeerUser(8800004),
        host_id=types.PeerUser(8800005), gift_address="0:" + "A" * 64)
    gift.future_optional_field = "PRIVATE_SECRET_OPTIONAL"
    gift.bidder_id = types.PeerUser(8800006)
    gift.top_bidders = "PRIVATE_SECRET_BIDDERS"
    if listed:
        if currency == "STARS":
            gift.resell_amount = [types.StarsAmount(amount=price, nanos=0)]
        else:
            gift.resell_amount = [types.StarsTonAmount(amount=price)]
    gift.to_dict = _no_serialize
    for attribute in attributes:
        attribute.to_dict = _no_serialize
    return gift


class RawPage:
    def __init__(self, gifts, next_offset=None):
        self.gifts = gifts
        self.next_offset = next_offset
        self.count = len(gifts)
        self.users = "PRIVATE_SECRET_USERS"
        self.chats = "PRIVATE_SECRET_CHATS"
        self.attributes = "PRIVATE_SECRET_ATTRIBUTES"
        self.counters = "PRIVATE_SECRET_COUNTERS"

    def to_dict(self):
        raise AssertionError("Whole TL serialization is forbidden")


class FakeResaleClient:
    def __init__(self, items):
        self.items = list(items)
        self.calls = []

    async def fetch_resale_page(self, gift_id, offset, limit):
        self.calls.append((gift_id, offset, limit))
        if not self.items:
            raise AssertionError("fake client called more often than queued")
        item = self.items.pop(0)
        if isinstance(item, BaseException):
            raise item
        return item


class FakeClock:
    def __init__(self, start=1000.0):
        self.now = start
        self.sleeps = []

    def monotonic(self):
        return self.now

    async def sleep(self, delay):
        self.sleeps.append(delay)
        self.now += delay

    def wall(self):
        return dt.datetime(2026, 12, 12, tzinfo=dt.UTC)


def make_source(client, clock):
    return ResalePageSource(client=client, monotonic=clock.monotonic,
                            sleep=clock.sleep, wall_now=clock.wall)


async def run_with(items, collections, clock=None, snapshot=None, **kw):
    clock = clock or FakeClock()
    client = FakeResaleClient(items)
    source = make_source(client, clock)
    kw.setdefault("max_pages", 10)
    kw.setdefault("max_listings", 1000)
    kw.setdefault("max_seconds", 900.0)
    report = await trial.run_trial(
        source, collections, page_size=kw.pop("page_size", 100), snapshot=snapshot,
        monotonic=clock.monotonic, wall_now=clock.wall,
        stop_requested=kw.pop("stop_requested", None),
        session_mode="memory", code_ver="testcode", **kw)
    return report, client, clock


def gift_b(num, **kw):
    kw.setdefault("gift_id", int(OTHER_GIFT_ID))
    kw.setdefault("prefix", "SecondBloom")
    return make_gift(num, **kw)


class DryRunAndGuardTests(unittest.TestCase):
    def _spy(self, source=None):
        calls = []

        def factory(args, environ):
            calls.append(args)
            if source is None:
                raise AssertionError("client/source must not be constructed")
            return source

        return factory, calls

    def _main(self, argv, environ, factory, clock=None, **kw):
        clock = clock or FakeClock()
        kw.setdefault("stop_requested", lambda: False)
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = trial.main(argv, environ=environ, source_factory=factory,
                              monotonic=clock.monotonic, sleep=clock.sleep,
                              wall_now=clock.wall, **kw)
        return code, out.getvalue()

    def test_dry_run_exits_zero_without_constructing_client(self):
        factory, calls = self._spy()
        code, out = self._main(
            ["--collection", "%s:FixtureBloom" % GIFT_ID], {}, factory)
        self.assertEqual(code, 0)
        self.assertEqual(calls, [])
        plan = json.loads(out)
        self.assertEqual(plan["mode"], "dry-run")
        self.assertEqual(plan["network"], "none")
        self.assertFalse(plan["client_constructed"])
        self.assertEqual(plan["collections"], [COLL_A])
        self.assertEqual(plan["pacing"], {"max_rps": 1.0, "one_in_flight": True})
        self.assertEqual(plan["coverage_without_snapshot"], "denominator_unavailable")

    def test_live_without_confirm_refused_zero_construction(self):
        factory, calls = self._spy()
        with tempfile.TemporaryDirectory() as folder:
            results = Path(folder) / "results"
            argv = ["--live", "--session", "memory",
                    "--collection", "%s:FixtureBloom" % GIFT_ID,
                    "--max-collections", "1", "--max-pages", "2",
                    "--results-dir", str(results),
                    "--output", str(results / "report.json")]
            code, out = self._main(argv, {}, factory)
            self.assertEqual(code, 2)
            self.assertEqual(calls, [])
            self.assertIn("LOCHIN_TRIAL_CONFIRM=1", out)
            self.assertFalse((results / "report.json").exists())

    def test_live_without_bounds_or_token_refused(self):
        base_env = {"LOCHIN_TRIAL_CONFIRM": "1",
                    "LOCHIN_TELEGRAM_API_ID": "12345",
                    "LOCHIN_TELEGRAM_API_HASH": API_HASH,
                    "LOCHIN_TELEGRAM_SESSION_STRING": SESSION_SENTINEL}
        with tempfile.TemporaryDirectory() as folder:
            results = Path(folder) / "results"
            common = ["--collection", "%s:FixtureBloom" % GIFT_ID,
                      "--results-dir", str(results),
                      "--output", str(results / "report.json")]
            cases = [
                # bounds not explicit
                (["--live", "--session", "memory"] + common, dict(base_env)),
                # broker: short token
                (["--live", "--session", "broker", "--broker-url", "http://127.0.0.1:8091",
                  "--subject-id", SUBJECT, "--envelope-path", str(Path(folder) / "env.json"),
                  "--max-collections", "1", "--max-pages", "1"] + common,
                 {**base_env, "LOCHIN_CUSTODY_TOKEN": "short"}),
                # broker: non-loopback URL
                (["--live", "--session", "broker", "--broker-url", "http://203.0.113.9:8091",
                  "--subject-id", SUBJECT, "--envelope-path", str(Path(folder) / "env.json"),
                  "--max-collections", "1", "--max-pages", "1"] + common,
                 {**base_env, "LOCHIN_CUSTODY_TOKEN": "x" * 40}),
                # output outside results dir
                (["--live", "--session", "memory", "--max-collections", "1",
                  "--max-pages", "1", "--collection", "%s:FixtureBloom" % GIFT_ID,
                  "--results-dir", str(results),
                  "--output", str(Path(folder) / "elsewhere.json")], dict(base_env)),
            ]
            for argv, env in cases:
                with self.subTest(argv=argv[1:4]):
                    factory, calls = self._spy()
                    code, out = self._main(argv, env, factory)
                    self.assertEqual(code, 2)
                    self.assertEqual(calls, [])
                    self.assertIn("refused", out)
                    self.assertNotIn(SESSION_SENTINEL, out)
                    self.assertNotIn(API_HASH, out)

    def test_import_does_not_import_telethon(self):
        code = ("import sys; sys.path.insert(0, r'%s'); sys.path.insert(0, r'%s'); "
                "import run_telegram_trial; "
                "assert 'telethon' not in sys.modules, sorted(sys.modules)\n"
                % (str(ROOT / "ops"), str(ROOT / "services/tg-ingest")))
        proc = subprocess.run([sys.executable, "-c", code], capture_output=True,
                              text=True, timeout=60, cwd=str(ROOT))
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(proc.stdout, "")

    def test_live_main_end_to_end_with_fake_source(self):
        clock = FakeClock()
        client = FakeResaleClient([
            RawPage([make_gift(2), make_gift(4)], next_offset="cursor-2"),
            RawPage([make_gift(1)], next_offset=None)])
        source = make_source(client, clock)
        factory, calls = self._spy(source)
        env = {"LOCHIN_TRIAL_CONFIRM": "1",
               "LOCHIN_TELEGRAM_API_ID": "12345",
               "LOCHIN_TELEGRAM_API_HASH": API_HASH,
               "LOCHIN_TELEGRAM_SESSION_STRING": SESSION_SENTINEL,
               "LOCHIN_TRIAL_CODE_VERSION": "testcode"}
        with tempfile.TemporaryDirectory() as folder:
            results = Path(folder) / "results"
            output = results / "report.json"
            argv = ["--live", "--session", "memory",
                    "--collection", "%s:FixtureBloom" % GIFT_ID,
                    "--max-collections", "1", "--max-pages", "5",
                    "--results-dir", str(results), "--output", str(output)]
            code, _out = self._main(argv, env, factory, clock=clock)
            self.assertEqual(code, 0)
            self.assertEqual(len(calls), 1)
            text = output.read_text(encoding="utf-8")
            report = json.loads(text)
            self.assertEqual(report["outcome"], "completed")
            self.assertEqual(report["totals"]["pages_fetched"], 2)
            self.assertEqual(report["totals"]["listings_seen"], 3)
            self.assertEqual(report["code_version"], "testcode")
            for secret in ("PRIVATE_SECRET", SESSION_SENTINEL, API_HASH, "8800001"):
                self.assertNotIn(secret, text)
            # Exclusive create: a second run to the same path is refused
            # before any further construction.
            code2, _ = self._main(argv, env, factory, clock=clock)
            self.assertEqual(code2, 2)
            self.assertEqual(len(calls), 1)


class TrialAggregationTests(unittest.IsolatedAsyncioTestCase):
    async def test_multi_page_multi_collection_aggregates(self):
        report, client, _clock = await run_with([
            RawPage([make_gift(2), make_gift(4)], next_offset="cursor-2"),
            RawPage([make_gift(1)], next_offset=None),
            RawPage([gift_b(5), gift_b(6)], next_offset=None),
        ], [COLL_A, COLL_B])
        self.assertEqual(report["outcome"], "completed")
        self.assertEqual(report["totals"]["pages_fetched"], 3)
        self.assertEqual(report["totals"]["listings_seen"], 5)
        self.assertEqual(report["totals"]["distinct_listings"], 5)
        self.assertEqual(report["totals"]["collections_probed"], 2)
        row_a, row_b = report["collections"]
        self.assertEqual((row_a["pages_fetched"], row_a["listings_seen"],
                          row_a["distinct_listings"]), (2, 3, 3))
        self.assertEqual((row_b["pages_fetched"], row_b["listings_seen"]), (1, 2))
        # No snapshot: denominator stays unavailable, never invented.
        for row in (row_a, row_b):
            self.assertEqual(row["coverage"]["status"], "denominator_unavailable")
            self.assertIsNone(row["coverage"]["issued"])
            self.assertIsNone(row["coverage"]["coverage_gap_estimate"])
        self.assertEqual(row_a["coverage"]["observed_distinct"], 3)
        self.assertEqual(report["achieved_rps"], 1.0)
        self.assertEqual(report["limits"]["max_rps"], 1.0)
        text = json.dumps(report)
        for secret in ("PRIVATE_SECRET", "8800001", "FixtureBloom-2", "SecondBloom-5"):
            self.assertNotIn(secret, text)

    async def test_flood_wait_stops_whole_trial_without_retry(self):
        report, client, _clock = await run_with([
            RawPage([make_gift(1)], next_offset="cursor-1"),
            FloodWaitError(30, "PRIVATE_SECRET_FLOOD"),
            RawPage([gift_b(5)], next_offset=None),
        ], [COLL_A, COLL_B])
        self.assertEqual(report["outcome"], "flood_wait_stopped")
        row_a, row_b = report["collections"]
        self.assertEqual(row_a["outcome"], "flood_wait_stopped")
        self.assertEqual(row_a["wait_seconds"], 30)
        self.assertEqual(row_a["errors_by_kind"], {"flood_wait": 1})
        self.assertEqual(row_b["outcome"], "not_run")
        self.assertEqual(row_b["pages_fetched"], 0)
        self.assertEqual(len(client.calls), 2)  # no retry, no next collection
        self.assertEqual(report["totals"]["errors_by_kind"], {"flood_wait": 1})
        self.assertNotIn("PRIVATE_SECRET", json.dumps(report))

    async def test_snapshot_coverage_gap_estimate(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "snapshot.json"
            path.write_text(json.dumps({"schema_version": 1, "collections": [
                {"gift_id": GIFT_ID, "issued": 10, "known_nums": [1, 2, 3]},
                {"gift_id": OTHER_GIFT_ID, "issued": None, "known_nums": []},
            ]}))
            snapshot = trial.load_snapshot(path)
        report, _client, _clock = await run_with([
            RawPage([make_gift(2), make_gift(4), make_gift(1)], next_offset=None),
            RawPage([gift_b(7)], next_offset=None),
        ], [COLL_A, COLL_B], snapshot=snapshot)
        cov_a, cov_b = (r["coverage"] for r in report["collections"])
        self.assertEqual(cov_a["status"], "available")
        self.assertEqual(cov_a["issued"], 10)
        self.assertEqual(cov_a["snapshot_known_distinct"], 3)
        self.assertEqual(cov_a["known_after_distinct"], 4)  # {1,2,3} + observed {1,2,4}
        self.assertEqual(cov_a["coverage_gap_estimate"], 6)
        self.assertEqual(cov_b["status"], "denominator_unavailable")
        self.assertIsNone(cov_b["coverage_gap_estimate"])

    async def test_page_listings_and_time_caps(self):
        # Page cap: collection A stops at cap, B still proceeds.
        report, _c, _cl = await run_with([
            RawPage([make_gift(1)], next_offset="cursor-1"),
            RawPage([gift_b(5)], next_offset=None),
        ], [COLL_A, COLL_B], max_pages=1)
        self.assertEqual(report["collections"][0]["outcome"], "page_cap")
        self.assertEqual(report["collections"][1]["outcome"], "completed")
        self.assertEqual(report["outcome"], "completed")
        # Listings cap: hard stop for the whole trial.
        report, client, _cl = await run_with([
            RawPage([make_gift(1), make_gift(2)], next_offset="cursor-2"),
            RawPage([gift_b(5)], next_offset=None),
        ], [COLL_A, COLL_B], max_listings=2)
        self.assertEqual(report["outcome"], "listings_cap_stopped")
        self.assertEqual(report["collections"][0]["outcome"], "listings_cap")
        self.assertEqual(report["collections"][1]["outcome"], "not_run")
        self.assertEqual(len(client.calls), 1)
        # Time budget: fake clock advances 1s per paced start.
        report, _c, _cl = await run_with([
            RawPage([make_gift(1)], next_offset="cursor-1"),
            RawPage([make_gift(2)], next_offset="cursor-2"),
            RawPage([make_gift(3)], next_offset=None),
        ], [COLL_A], max_seconds=0.5)
        self.assertEqual(report["outcome"], "time_budget_stopped")
        self.assertEqual(report["collections"][0]["pages_fetched"], 2)

    async def test_per_collection_error_isolation(self):
        report, _c, _cl = await run_with([
            RuntimeError("PRIVATE_SECRET_UPSTREAM"),
            RawPage([gift_b(5)], next_offset=None),
        ], [COLL_A, COLL_B])
        row_a, row_b = report["collections"]
        self.assertEqual(row_a["outcome"], "error")
        self.assertEqual(row_a["errors_by_kind"], {"source": 1})
        self.assertEqual(row_b["outcome"], "completed")
        self.assertEqual(report["outcome"], "completed")
        self.assertNotIn("PRIVATE_SECRET", json.dumps(report))

    async def test_stop_requested_interrupts_gracefully(self):
        state = {"checks": 0}

        def stop():
            state["checks"] += 1
            return state["checks"] > 1

        report, client, _cl = await run_with([
            RawPage([make_gift(1)], next_offset="cursor-1"),
            RawPage([make_gift(2)], next_offset=None),
        ], [COLL_A, COLL_B], stop_requested=stop)
        self.assertEqual(report["outcome"], "interrupted")
        self.assertEqual(report["collections"][0]["outcome"], "interrupted")
        self.assertEqual(report["collections"][0]["pages_fetched"], 1)
        self.assertEqual(report["collections"][1]["outcome"], "not_run")
        self.assertEqual(len(client.calls), 1)

    async def test_malformed_inputs_fail_closed(self):
        with tempfile.TemporaryDirectory() as folder:
            bad = Path(folder) / "bad.json"
            bad.write_text(json.dumps({"schema_version": 1, "collections": [
                {"gift_id": "plain-title", "slug_prefix": "FixtureBloom"}]}))
            with self.assertRaises(trial.TrialConfigError):
                trial.load_collections(bad)
            dup = Path(folder) / "dup.json"
            dup.write_text(json.dumps([
                {"gift_id": GIFT_ID, "slug_prefix": "FixtureBloom"},
                {"gift_id": GIFT_ID, "slug_prefix": "FixtureBloom"}]))
            with self.assertRaises(trial.TrialConfigError):
                trial.load_collections(dup)
            snap = Path(folder) / "snap.json"
            snap.write_text(json.dumps({"schema_version": 1, "collections": [
                {"gift_id": GIFT_ID, "issued": "10", "known_nums": []}]}))
            with self.assertRaises(trial.TrialConfigError):
                trial.load_snapshot(snap)


if __name__ == "__main__":
    unittest.main()
