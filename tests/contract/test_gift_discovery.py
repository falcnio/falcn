"""Closed public asset bindings; Go additionally verifies identities and digests."""

import copy
import json
from pathlib import Path
import sys
import unittest

from jsonschema import Draft202012Validator, FormatChecker, ValidationError

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "ops"))
from export_gift_reference import export_reference
MAX_UINT256 = (1 << 256) - 1
MAX_UINT64 = (1 << 64) - 1


def sample():
    item_address, collection_address = "0:" + "a" * 64, "0:" + "b" * 64
    reference = {
        "schema_version": 1, "dataset": "synthetic-telegram-gift-reference-v1",
        "source_bundle_sha256": "1" * 64, "source_records_sha256": "2" * 64,
        "schema_selection_sha256": "3" * 64, "client_layer": 233,
        "observed_at": "2026-12-03T14:00:00Z", "gift_id": "5000000000000000001",
        "title": "Fixture Bloom", "slug": "FixtureBloom-1", "num": 1,
        "nft_address": item_address,
    }
    return {
        "schema_version": 1, "dataset": "synthetic-toncenter-gift-discovery-v1",
        "privacy": "asset-binding-facts-only-v1",
        "calls": [
            {"endpoint": "/api/v3/nft/items", "observed_at": "2026-12-03T14:00:01Z", "elapsed_ms": 0},
            {"endpoint": "/api/v3/nft/collections", "observed_at": "2026-12-03T14:00:02Z", "elapsed_ms": 0},
        ],
        "snapshot": {
            "reference": reference,
            "item": {
                "address": item_address, "initialized": True, "index": "0",
                "collection_address": collection_address, "code_hash": None,
                "data_hash": None, "last_transaction_lt": "0", "name_matches": None,
            },
            "collection": {
                "address": collection_address, "code_hash": None, "data_hash": None,
                "next_item_index": "1", "last_transaction_lt": "0",
            },
        },
        # Structural example only: real fixture digests and facts are checked by Go.
        "snapshot_sha256": "4" * 64,
        "facts": {
            "nft_binding": "provider_reported", "collection_binding": "provider_reported",
            "name_matches": None, "reason": "provider_item_and_collection_binding",
        },
    }


class GiftDiscoveryTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.schema = json.loads((ROOT / "api/schemas/toncenter-gift-discovery.schema.json").read_text())
        Draft202012Validator.check_schema(cls.schema)
        cls.validator = Draft202012Validator(cls.schema, format_checker=FormatChecker())
        cls.reference_validator = Draft202012Validator(
            {"$defs": cls.schema["$defs"], "$ref": "#/$defs/GiftReference"},
            format_checker=FormatChecker(),
        )

    def test_all_synthetic_and_recorded_samples_match_the_closed_contract(self):
        paths = sorted((ROOT / "tests/fixtures/gift-discovery").glob("*.json"))
        paths += sorted((ROOT / "tests/recorded/gift-discovery").glob("*.json"))
        self.assertGreaterEqual(len(paths), 1, "At least one synthetic asset-binding fixture is required")
        bundles = 0
        for path in paths:
            with self.subTest(path=path.name):
                value = json.loads(path.read_text())
                if value.get("dataset") in ("recorded-telegram-gift-reference-v1", "synthetic-telegram-gift-reference-v1"):
                    self.reference_validator.validate(value)
                else:
                    self.validator.validate(value)
                    bundles += 1
        self.assertGreaterEqual(bundles, 1)

    def test_recorded_gift_reference_discovery_and_transfer_bind_the_same_asset(self):
        directory = ROOT / "tests/recorded/gift-discovery"
        reference = json.loads((directory / "2026-12-03-telegram-reference.json").read_text())
        discovery = json.loads((directory / "2026-12-03-ChillFlame-337.json").read_text())
        transfer = json.loads((ROOT / "tests/recorded/toncenter/2026-12-03-ChillFlame-337-transfer.json").read_text())
        self.assertEqual(reference, export_reference(ROOT / "tests/recorded/telegram/2026-12-03-value-sample.json", reference["slug"]))
        self.assertEqual(discovery["snapshot"]["reference"], reference)
        self.assertEqual(transfer["snapshot"]["transfer"]["nft_address"], reference["nft_address"])
        self.assertEqual(transfer["snapshot"]["transaction"]["nft_address"], reference["nft_address"])
        self.assertEqual(transfer["snapshot"]["transfer"]["collection_address"], discovery["snapshot"]["collection"]["address"])
        self.assertTrue(all(value["dataset"].startswith("recorded-") for value in (reference, discovery, transfer)))

    def test_recorded_and_synthetic_bundle_labels_must_match_reference_provenance(self):
        for prefix, other in (("synthetic", "recorded"), ("recorded", "synthetic")):
            value = sample()
            value["dataset"] = prefix + "-toncenter-gift-discovery-v1"
            value["snapshot"]["reference"]["dataset"] = prefix + "-telegram-gift-reference-v1"
            with self.subTest(matching=prefix):
                self.validator.validate(value)
            value["dataset"] = other + "-toncenter-gift-discovery-v1"
            with self.subTest(root_label=other, reference_label=prefix), self.assertRaises(ValidationError):
                self.validator.validate(value)

    def test_private_identity_metadata_and_payload_fields_are_rejected_at_each_boundary(self):
        for location, forbidden in [
            ((), "address_book"), ((), "metadata"), (("calls", 0), "request"),
            (("snapshot",), "owner_address"), (("snapshot", "reference"), "owner_id"),
            (("snapshot", "reference"), "original_details"),
            (("snapshot", "item"), "owner_address"), (("snapshot", "item"), "real_owner"),
            (("snapshot", "item"), "content"), (("snapshot", "item"), "name"),
            (("snapshot", "item"), "uri"), (("snapshot", "item"), "sale_contract_address"),
            (("snapshot", "collection"), "owner_address"),
            (("snapshot", "collection"), "collection_content"),
            (("facts",), "bidder_address"), (("facts",), "message"),
        ]:
            value = sample()
            target = value
            for key in location:
                target = target[key]
            target[forbidden] = "PRIVATE_SECRET_SENTINEL"
            with self.subTest(location=location, field=forbidden), self.assertRaises(ValidationError):
                self.validator.validate(value)

    def test_uint256_indices_and_uint64_logical_times_are_exact_decimal_strings(self):
        for location, field, maximum in [
            ("item", "index", MAX_UINT256), ("collection", "next_item_index", MAX_UINT256),
            ("item", "last_transaction_lt", MAX_UINT64),
            ("collection", "last_transaction_lt", MAX_UINT64),
        ]:
            value = sample()
            for exact in ("0", "9007199254740993", str(maximum), None):
                value["snapshot"][location][field] = exact
                with self.subTest(location=location, field=field, exact=exact):
                    self.validator.validate(value)
            invalid_values = [maximum, True, 0.0, "00", "01", "-2", "+1", "1e3", "0x10", " 1", "1\n", str(maximum + 1)]
            if (location, field) != ("collection", "next_item_index"):
                invalid_values.append("-1")
            for invalid in invalid_values:
                value["snapshot"][location][field] = invalid
                with self.subTest(location=location, field=field, invalid=invalid), self.assertRaises(ValidationError):
                    self.validator.validate(value)

    def test_nonsequential_collection_sentinel_is_exact_and_not_an_item_index(self):
        value = sample()
        value["snapshot"]["collection"]["next_item_index"] = "-1"
        self.validator.validate(value)
        self.assertEqual(json.loads(json.dumps(value))["snapshot"]["collection"]["next_item_index"], "-1")
        for invalid in (-1, -1.0, "-01", "-0", "-2", " -1", "-1\n"):
            changed = copy.deepcopy(value)
            changed["snapshot"]["collection"]["next_item_index"] = invalid
            with self.subTest(invalid=invalid), self.assertRaises(ValidationError):
                self.validator.validate(changed)
        value["snapshot"]["item"]["index"] = "-1"
        with self.assertRaises(ValidationError):
            self.validator.validate(value)

    def test_required_nullable_evidence_distinguishes_unknown_false_and_zero(self):
        nullable = {
            "item": ("initialized", "index", "collection_address", "code_hash", "data_hash", "last_transaction_lt", "name_matches"),
            "collection": ("code_hash", "data_hash", "next_item_index", "last_transaction_lt"),
        }
        for location, fields in nullable.items():
            for field in fields:
                value = sample()
                value["snapshot"][location][field] = None
                self.validator.validate(value)
                del value["snapshot"][location][field]
                with self.subTest(location=location, field=field), self.assertRaises(ValidationError):
                    self.validator.validate(value)
        value = sample()
        value["snapshot"]["item"].update(initialized=False, index="0", name_matches=False)
        value["facts"]["name_matches"] = False
        self.validator.validate(value)
        self.assertIs(value["snapshot"]["item"]["initialized"], False)
        self.assertEqual(value["snapshot"]["item"]["index"], "0")
        for location in ("item", "collection"):
            value = sample()
            value["snapshot"][location] = None
            self.validator.validate(value)
            del value["snapshot"][location]
            with self.assertRaises(ValidationError):
                self.validator.validate(value)
        value = sample()
        value["snapshot"]["reference"]["nft_address"] = None
        self.validator.validate(value)
        del value["snapshot"]["reference"]["nft_address"]
        with self.assertRaises(ValidationError):
            self.validator.validate(value)

    def test_reference_keeps_case_sensitive_observed_slug_and_bounded_source_identity(self):
        reference = copy.deepcopy(sample()["snapshot"]["reference"])
        for slug in ("FixtureBloom-1", "fixtureBloom-1", "ABC1-2147483647"):
            reference["slug"] = slug
            self.reference_validator.validate(reference)
            self.assertEqual(json.loads(json.dumps(reference))["slug"], slug)
        for field, invalid in [
            ("slug", "Fixture Bloom-1"), ("slug", "FixtureBloom-0"), ("slug", "Fixture_Bloom-1"),
            ("gift_id", "0"), ("gift_id", "01"), ("gift_id", str(1 << 63)),
            ("gift_id", 5000000000000000001), ("num", 0), ("num", 1 << 31),
            ("title", ""), ("title", "  "), ("title", "Private\nControl"), ("title", "Control\n"), ("title", "Control\u0085"),
            ("title", "x" * 257), ("client_layer", 0),
            ("nft_address", "0:" + "A" * 64), ("nft_address", "128:" + "a" * 64),
            ("source_bundle_sha256", "invalid"), ("source_bundle_sha256", "a" * 64 + "\n"),
            ("slug", "FixtureBloom-1\n"), ("observed_at", "2026-12-03T14:00:00+05:00"),
        ]:
            changed = copy.deepcopy(reference)
            changed[field] = invalid
            with self.subTest(field=field, invalid=invalid), self.assertRaises(ValidationError):
                self.reference_validator.validate(changed)

    def test_call_contract_is_bounded_and_ordered_without_claiming_membership_proof(self):
        value = sample()
        self.validator.validate(value)
        value["calls"] = []
        self.validator.validate(value)
        for calls in (list(reversed(sample()["calls"])), sample()["calls"] + [sample()["calls"][0]]):
            value["calls"] = calls
            with self.assertRaises(ValidationError):
                self.validator.validate(value)
        for field, invalid in [("nft_binding", "verified"), ("collection_binding", "cryptographically_verified"),
                               ("name_matches", "true"), ("reason", "guessed_slug")]:
            value = sample()
            value["facts"][field] = invalid
            with self.subTest(field=field), self.assertRaises(ValidationError):
                self.validator.validate(value)


if __name__ == "__main__":
    unittest.main()
