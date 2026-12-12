"""Pinned Getgems catalog integrity contracts (offline)."""

import importlib.util
import json
from pathlib import Path
import shutil
import tempfile
import unittest

from jsonschema import Draft202012Validator

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("verify_getgems_catalog", ROOT / "ops/verify_getgems_catalog.py")
catalog = importlib.util.module_from_spec(spec)
spec.loader.exec_module(catalog)


class GetgemsCatalogContracts(unittest.TestCase):
    def test_pinned_files_and_contract_hashes_verify_offline(self):
        result = catalog.verify()
        self.assertEqual((result["file_count"], result["contract_count"], result["code_hash_count"]), (5, 12, 12))
        self.assertIs(result["deployment_verified"], False)

    def test_tampered_or_missing_reference_files_are_rejected(self):
        for name in ["pin.json", *catalog.FILES]:
            with tempfile.TemporaryDirectory() as folder:
                target = Path(folder)
                for source in ["pin.json", *catalog.FILES]:
                    shutil.copyfile(catalog.ROOT / source, target / source)
                (target / name).write_bytes((target / name).read_bytes() + b"\nPRIVATE_SECRET")
                with self.subTest(name=name), self.assertRaises((catalog.ReferenceError, ValueError)):
                    catalog.verify(target)
                (target / name).unlink()
                with self.assertRaises(OSError):
                    catalog.verify(target)

    def test_pin_rejects_claims_extra_fields_and_duplicate_keys(self):
        with tempfile.TemporaryDirectory() as folder:
            target = Path(folder)
            for name in ["pin.json", *catalog.FILES]:
                shutil.copyfile(catalog.ROOT / name, target / name)
            original = (target / "pin.json").read_text()
            pin = json.loads(original)
            pin["deployment_verified"] = True
            (target / "pin.json").write_text(json.dumps(pin))
            with self.assertRaises(catalog.ReferenceError):
                catalog.verify(target)
            pin["deployment_verified"] = False
            pin["bidder"] = "PRIVATE_SECRET"
            (target / "pin.json").write_text(json.dumps(pin))
            with self.assertRaises(catalog.ReferenceError):
                catalog.verify(target)
            pin = json.loads(original)
            # A rehashed-but-wrong hash disagrees with info.toml.
            pin["contracts"][0]["code_hashes"] = ["0" * 64]
            (target / "pin.json").write_text(json.dumps(pin))
            with self.assertRaises(catalog.ReferenceError):
                catalog.verify(target)
            (target / "pin.json").write_text(original.replace('"schema_version": 1', '"schema_version": 1,"schema_version": 1'))
            with self.assertRaises(catalog.ReferenceError):
                catalog.verify(target)


    def test_recorded_fixprice_capture_validates_and_matches_pin(self):
        schema = json.loads((ROOT / "api/schemas/ton-fixprice-capture.schema.json").read_text())
        Draft202012Validator.check_schema(schema)
        bundle = json.loads((ROOT / "tests/recorded/ton-fixprice-capture/2026-12-11-fixprice-sale-v4r1.json").read_text())
        Draft202012Validator(schema).validate(bundle)
        pin = json.loads((ROOT / "api/upstream/ton-getgems/pin.json").read_text())
        wanted = next(e["code_hashes"][0] for e in pin["contracts"] if e["name"] == "GetgemsNftFixpriceSaleV4R1")
        code_hash = bundle["snapshot"]["code"]["snapshot"]["account_code"]["code"]["code_hash"]
        self.assertEqual(code_hash, wanted)
        self.assertEqual(bundle["facts"]["outcome"], bundle["snapshot"]["getter"]["state"]["sold_at"] and "sold" or "cancelled")
        self.assertIs(bundle["facts"]["deployment_verified"], False)

    def test_recorded_getgems_auction_capture_validates_and_matches_pin(self):
        schema = json.loads((ROOT / "api/schemas/ton-getgems-auction-capture.schema.json").read_text())
        Draft202012Validator.check_schema(schema)
        bundle = json.loads((ROOT / "tests/recorded/ton-getgems-auction/2026-12-11-auction-v3r3.json").read_text())
        Draft202012Validator(schema).validate(bundle)
        pin = json.loads((ROOT / "api/upstream/ton-getgems/pin.json").read_text())
        wanted = next(e["code_hashes"][0] for e in pin["contracts"] if e["name"] == "GetgemsNftAuctionV3R3")
        code_hash = bundle["snapshot"]["code"]["snapshot"]["account_code"]["code"]["code_hash"]
        self.assertEqual(code_hash, wanted)
        state = bundle["snapshot"]["getter"]["state"]
        self.assertIs(state["is_broken_state"], None)
        self.assertIs(state["public_key_native"], None)
        expected = ("cancelled" if state["end"] and state["is_canceled"]
                    else "ended_with_bid" if state["end"] and state["last_bid_native"] not in (None, "0")
                    else "active" if state["activated"] and not state["end"]
                    else "not_activated" if not state["activated"] else "ended_no_bid")
        self.assertEqual(bundle["facts"]["outcome"], expected)
        self.assertIs(bundle["facts"]["deployment_verified"], False)

    def test_recorded_live_code_bundles_validate_and_match_pinned_hashes(self):
        schema = json.loads((ROOT / "api/schemas/toncenter-code.schema.json").read_text())
        Draft202012Validator.check_schema(schema)
        validator = Draft202012Validator(schema)
        pin = json.loads((ROOT / "api/upstream/ton-getgems/pin.json").read_text())
        hashes = {name: entry["code_hashes"][0] for entry in pin["contracts"] for name in [entry["name"]]}
        for path, contract in [
            (ROOT / "tests/recorded/ton-getgems-code/2026-12-11-fixprice-sale-v3r3.json", "GetgemsNftFixpriceSaleV3R3"),
            (ROOT / "tests/recorded/ton-getgems-code/2026-12-11-auction-v3r3.json", "GetgemsNftAuctionV3R3"),
        ]:
            bundle = json.loads(path.read_text())
            validator.validate(bundle)
            code = bundle["snapshot"]["account_code"].get("code") or {}
            self.assertEqual(code.get("code_hash"), hashes[contract], path.name)
            self.assertEqual(bundle["snapshot"]["account_code"]["state"], "active")
            self.assertIs(bundle["facts"]["deployment_verified"], False)


if __name__ == "__main__":
    unittest.main()
