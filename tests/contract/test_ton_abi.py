"""Pinned catalog integrity and private-slot-free getter projection contracts."""

import copy
import hashlib
import importlib.util
import json
from pathlib import Path
import shutil
import tempfile
import unittest

from jsonschema import Draft202012Validator, ValidationError

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("verify_ton_abi", ROOT / "ops/verify_ton_abi.py")
abi = importlib.util.module_from_spec(spec)
spec.loader.exec_module(abi)


class TONReferenceContracts(unittest.TestCase):
    def test_pinned_files_metadata_and_selected_getter_layout_verify_offline(self):
        result = abi.verify()
        self.assertEqual((result["file_count"], result["contract_count"], result["code_hash_count"]), (4, 2, 3))
        self.assertIs(result["deployment_verified"], False)

    def test_tampered_or_missing_reference_files_are_rejected(self):
        for name in ["pin.json", *abi.FILES]:
            with tempfile.TemporaryDirectory() as folder:
                target = Path(folder)
                for source in ["pin.json", *abi.FILES]:
                    shutil.copyfile(abi.ROOT / source, target / source)
                (target / name).write_bytes((target / name).read_bytes() + b"\nPRIVATE_SECRET")
                with self.subTest(name=name), self.assertRaises((abi.ReferenceError, ValueError)):
                    abi.verify(target)
                (target / name).unlink()
                with self.assertRaises(OSError):
                    abi.verify(target)

    def test_rehashed_layout_changes_do_not_silently_accept_private_slot_drift(self):
        for before, after in [("bidderAddress: any_address", "bidderAddress: uint32"),
                              ("bidTs: uint32", "bidTs: uint64"), ("NoAuction = 219", "NoAuction = 220")]:
            with tempfile.TemporaryDirectory() as folder:
                target = Path(folder)
                for name in ["pin.json", *abi.FILES]:
                    shutil.copyfile(abi.ROOT / name, target / name)
                name = "telemint_nft_item.types.tolk"
                text = (target / name).read_text()
                self.assertIn(before, text)
                data = text.replace(before, after).encode()
                (target / name).write_bytes(data)
                pin = json.loads((target / "pin.json").read_text())
                next(entry for entry in pin["files"] if entry["path"] == name)["sha256"] = hashlib.sha256(data).hexdigest()
                (target / "pin.json").write_text(json.dumps(pin))
                with self.subTest(before=before), self.assertRaises(abi.ReferenceError):
                    abi.verify(target)

    def test_pin_rejects_private_extra_fields_and_duplicate_keys(self):
        with tempfile.TemporaryDirectory() as folder:
            target = Path(folder)
            for name in ["pin.json", *abi.FILES]:
                shutil.copyfile(abi.ROOT / name, target / name)
            original = (target / "pin.json").read_text()
            pin = json.loads(original)
            pin["deployment_verified"] = True
            (target / "pin.json").write_text(json.dumps(pin))
            with self.assertRaises(abi.ReferenceError): abi.verify(target)
            pin["deployment_verified"] = False
            pin["bidder"] = "PRIVATE_SECRET"
            (target / "pin.json").write_text(json.dumps(pin))
            with self.assertRaises(abi.ReferenceError): abi.verify(target)
            (target / "pin.json").write_text(original.replace('"schema_version": 1', '"schema_version": 1,"schema_version": 1'))
            with self.assertRaises(abi.ReferenceError): abi.verify(target)


class AuctionGetterContracts(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        schema = json.loads((ROOT / "api/schemas/ton-auction-getter.schema.json").read_text())
        Draft202012Validator.check_schema(schema)
        cls.validator = Draft202012Validator(schema)
        cls.example = json.loads((ROOT / "tests/fixtures/ton-auction-getters/telemint.json").read_text())

    def test_six_synthetic_variants_preserve_catalog_context_without_proof_claims(self):
        paths = list((ROOT / "tests/fixtures/ton-auction-getters").glob("*.json"))
        self.assertEqual(len(paths), 6)
        for path in paths:
            sample = json.loads(path.read_text())
            self.validator.validate(sample)
            self.assertEqual(sample["dataset"], "synthetic-ton-auction-getter-v1")
            self.assertIs(sample["deployment_verified"], False)
            self.assertEqual(sample["facts"]["outcome"], "unavailable")

    def test_private_fields_provenance_and_lifecycle_claims_are_rejected(self):
        for location, key, value in [("root", "stack", "PRIVATE_SECRET"), ("root", "deployment_verified", True),
                                     ("root", "account", "PRIVATE_SECRET"), ("root", "dataset", "recorded-ton-auction-getter-v1"),
                                     ("state", "bidder_address", "PRIVATE_SECRET"), ("facts", "outcome", "sold"),
                                     ("facts", "winner", "PRIVATE_SECRET"), ("facts", "finality", "final"),
                                     ("facts", "freshness", "fresh"), ("reference", "code_hash", "0" * 64),
                                     ("reference", "method", "get_nft_data")]:
            sample = copy.deepcopy(self.example)
            (sample if location == "root" else sample[location])[key] = value
            with self.subTest(location=location, key=key), self.assertRaises(ValidationError):
                self.validator.validate(sample)

    def test_numeric_precision_nullable_failures_and_raw_sentinels_are_preserved(self):
        self.assertEqual(self.example["state"]["bid"], "9007199254740993")
        for key in ["bid", "bid_ts", "min_bid", "end_time_unix"]:
            sample = copy.deepcopy(self.example)
            del sample["state"][key]
            with self.subTest(key=key), self.assertRaises(ValidationError): self.validator.validate(sample)
        for key, value in [("bid", 9007199254740993), ("bid", "-1"), ("bid", "01"),
                           ("bid_ts", "0"), ("end_time_unix", 4294967296)]:
            sample = copy.deepcopy(self.example); sample["state"][key] = value
            with self.subTest(key=key, value=value), self.assertRaises(ValidationError): self.validator.validate(sample)
        sentinel = json.loads((ROOT / "tests/fixtures/ton-auction-getters/gift_v2_pending.json").read_text())
        self.assertEqual(sentinel["state"]["end_time_unix"], 4294967295)
        failed = json.loads((ROOT / "tests/fixtures/ton-auction-getters/no_auction.json").read_text())
        self.assertIsNone(failed["state"]["bid"])
        failed["state"]["bid"] = "0"
        with self.assertRaises(ValidationError): self.validator.validate(failed)


if __name__ == "__main__":
    unittest.main()
