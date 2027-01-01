"""Backfill runner + detail-probe contracts (offline fakes only).

The runner is exercised against a page-dict fake source (the exact
shape ResalePageSource returns); the adapter detail path is exercised
against synthetic Telethon-shaped gifts, mirroring
test_tg_resale_adapter.py. No network, no session, no live auth.
"""

import asyncio
import datetime as dt
import json
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))
sys.path.insert(0, str(ROOT / "ops"))

from telethon import types  # noqa: E402

import run_backfill  # noqa: E402
from falcn_tg_ingest.resale_adapter import (  # noqa: E402
    ResaleFloodWaitError,
    ResalePageSource,
    ResaleSanitizationError,
    ResaleSlugInvalidError,
)

OBSERVED = "2026-12-12T00:00:00Z"
GIFT_ID = "5000000000000000001"


def gift_fact(num, *, issued=5, total=10, gift_id=GIFT_ID):
    return {
        "schema_version": 1, "source": "telegram", "provider": "telegram",
        "observed_at": OBSERVED, "gift_id": gift_id,
        "slug": "TestBloom-%d" % num, "num": num, "nft_address": None,
        "attributes": {}, "crafted": False, "burned": False,
        "custody": "in_telegram", "issued": issued, "total": total,
    }


def listing_fact(num, price="100", *, gift_id=GIFT_ID):
    return {
        "schema_version": 1, "source": "telegram", "provider": "telegram",
        "observed_at": OBSERVED, "gift_id": gift_id,
        "slug": "TestBloom-%d" % num, "num": num, "market": "telegram",
        "currency": "STARS", "price_native": price,
        "listed_at": OBSERVED, "price_changed_at": OBSERVED,
    }


class FloodWaitError(Exception):
    def __init__(self, seconds=30):
        self.seconds = seconds


class StargiftSlugInvalidError(Exception):
    pass


class FakeBackfillSource:
    """Page-dict fake implementing resale_page/gift_detail."""

    def __init__(self, *, pages, details=None, detail_errors=None):
        self.pages = list(pages)
        self.details = details or {}
        self.detail_errors = detail_errors or {}
        self.detail_calls = []
        self.page_calls = []

    async def resale_page(self, gift_id, offset="", limit=100, sort_by_price=False):
        self.page_calls.append((gift_id, offset, limit))
        self.sort_by_price_calls = getattr(self, "sort_by_price_calls", [])
        self.sort_by_price_calls.append(bool(sort_by_price))
        item = self.pages.pop(0)
        if isinstance(item, Exception):
            raise item
        return item

    async def gift_detail(self, slug):
        self.detail_calls.append(slug)
        if slug in self.detail_errors:
            raise self.detail_errors[slug]
        return self.details[slug]


class PerCollectionSource:
    """Fake source dispatching resale_page by gift_id (one outcome).

    An outcome is a page dict or an exception instance to raise.
    """

    def __init__(self, *, pages_by_gift_id, details=None):
        self.pages_by_gift_id = dict(pages_by_gift_id)
        self.details = details or {}
        self.page_calls = []
        self.detail_calls = []

    async def resale_page(self, gift_id, offset="", limit=100):
        self.page_calls.append((gift_id, offset, limit))
        outcome = self.pages_by_gift_id[gift_id]
        if isinstance(outcome, Exception):
            raise outcome
        return outcome

    async def gift_detail(self, slug):
        self.detail_calls.append(slug)
        return self.details[slug]


def _single_page(gift_id):
    return {"listings": [listing_fact(1, gift_id=gift_id)],
            "gifts": [gift_fact(1, issued=1, total=1, gift_id=gift_id)],
            "next_offset": "", "has_more": False}


def _journal_records(journal_dir, gift_id):
    path = Path(journal_dir) / ("%s.jsonl" % gift_id)
    return [json.loads(line) for line in path.read_text(encoding="utf-8").splitlines() if line.strip()]


CATALOG = [{"gift_id": GIFT_ID, "title": "Test Bloom", "issued": None, "total": 10}]


class RunnerLogicTests(unittest.IsolatedAsyncioTestCase):
    async def test_full_backfill_complete_with_gap_probes(self):
        source = FakeBackfillSource(
            pages=[{"listings": [listing_fact(2), listing_fact(4)],
                    "gifts": [gift_fact(2), gift_fact(4)],
                    "next_offset": "", "has_more": False, "count": 2}],
            details={
                "TestBloom-1": {"gift": gift_fact(1), "listing": listing_fact(1)},
                "TestBloom-5": {"gift": gift_fact(5), "listing": None},
            },
            detail_errors={"TestBloom-3": ResaleSlugInvalidError()},
        )
        bundle = await run_backfill.run_backfill(source, CATALOG)
        self.assertTrue(bundle["complete"])
        self.assertEqual([g["num"] for g in bundle["gifts"]], [2, 4, 1, 5])
        self.assertEqual([l["num"] for l in bundle["listings"]], [2, 4, 1])
        self.assertEqual(bundle["invalid_nums"],
                         [{"gift_id": GIFT_ID, "num": 3, "observed_at": bundle["observed_at"]}])
        self.assertEqual(bundle["collections"], [{
            "gift_id": GIFT_ID, "title": "Test Bloom",
            "issued": 5, "total": 10, "slug_prefix": "TestBloom",
            "sweep_complete": True, "floor_pass": False, "floor_order_ok": True,
        }])
        self.assertEqual(source.detail_calls, ["TestBloom-1", "TestBloom-3", "TestBloom-5"])

    async def test_partial_sweep_is_never_complete(self):
        source = FakeBackfillSource(
            pages=[{"listings": [listing_fact(2)],
                    "gifts": [gift_fact(2)],
                    "next_offset": "cursor-2", "has_more": True}],
            details={("TestBloom-%d" % n): {"gift": gift_fact(n), "listing": None}
                     for n in (1, 3, 4, 5)},
        )
        bundle = await run_backfill.run_backfill(source, CATALOG, max_pages=1)
        self.assertFalse(bundle["complete"])
        self.assertEqual(len(source.page_calls), 1)

    async def test_delta_repeats_facts_until_they_are_marked_stored(self):
        def source():
            return FakeBackfillSource(
                pages=[{"listings": [listing_fact(2)], "gifts": [gift_fact(2)],
                        "next_offset": "", "has_more": False, "count": 1}],
                details={("TestBloom-%d" % n): {"gift": gift_fact(n), "listing": None}
                         for n in (1, 4, 5)},
                detail_errors={"TestBloom-3": ResaleSlugInvalidError()},
            )

        async def batch(probes, directory):
            emitted = []
            bundle = await run_backfill.run_backfill(
                source(), CATALOG, max_probes=probes, journal_dir=directory,
                replay_done=False, delta=True, emitted_out=emitted)
            return bundle, emitted

        def nums(bundle):
            return ([g["num"] for g in bundle["gifts"]], [l["num"] for l in bundle["listings"]],
                    [i["num"] for i in bundle["invalid_nums"]], bundle["collections"][0]["issued"])

        with tempfile.TemporaryDirectory() as directory:
            first, _ = await batch(1, directory)
            self.assertEqual(nums(first), ([2, 1], [2], [], 5))
            # Not marked: the database never confirmed it, so it all goes again.
            again, emitted = await batch(1, directory)
            self.assertEqual(nums(again), ([2, 1], [2], [3], 5))
            sidecar = Path(directory) / "batch.json.emitted.json"
            sidecar.write_text(json.dumps(emitted), encoding="utf-8")
            self.assertFalse(again["complete"])
            self.assertEqual(run_backfill.mark_applied(sidecar), 1)
            self.assertFalse(sidecar.exists())
            # Marked: only what is new, with the collection's supply intact.
            rest, _ = await batch(10, directory)
            self.assertEqual(nums(rest), ([4, 5], [], [], 5))
            self.assertEqual(_journal_records(directory, GIFT_ID)[-1]["type"], "done")

    async def test_short_flood_waits_are_sat_out(self):
        class Flooding(FakeBackfillSource):
            """The sweep page and the second gap read are refused once."""

            def __init__(self, seconds, **kwargs):
                super().__init__(**kwargs)
                self.seconds, self.refused = seconds, set()

            async def resale_page(self, *args, **kwargs):
                if "page" not in self.refused:
                    self.refused.add("page")
                    raise run_backfill.ResaleFloodWaitError(self.seconds)
                return await super().resale_page(*args, **kwargs)

            async def gift_detail(self, slug):
                if slug == "TestBloom-3" and slug not in self.refused:
                    self.refused.add(slug)
                    self.detail_calls.append(slug)
                    raise run_backfill.ResaleFloodWaitError(self.seconds)
                return await super().gift_detail(slug)

        def source(seconds):
            return Flooding(
                seconds,
                pages=[{"listings": [listing_fact(2)], "gifts": [gift_fact(2)],
                        "next_offset": "", "has_more": False, "count": 1}],
                details={("TestBloom-%d" % n): {"gift": gift_fact(n), "listing": None}
                         for n in (1, 3, 4, 5)},
            )

        clock = [0.0]

        async def sleep(seconds):
            clock[0] += seconds

        def pauses(longest=60, per_hour=20):
            return run_backfill.Pauses(longest, per_hour, clock=lambda: clock[0], sleep=sleep)

        patient, out, short = pauses(), {}, source(21)
        bundle = await run_backfill.run_backfill(short, CATALOG, park_out=out, pauses=patient)
        self.assertEqual(sorted(g["num"] for g in bundle["gifts"]), [1, 2, 3, 4, 5])
        self.assertEqual((out, patient.waited), ({}, 2))
        self.assertEqual(short.detail_calls.count("TestBloom-3"), 2)
        # Spacing grew after the gap read was refused.
        self.assertGreater(patient.interval, 1.1)
        self.assertTrue(bundle["collections"][0]["sweep_complete"])

        # Too long a wait, or too many, still ends the run.
        for limit in (pauses(longest=10), pauses(per_hour=1)):
            out = {}
            bundle = await run_backfill.run_backfill(source(21), CATALOG, park_out=out, pauses=limit)
            self.assertEqual(out, {"seconds": 21})
            self.assertFalse(bundle["complete"])

    def test_pace_eases_back_and_is_kept_between_runs(self):
        pauses = run_backfill.Pauses(60, 20, interval=2.0)
        for _ in range(run_backfill.Pauses.CLEAN):
            pauses.read()
        self.assertAlmostEqual(pauses.interval, 1.9)
        for _ in range(20):
            pauses.slow()
        self.assertEqual(pauses.interval, run_backfill.Pauses.SLOWEST)
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "pace.json"
            self.assertIsNone(run_backfill.load_pace(path))
            run_backfill.save_pace(path, pauses.interval)
            self.assertEqual(run_backfill.load_pace(path), 10.0)
            path.write_text('{"interval_seconds": "fast"}', encoding="utf-8")
            self.assertIsNone(run_backfill.load_pace(path))

    async def test_probe_bound_marks_incomplete(self):
        source = FakeBackfillSource(
            pages=[{"listings": [], "gifts": [gift_fact(2)],
                    "next_offset": "", "has_more": False}],
            details={},
        )
        bundle = await run_backfill.run_backfill(source, CATALOG, max_probes=0)
        self.assertFalse(bundle["complete"])
        self.assertEqual(source.detail_calls, [])

    async def test_max_collections_bounds_new_work_per_run(self):
        other = {"gift_id": "5000000000000000002", "title": "Other",
                 "issued": None, "total": 10}
        source = FakeBackfillSource(
            pages=[{"listings": [listing_fact(2), listing_fact(4)],
                    "gifts": [gift_fact(2), gift_fact(4)],
                    "next_offset": "", "has_more": False, "count": 2}],
            details={
                "TestBloom-1": {"gift": gift_fact(1), "listing": listing_fact(1)},
                "TestBloom-5": {"gift": gift_fact(5), "listing": None},
            },
            detail_errors={"TestBloom-3": ResaleSlugInvalidError()},
        )
        bundle = await run_backfill.run_backfill(
            source, CATALOG + [other], max_collections=1)
        self.assertFalse(bundle["complete"])
        self.assertEqual([c["gift_id"] for c in bundle["collections"]], [GIFT_ID])

    async def test_listing_only_orders_by_resale_and_never_probes(self):
        def fact(num, gift_id, issued=2):
            gift = gift_fact(num, issued=issued)
            gift["gift_id"] = gift_id
            listing = listing_fact(num)
            listing["gift_id"] = gift_id
            return gift, listing

        id_a, id_b = GIFT_ID, "5000000000000000002"
        gift_b, listing_b = fact(1, id_b)
        gift_a, listing_a = fact(1, id_a)
        catalog = [
            {"gift_id": id_a, "title": "A", "issued": None, "total": 10,
             "availability_resale": 5, "resell_min_stars": 100},
            {"gift_id": id_b, "title": "B", "issued": None, "total": 10,
             "availability_resale": 900, "resell_min_stars": 200},
            {"gift_id": "5000000000000000003", "title": "C", "issued": None,
             "total": 10, "availability_resale": None, "resell_min_stars": None},
            {"gift_id": "5000000000000000004", "title": "D", "issued": None,
             "total": 10, "availability_resale": 0, "resell_min_stars": None},
        ]
        source = FakeBackfillSource(
            pages=[
                {"listings": [listing_b], "gifts": [gift_b],
                 "next_offset": "", "has_more": False},
                {"listings": [listing_a], "gifts": [gift_a],
                 "next_offset": "", "has_more": False},
            ],
        )
        with tempfile.TemporaryDirectory() as tmp:
            stats = {}
            bundle = await run_backfill.run_backfill(
                source, catalog, listing_only=True,
                journal_dir=Path(tmp), stats_out=stats)
            # Largest resale first; zero/unknown stock never called.
            self.assertEqual([c[0] for c in source.page_calls], [id_b, id_a])
            self.assertEqual(source.detail_calls, [])
            self.assertFalse(bundle["complete"])
            self.assertTrue(stats["campaign_complete"])
            by_id = {c["gift_id"]: c for c in bundle["collections"]}
            self.assertEqual(by_id["5000000000000000003"]["issued"], None)
            journal_b = (Path(tmp) / ("%s.jsonl" % id_b)).read_text()
            self.assertIn('"blocked": "listing_only"', journal_b)

    async def test_listing_only_counts_skipped_gifts(self):
        source = FakeBackfillSource(
            pages=[{"listings": [listing_fact(2)], "gifts": [gift_fact(2)],
                    "next_offset": "", "has_more": False, "skipped_gifts": 3}],
        )
        catalog = [{"gift_id": GIFT_ID, "title": "T", "issued": None, "total": 10,
                    "availability_resale": 10}]
        stats = {}
        bundle = await run_backfill.run_backfill(
            source, catalog, listing_only=True, stats_out=stats)
        self.assertEqual(stats["skipped_gifts"], 3)
        self.assertFalse(bundle["complete"])

    async def test_skip_rate_over_five_percent_aborts_run(self):
        gifts = [gift_fact(n) for n in range(1, 19)]
        page = {"listings": [listing_fact(n) for n in range(1, 19)],
                "gifts": gifts, "next_offset": "", "has_more": False,
                "skipped_gifts": 2}  # 2/20 = 10% > 5%
        source = FakeBackfillSource(pages=[page])
        stats = {}
        catalog = [{"gift_id": GIFT_ID, "title": "T", "issued": None, "total": 10,
                    "availability_resale": 20}]
        bundle = await run_backfill.run_backfill(
            source, catalog, listing_only=True, stats_out=stats)
        self.assertTrue(stats.get("skip_abort"))
        self.assertEqual(stats.get("skipped_gifts"), 2)
        # The suspect page is discarded entirely: no facts from it.
        self.assertEqual(bundle["gifts"], [])
        self.assertEqual(bundle["listings"], [])

    async def test_skip_rate_exactly_five_percent_passes(self):
        gifts = [gift_fact(n) for n in range(1, 20)]
        page = {"listings": [listing_fact(n) for n in range(1, 20)],
                "gifts": gifts, "next_offset": "", "has_more": False,
                "skipped_gifts": 1}  # 1/20 = 5% exactly, not over
        source = FakeBackfillSource(pages=[page])
        catalog = [{"gift_id": GIFT_ID, "title": "T", "issued": None, "total": 10,
                    "availability_resale": 20}]
        stats = {}
        bundle = await run_backfill.run_backfill(
            source, catalog, listing_only=True, stats_out=stats)
        self.assertFalse(stats.get("skip_abort"))
        self.assertEqual(len(bundle["gifts"]), 19)
        self.assertEqual(stats.get("skipped_gifts"), 1)

    async def test_listing_only_journals_reported_count(self):
        source = FakeBackfillSource(
            pages=[{"listings": [listing_fact(1)], "gifts": [gift_fact(1)],
                    "next_offset": "", "has_more": False, "count": 1}],
        )
        catalog = [{"gift_id": GIFT_ID, "title": "T", "issued": None, "total": 10,
                    "availability_resale": 42}]
        with tempfile.TemporaryDirectory() as tmp:
            stats = {}
            bundle = await run_backfill.run_backfill(
                source, catalog, listing_only=True,
                journal_dir=Path(tmp), stats_out=stats)
            self.assertEqual(stats.get("reported_counts"), {GIFT_ID: 1})
            journal_text = (Path(tmp) / ("%s.jsonl" % GIFT_ID)).read_text(encoding="utf-8")
            self.assertIn('"count": 1', journal_text)
            self.assertEqual(bundle["collections"][0]["sweep_complete"], True)

    async def test_sweep_complete_requires_count_coverage_and_single_run(self):
        # A sweep that saw under 95% of the reported count removes nothing.
        catalog = [{"gift_id": GIFT_ID, "title": "T", "issued": None, "total": 10,
                    "availability_resale": 100}]
        for seen, complete in ((94, False), (95, True)):
            source = FakeBackfillSource(
                pages=[{"listings": [listing_fact(n) for n in range(1, seen + 1)],
                        "gifts": [gift_fact(n) for n in range(1, seen + 1)],
                        "next_offset": "", "has_more": False, "count": 100}],
            )
            bundle = await run_backfill.run_backfill(source, catalog, listing_only=True)
            self.assertEqual(bundle["collections"][0]["sweep_complete"], complete, seen)

    async def test_floor_only_single_price_page_no_probes_no_journal(self):
        def listing_with(slug_num, currency, price):
            item = listing_fact(slug_num)
            item["currency"] = currency
            item["price_native"] = price
            return item

        source = FakeBackfillSource(
            pages=[{"listings": [listing_with(1, "STARS", "80"),
                                 listing_with(2, "GRAM", "5000000000"),
                                 listing_with(3, "STARS", "100")],
                    "gifts": [gift_fact(1), gift_fact(2), gift_fact(3)],
                    "next_offset": "cursor-2", "has_more": True, "count": 500}],
        )
        catalog = [{"gift_id": GIFT_ID, "title": "T", "issued": None, "total": 10,
                    "availability_resale": 500}]
        with tempfile.TemporaryDirectory() as tmp:
            stats = {}
            bundle = await run_backfill.run_backfill(
                source, catalog, floor_only=True,
                journal_dir=Path(tmp), stats_out=stats)
            self.assertEqual(source.sort_by_price_calls, [True])
            self.assertEqual(source.detail_calls, [])
            self.assertFalse(bundle["complete"])
            self.assertEqual(bundle["collections"][0]["floor_pass"], True)
            self.assertEqual(bundle["collections"][0]["sweep_complete"], False)
            self.assertTrue(stats.get("floor_complete"))
            # Floor passes never touch journals (no sweep state pollution).
            self.assertEqual(list(Path(tmp).glob("*.jsonl")), [])

    async def test_floor_order_violation_disables_stale_for_collection_only(self):
        def listing_with(slug_num, price):
            item = listing_fact(slug_num)
            item["price_native"] = price
            return item

        source = FakeBackfillSource(
            pages=[{"listings": [listing_with(1, "100"), listing_with(2, "50")],
                    "gifts": [gift_fact(1), gift_fact(2)],
                    "next_offset": "", "has_more": False, "count": 2}],
        )
        catalog = [{"gift_id": GIFT_ID, "title": "T", "issued": None, "total": 10,
                    "availability_resale": 2}]
        stats = {}
        bundle = await run_backfill.run_backfill(
            source, catalog, floor_only=True, stats_out=stats)
        # Page facts survive; only stale marking is disabled (flag rides
        # into the bundle) and the run does not abort.
        self.assertEqual(stats.get("floor_order_bad_collections"), 1)
        self.assertEqual(len(bundle["gifts"]), 2)
        self.assertEqual(bundle["collections"][0]["floor_order_ok"], False)
        self.assertEqual(bundle["collections"][0]["floor_pass"], True)

    async def test_flood_mid_sweep_keeps_facts_and_stops(self):
        second = {"gift_id": "5000000000000000002", "title": "Second", "issued": None, "total": None}
        source = FakeBackfillSource(
            pages=[
                {"listings": [listing_fact(2)], "gifts": [gift_fact(2)],
                 "next_offset": "cursor-2", "has_more": True},
                ResaleFloodWaitError(30),
            ],
        )
        bundle = await run_backfill.run_backfill(source, CATALOG + [second])
        self.assertFalse(bundle["complete"])
        self.assertEqual([g["num"] for g in bundle["gifts"]], [2])
        self.assertEqual([c["gift_id"] for c in bundle["collections"]], [GIFT_ID])

    async def test_journal_resume_after_flood_skips_finished_work(self):
        with tempfile.TemporaryDirectory() as tmp:
            journal_dir = Path(tmp)
            park_out = {}
            first = FakeBackfillSource(
                pages=[{"listings": [listing_fact(2), listing_fact(4)],
                        "gifts": [gift_fact(2), gift_fact(4)],
                        "next_offset": "", "has_more": False}],
                details={"TestBloom-1": {"gift": gift_fact(1), "listing": listing_fact(1)}},
                detail_errors={
                    "TestBloom-3": ResaleSlugInvalidError(),
                    "TestBloom-5": ResaleFloodWaitError(30),
                },
            )
            bundle1 = await run_backfill.run_backfill(
                first, CATALOG, journal_dir=journal_dir, park_out=park_out)
            self.assertFalse(bundle1["complete"])
            self.assertEqual(park_out.get("seconds"), 30)
            self.assertEqual([g["num"] for g in bundle1["gifts"]], [2, 4, 1])

            # Resume: sweep already done in journal, only num 5 remains.
            second = FakeBackfillSource(
                pages=[],
                details={"TestBloom-5": {"gift": gift_fact(5), "listing": None}},
            )
            bundle2 = await run_backfill.run_backfill(
                second, CATALOG, journal_dir=journal_dir)
            self.assertTrue(bundle2["complete"])
            self.assertEqual(second.detail_calls, ["TestBloom-5"])
            self.assertEqual(second.page_calls, [])
            self.assertEqual(sorted(g["num"] for g in bundle2["gifts"]), [1, 2, 4, 5])
            self.assertEqual([i["num"] for i in bundle2["invalid_nums"]], [3])

            # Third run: collection done in journal -> zero network.
            class Exploding:
                async def resale_page(self, *a, **kw):
                    raise AssertionError("network on done collection")

                async def gift_detail(self, slug):
                    raise AssertionError("network on done collection")

            bundle3 = await run_backfill.run_backfill(
                Exploding(), CATALOG, journal_dir=journal_dir)
            self.assertTrue(bundle3["complete"])
            self.assertEqual(sorted(g["num"] for g in bundle3["gifts"]), [1, 2, 4, 5])

    async def test_shard_selects_disjoint_catalog_positions(self):
        other_id = "5000000000000000002"

        def fact(num, gift_id):
            fact = gift_fact(num)
            fact["gift_id"] = gift_id
            listing = listing_fact(num)
            listing["gift_id"] = gift_id
            return fact, listing

        gift2, listing2 = fact(1, other_id)
        source = FakeBackfillSource(
            pages=[{"listings": [listing2], "gifts": [gift2],
                    "next_offset": "", "has_more": False}],
            details={("TestBloom-%d" % n): {"gift": fact(n, other_id)[0], "listing": None}
                     for n in (2, 3, 4, 5)},
        )
        catalog = CATALOG + [{"gift_id": other_id, "title": "Other",
                              "issued": None, "total": 10}]
        bundle = await run_backfill.run_backfill(
            source, catalog, shard_index=1, shard_count=2)
        self.assertEqual([c["gift_id"] for c in bundle["collections"]], [other_id])
        self.assertTrue(all(g["gift_id"] == other_id for g in bundle["gifts"]))

    async def test_poison_first_collection_is_isolated(self):
        coll_ids = ["5000000000000000001", "5000000000000000002",
                    "5000000000000000003"]
        catalog = [{"gift_id": cid, "title": "Coll %s" % cid[-1],
                    "issued": None, "total": None} for cid in coll_ids]
        with tempfile.TemporaryDirectory() as tmp:
            journal_dir = Path(tmp)
            source = PerCollectionSource(pages_by_gift_id={
                coll_ids[0]: ResaleSanitizationError("POISON_UPSTREAM_SECRET"),
                coll_ids[1]: _single_page(coll_ids[1]),
                coll_ids[2]: _single_page(coll_ids[2]),
            })
            bundle = await run_backfill.run_backfill(
                source, catalog, journal_dir=journal_dir)
            self.assertFalse(bundle["complete"])
            self.assertEqual([c["gift_id"] for c in bundle["collections"]], coll_ids)
            self.assertEqual(bundle["collections"][0], {
                "gift_id": coll_ids[0], "title": "Coll 1",
                "issued": None, "total": None, "slug_prefix": None,
                "sweep_complete": False, "floor_pass": False, "floor_order_ok": True})
            self.assertEqual([g["gift_id"] for g in bundle["gifts"]], coll_ids[1:])
            self.assertEqual([l["gift_id"] for l in bundle["listings"]], coll_ids[1:])
            self.assertEqual([c[0] for c in source.page_calls], coll_ids)
            self.assertEqual(source.detail_calls, [])
            records1 = _journal_records(journal_dir, coll_ids[0])
            self.assertEqual(records1, [{"type": "error", "kind": "sanitization"}])
            raw1 = (journal_dir / ("%s.jsonl" % coll_ids[0])).read_text(encoding="utf-8")
            self.assertNotIn("POISON_UPSTREAM_SECRET", raw1)
            self.assertNotIn("POISON_UPSTREAM_SECRET", json.dumps(bundle))
            for cid in coll_ids[1:]:
                types = [r["type"] for r in _journal_records(journal_dir, cid)]
                self.assertIn("done", types)
                self.assertNotIn("error", types)

    async def test_error_journal_replay_retries_collection(self):
        coll_ids = ["5000000000000000001", "5000000000000000002"]
        catalog = [{"gift_id": cid, "title": "Coll %s" % cid[-1],
                    "issued": None, "total": None} for cid in coll_ids]
        with tempfile.TemporaryDirectory() as tmp:
            journal_dir = Path(tmp)
            first = PerCollectionSource(pages_by_gift_id={
                coll_ids[0]: ResaleSanitizationError("POISON_UPSTREAM_SECRET"),
                coll_ids[1]: _single_page(coll_ids[1]),
            })
            bundle1 = await run_backfill.run_backfill(
                first, catalog, journal_dir=journal_dir)
            self.assertFalse(bundle1["complete"])

            # The error record replays without marking the collection
            # done: coll 1 is retried, journal-done coll 2 needs no network.
            second = PerCollectionSource(pages_by_gift_id={
                coll_ids[0]: _single_page(coll_ids[0]),
                coll_ids[1]: _single_page(coll_ids[1]),
            })
            bundle2 = await run_backfill.run_backfill(
                second, catalog, journal_dir=journal_dir)
            self.assertTrue(bundle2["complete"])
            self.assertEqual([c[0] for c in second.page_calls], [coll_ids[0]])
            types1 = [r["type"] for r in _journal_records(journal_dir, coll_ids[0])]
            self.assertEqual(types1, ["error", "page", "done"])
            types2 = [r["type"] for r in _journal_records(journal_dir, coll_ids[1])]
            self.assertEqual(types2, ["page", "done"])

    async def test_three_consecutive_poison_collections_abort_run(self):
        coll_ids = ["500000000000000000%d" % n for n in (1, 2, 3, 4)]
        catalog = [{"gift_id": cid, "title": "Coll %s" % cid[-1],
                    "issued": None, "total": None} for cid in coll_ids]
        with tempfile.TemporaryDirectory() as tmp:
            journal_dir = Path(tmp)
            source = PerCollectionSource(pages_by_gift_id={
                cid: ResaleSanitizationError("POISON_UPSTREAM_SECRET")
                for cid in coll_ids})
            bundle = await run_backfill.run_backfill(
                source, catalog, journal_dir=journal_dir)
            self.assertFalse(bundle["complete"])
            self.assertEqual([c[0] for c in source.page_calls], coll_ids[:3])
            self.assertEqual([c["gift_id"] for c in bundle["collections"]],
                             coll_ids[:3])
            for cid in coll_ids[:3]:
                self.assertEqual(_journal_records(journal_dir, cid),
                                 [{"type": "error", "kind": "sanitization"}])

    async def test_duplicate_gift_in_sweep_is_isolated_protocol_error(self):
        coll_ids = ["5000000000000000001", "5000000000000000002"]
        catalog = [{"gift_id": cid, "title": "Coll %s" % cid[-1],
                    "issued": None, "total": None} for cid in coll_ids]
        with tempfile.TemporaryDirectory() as tmp:
            journal_dir = Path(tmp)
            source = FakeBackfillSource(pages=[
                {"listings": [listing_fact(1, gift_id=coll_ids[0])],
                 "gifts": [gift_fact(1, issued=2, total=2, gift_id=coll_ids[0])],
                 "next_offset": "cursor-1", "has_more": True},
                {"listings": [],
                 "gifts": [gift_fact(1, issued=2, total=2, gift_id=coll_ids[0])],
                 "next_offset": "", "has_more": False},
                _single_page(coll_ids[1]),
            ])
            bundle = await run_backfill.run_backfill(
                source, catalog, journal_dir=journal_dir)
            self.assertFalse(bundle["complete"])
            self.assertEqual([c["gift_id"] for c in bundle["collections"]], coll_ids)
            self.assertEqual([g["gift_id"] for g in bundle["gifts"]], coll_ids)
            self.assertEqual([c[0] for c in source.page_calls],
                             [coll_ids[0], coll_ids[0], coll_ids[1]])
            records1 = _journal_records(journal_dir, coll_ids[0])
            self.assertEqual([r["type"] for r in records1], ["page", "error"])
            self.assertEqual(records1[1], {"type": "error", "kind": "protocol"})
            types2 = [r["type"] for r in _journal_records(journal_dir, coll_ids[1])]
            self.assertIn("done", types2)

    async def test_consecutive_error_counter_resets_on_success(self):
        coll_ids = ["500000000000000000%d" % n for n in (1, 2, 3, 4, 5, 6)]
        catalog = [{"gift_id": cid, "title": "Coll %s" % cid[-1],
                    "issued": None, "total": None} for cid in coll_ids]
        pages = {}
        for cid in coll_ids:
            n = int(cid[-1])
            pages[cid] = (ResaleSanitizationError("POISON_UPSTREAM_SECRET")
                          if n in (1, 2, 4, 5) else _single_page(cid))
        source = PerCollectionSource(pages_by_gift_id=pages)
        bundle = await run_backfill.run_backfill(source, catalog)
        self.assertFalse(bundle["complete"])
        self.assertEqual([c[0] for c in source.page_calls], coll_ids)
        self.assertEqual([c["gift_id"] for c in bundle["collections"]], coll_ids)
        self.assertEqual([g["gift_id"] for g in bundle["gifts"]],
                         [coll_ids[2], coll_ids[5]])

    async def test_sweep_collection_error_kinds(self):
        from falcn_tg_ingest.resale_adapter import (
            ResaleProtocolError,
            ResaleSourceError,
            ResaleTimeoutError,
        )

        cases = [
            (ResaleSanitizationError("secret"), "sanitization", None),
            (ResaleProtocolError("secret"), "protocol", None),
            (ResaleTimeoutError("secret"), "timeout", None),
            (ResaleSourceError("secret"), "source_error", None),
            (ResaleFloodWaitError(30), None, 30),
        ]
        for exc, expected_kind, expected_flood in cases:
            with self.subTest(kind=expected_kind):
                with tempfile.TemporaryDirectory() as tmp:
                    journal = run_backfill.CollectionJournal(
                        Path(tmp) / "journal.jsonl")
                    source = FakeBackfillSource(pages=[exc])
                    result = await run_backfill.sweep_collection(
                        source, GIFT_ID, page_size=100, max_pages=10,
                        max_items=1000, journal=journal)
                    gifts, listings, complete, pages, aborted, flood, kind, skipped, last_count, order_ok = result
                    self.assertEqual(skipped, 0)
                    self.assertIsNone(last_count)
                    self.assertTrue(order_ok)
                    self.assertEqual((gifts, listings, complete), ([], [], False))
                    self.assertTrue(aborted)
                    self.assertEqual(kind, expected_kind)
                    self.assertEqual(flood, expected_flood)
                    records = [json.loads(line) for line in
                               (Path(tmp) / "journal.jsonl").read_text(
                                   encoding="utf-8").splitlines() if line.strip()]
                    if expected_kind is None:
                        self.assertEqual(records, [])
                    else:
                        self.assertEqual(records,
                                         [{"type": "error", "kind": expected_kind}])
                        self.assertEqual(journal.last_error_kind, expected_kind)
                        self.assertEqual(journal.error_count, 1)
                        self.assertIsNone(journal.done)
                    journal.close()

    def test_gap_and_prefix_helpers(self):
        self.assertEqual(run_backfill.gap_numbers(5, {2, 4}), [1, 3, 5])
        self.assertEqual(run_backfill.gap_numbers(None, {1}), [])
        self.assertEqual(run_backfill.gap_numbers(0, set()), [])
        self.assertEqual(run_backfill.slug_prefix("ChillFlame-337"), "ChillFlame")


def _no_serialize(self):
    raise AssertionError("Whole TL serialization is forbidden")


def make_tl_gift(num=1, *, listed=True, gift_address="0:" + "A" * 64, host=True):
    document = types.Document(id=6000000000000000001, access_hash=777,
                              file_reference=b"PRIVATE_SECRET_REFERENCE",
                              date=dt.datetime(2026, 12, 1, tzinfo=dt.UTC),
                              mime_type="application/x-tgsticker", size=100, dc_id=1,
                              attributes=[])
    attributes = [
        types.StarGiftAttributeModel("Alpha", document, types.StarGiftAttributeRarity(15)),
        types.StarGiftAttributePattern("Orbit", document, types.StarGiftAttributeRarityRare()),
        types.StarGiftAttributeBackdrop("Charcoal", 77, 0x2c2c2c, 0xb0b0b, 0x4a4a4a,
                                        0xffffff, types.StarGiftAttributeRarityLegendary()),
    ]
    gift = types.StarGiftUnique(
        id=7000000000000000000 + num, gift_id=int(GIFT_ID),
        title="A display name", slug="TestBloom-%d" % num, num=num,
        attributes=attributes, availability_issued=5, availability_total=10,
        owner_id=types.PeerUser(8800003), owner_name="PRIVATE_SECRET_OWNER",
        owner_address="PRIVATE_SECRET_WALLET",
        host_id=types.PeerUser(8800005) if host else None,
        gift_address=gift_address)
    if listed:
        gift.resell_amount = [types.StarsAmount(amount=140000, nanos=0)]
    gift.to_dict = _no_serialize
    for attribute in attributes:
        attribute.to_dict = _no_serialize
    return gift


class FakeDetailClient:
    def __init__(self, outcomes):
        self.outcomes = list(outcomes)
        self.calls = []

    async def fetch_gift_detail(self, slug):
        self.calls.append(slug)
        outcome = self.outcomes.pop(0)
        if isinstance(outcome, Exception):
            raise outcome
        return outcome


class DetailProbeTests(unittest.IsolatedAsyncioTestCase):
    def make_source(self, client):
        return ResalePageSource(client=client)

    async def test_detail_returns_gift_and_listing_with_custody(self):
        client = FakeDetailClient([make_tl_gift(1)])
        source = self.make_source(client)
        result = await source.gift_detail("TestBloom-1")
        self.assertEqual(result["gift"]["custody"], "hosted")
        self.assertEqual(result["gift"]["issued"], 5)
        self.assertEqual(result["listing"]["price_native"], "140000")
        self.assertEqual(client.calls, ["TestBloom-1"])

    async def test_detail_unlisted_and_in_telegram(self):
        client = FakeDetailClient([make_tl_gift(2, listed=False, gift_address=None, host=False)])
        source = self.make_source(client)
        result = await source.gift_detail("TestBloom-2")
        self.assertEqual(result["gift"]["custody"], "in_telegram")
        self.assertIsNone(result["listing"])

    async def test_slug_invalid_is_typed_outcome_not_failure(self):
        client = FakeDetailClient([StargiftSlugInvalidError()])
        source = self.make_source(client)
        with self.assertRaises(ResaleSlugInvalidError):
            await source.gift_detail("TestBloom-9")
        self.assertEqual(source.bucket.failures, 0)

    async def test_detail_flood_parks_bucket(self):
        client = FakeDetailClient([FloodWaitError(45)])
        source = self.make_source(client)
        with self.assertRaises(ResaleFloodWaitError):
            await source.gift_detail("TestBloom-1")
        self.assertGreaterEqual(source.bucket.failures, 1)

    async def test_detail_slug_mismatch_fails_closed(self):
        client = FakeDetailClient([make_tl_gift(7)])
        source = self.make_source(client)
        with self.assertRaises(Exception):
            await source.gift_detail("TestBloom-1")

    async def test_new_only_skips_replaying_done_collections(self):
        id_a, id_b = "5000000000000000001", "5000000000000000002"
        catalog = [
            {"gift_id": id_a, "title": "First", "issued": None, "total": 5},
            {"gift_id": id_b, "title": "Second", "issued": None, "total": 5},
        ]
        g1 = {**gift_fact(1), "gift_id": id_a, "slug": "First-1", "issued": 1, "total": 5}
        g2 = {**gift_fact(1), "gift_id": id_b, "slug": "Second-1", "issued": 1, "total": 5}
        l1 = {**listing_fact(1), "gift_id": id_a, "slug": "First-1"}
        l2 = {**listing_fact(1), "gift_id": id_b, "slug": "Second-1"}

        class TwoCollSource:
            def __init__(self):
                self.calls = []
            async def resale_page(self, gift_id, offset="", limit=100, sort_by_price=False):
                self.calls.append(gift_id)
                if gift_id == id_a:
                    return {"gifts": [g1], "listings": [l1], "next_offset": "", "has_more": False, "count": 1}
                return {"gifts": [g2], "listings": [l2], "next_offset": "", "has_more": False, "count": 1}
            async def gift_detail(self, slug):
                raise AssertionError("no gaps expected")

        with tempfile.TemporaryDirectory() as tmp:
            jdir = Path(tmp)
            src1 = TwoCollSource()
            b1 = await run_backfill.run_backfill(
                src1, catalog, max_collections=1, journal_dir=jdir, replay_done=False)
            self.assertEqual([c["gift_id"] for c in b1["collections"]], [id_a])
            self.assertEqual([g["slug"] for g in b1["gifts"]], ["First-1"])

            src2 = TwoCollSource()
            b2 = await run_backfill.run_backfill(
                src2, catalog, max_collections=1, journal_dir=jdir, replay_done=False)
            # Collection A is done in journal and omitted (not replayed); only B is emitted.
            self.assertEqual(src2.calls, [id_b])
            self.assertEqual([c["gift_id"] for c in b2["collections"]], [id_b])
            self.assertEqual([g["slug"] for g in b2["gifts"]], ["Second-1"])
            self.assertFalse(b2["complete"])

    async def test_priority_collections_processed_first(self):
        id_a, id_b, id_c = "5000000000000000001", "5000000000000000002", "5000000000000000003"
        catalog = [
            {"gift_id": id_a, "title": "Alpha", "issued": None, "total": 5},
            {"gift_id": id_b, "title": "Plush Pepe", "issued": None, "total": 5},
            {"gift_id": id_c, "title": "Durov Cap", "issued": None, "total": 5},
        ]
        order = []

        class OrderSource:
            async def resale_page(self, gift_id, offset="", limit=100, sort_by_price=False):
                order.append(gift_id)
                slug = {"1": "Alpha-1", "2": "PlushPepe-1", "3": "DurovCap-1"}[gift_id[-1]]
                g = {**gift_fact(1), "gift_id": gift_id, "slug": slug, "issued": 1, "total": 5}
                return {"gifts": [g], "listings": [], "next_offset": "", "has_more": False, "count": 1}
            async def gift_detail(self, slug):
                raise AssertionError("no gaps")

        bundle = await run_backfill.run_backfill(
            OrderSource(), catalog, max_collections=2,
            priority_collections=["plush pepe", id_c])
        self.assertEqual(order, [id_b, id_c])
        self.assertEqual([c["gift_id"] for c in bundle["collections"]], [id_b, id_c])


if __name__ == "__main__":
    unittest.main()
