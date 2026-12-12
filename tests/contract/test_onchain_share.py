"""Recorded on-chain share bundle replay (offline, count-only)."""

import importlib.util
import json
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("measure_onchain_share", ROOT / "ops/measure_onchain_share.py")
share = importlib.util.module_from_spec(spec)
spec.loader.exec_module(share)


class OnchainShareTests(unittest.TestCase):
    def test_recorded_chillflame_enumeration_replays(self):
        bundle = json.loads(
            (ROOT / "tests/recorded/tonapi-onchain-share/2026-12-11-chillflame.json").read_text())
        validated = share.validate_bundle(bundle)
        self.assertEqual(validated["facts"]["items_counted"], 58188)
        self.assertIs(validated["facts"]["exhausted"], True)
        self.assertIsNone(validated["facts"]["first_error"])
        self.assertEqual(validated["facts"]["pages_attempted"], 59)
        # Count-only privacy: no item-level fields anywhere in the bundle.
        text = json.dumps(bundle)
        for forbidden in ("nft_items", "owner", "metadata", "address_book"):
            self.assertNotIn(f'"{forbidden}"', text)

    def test_tampered_count_is_rejected(self):
        bundle = json.loads(
            (ROOT / "tests/recorded/tonapi-onchain-share/2026-12-11-chillflame.json").read_text())
        bundle["facts"]["items_counted"] += 1
        with self.assertRaises(share.ShareError):
            share.validate_bundle(bundle)


if __name__ == "__main__":
    unittest.main()
