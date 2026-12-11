"""Spike D synthetic dataset generator contracts (offline, small counts)."""

import importlib.util
import json
from pathlib import Path
import unittest

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("bench_generate", ROOT / "ops/benchdata/generate.py")
gen = importlib.util.module_from_spec(spec)
spec.loader.exec_module(gen)


class BenchDataContracts(unittest.TestCase):
    def test_generated_dataset_is_deterministic_and_shaped(self):
        first = gen.generate(2000, seed=42)
        second = gen.generate(2000, seed=42)
        self.assertEqual(first, second)
        self.assertEqual(len(first), 2000)
        for item in first[:50]:
            self.assertEqual(set(item), {"id", "slug", "collection", "num", "model", "pattern", "backdrop", "price_usd_micro", "listed", "market", "owner"})
            prefix, _, num = item["slug"].rpartition("-")
            self.assertEqual(int(num), item["num"])
            self.assertTrue(prefix.startswith("Bench"))
            if item["listed"]:
                self.assertGreater(item["price_usd_micro"], 0)
                self.assertIn(item["market"], gen.MARKETS)
            else:
                self.assertEqual(item["price_usd_micro"], 0)
                self.assertEqual(item["market"], "none")

    def test_collections_cover_the_catalog_shape(self):
        items = gen.generate(5000, seed=7)
        self.assertEqual(len({item["collection"] for item in items}), 125)
        slugs = [item["slug"] for item in items]
        self.assertEqual(len(set(slugs)), len(slugs))


if __name__ == "__main__":
    unittest.main()
