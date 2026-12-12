"""Offline contracts for ops/dump_resale_pages.py collect logic."""
import asyncio
import importlib.util
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
_spec = importlib.util.spec_from_file_location(
    "dump_resale_pages", ROOT / "ops" / "dump_resale_pages.py")
dump = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(dump)


def listing(slug, price="100"):
    return {
        "schema_version": 1, "source": "telegram", "provider": "telegram",
        "observed_at": "2026-12-12T00:00:00Z", "gift_id": "5999",
        "slug": slug, "num": int(slug.rsplit("-", 1)[1]),
        "market": "telegram", "currency": "STARS", "price_native": price,
        "listed_at": "2026-12-12T00:00:00Z",
        "price_changed_at": "2026-12-12T00:00:00Z",
    }


class FakeSource:
    def __init__(self, pages):
        self.pages = pages
        self.calls = []

    async def resale_page(self, gift_id, offset="", limit=100):
        self.calls.append((gift_id, offset, limit))
        return self.pages[len(self.calls) - 1]


class CollectPages(unittest.TestCase):
    def test_collects_until_exhausted(self):
        src = FakeSource([
            {"listings": [listing("ChillFlame-1"), listing("ChillFlame-2")],
             "next_offset": "2", "has_more": True},
            {"listings": [listing("ChillFlame-3")],
             "next_offset": "", "has_more": False},
        ])
        out, stats = asyncio.run(dump.collect_pages(src, "5999", 10, 100))
        self.assertEqual([x["slug"] for x in out],
                         ["ChillFlame-1", "ChillFlame-2", "ChillFlame-3"])
        self.assertEqual(stats, {"pages": 2, "duplicates_skipped": 0})
        self.assertEqual(src.calls[1][1], "2")

    def test_max_pages_bounds_and_duplicates_skipped(self):
        src = FakeSource([
            {"listings": [listing("ChillFlame-1"), listing("ChillFlame-1", "200")],
             "next_offset": "x", "has_more": True},
            {"listings": [listing("ChillFlame-9")],
             "next_offset": "", "has_more": False},
        ])
        out, stats = asyncio.run(dump.collect_pages(src, "5999", 1, 100))
        self.assertEqual(len(out), 1)
        self.assertEqual(out[0]["price_native"], "100")  # first-seen wins
        self.assertEqual(stats["duplicates_skipped"], 1)
        self.assertEqual(len(src.calls), 1)


if __name__ == "__main__":
    unittest.main()
