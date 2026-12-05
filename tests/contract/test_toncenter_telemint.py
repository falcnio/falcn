"""Telemint source facts preserve public asset identity without bidder linkage."""

import copy
import json
from pathlib import Path
import unittest

from jsonschema import Draft202012Validator, FormatChecker, ValidationError

ROOT = Path(__file__).resolve().parents[2]


class ToncenterTelemintContracts(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        schema = json.loads((ROOT / "api/schemas/toncenter-telemint.schema.json").read_text())
        Draft202012Validator.check_schema(schema)
        cls.validator = Draft202012Validator(schema, format_checker=FormatChecker())
        cls.example = cls.fixture("username")

    @staticmethod
    def fixture(name):
        return json.loads((ROOT / f"tests/fixtures/toncenter-telemint/{name}.json").read_text())

    def test_six_explicitly_synthetic_variants_match_the_closed_contract(self):
        paths = sorted((ROOT / "tests/fixtures/toncenter-telemint").glob("*.json"))
        self.assertEqual(len(paths), 6)
        for path in paths:
            value = json.loads(path.read_text())
            self.validator.validate(value)
            self.assertEqual(value["dataset"], "synthetic-toncenter-telemint-v1")
            self.assertEqual(value["privacy"], "telemint-asset-facts-only-v1")

    def test_bidder_beneficiary_owner_and_profile_fields_are_excluded(self):
        for location, keys in [
            ("root", ["raw_response", "address_book", "metadata", "bidder_address"]),
            ("telemint", ["bidder_address", "beneficiary_address", "royalty_destination", "owner_address", "nft_item", "profile_id"]),
            ("facts", ["winner", "assignment", "bid_count", "finality", "event_id", "freshness"]),
            ("binding", ["telegram_user_id", "owner_wallet"]),
        ]:
            for key in keys:
                value = copy.deepcopy(self.example)
                target = value if location == "root" else value["snapshot"]["telemint"] if location == "telemint" else value["facts"] if location == "facts" else value["snapshot"]["requested"]
                target[key] = "PRIVATE_SECRET"
                with self.subTest(location=location, key=key), self.assertRaises(ValidationError):
                    self.validator.validate(value)

    def test_request_names_are_canonical_and_type_is_explicit(self):
        self.validator.validate(self.fixture("number"))
        for kind, name in [("username", "@Fixture_User"), ("username", "Fixture_User"),
                           ("number", "+88812345678"), ("number", "12345678"),
                           ("number", "8881 234"), ("number", "888"), ("gift", "fixture_user")]:
            value = copy.deepcopy(self.example)
            value["snapshot"]["requested"].update(asset_type=kind, value=name)
            with self.subTest(kind=kind, name=name), self.assertRaises(ValidationError):
                self.validator.validate(value)
        # Numeric text may also have username shape: collection/type authority
        # is not inferred by this structural contract.
        value = self.fixture("number")
        value["snapshot"]["requested"]["asset_type"] = "username"
        value["snapshot"]["telemint"]["binding"]["asset_type"] = "username"
        self.validator.validate(value)

    def test_amounts_and_bid_timestamps_keep_exact_source_string_types(self):
        item = self.example["snapshot"]["telemint"]
        self.assertEqual(item["bid"], "9007199254740993")
        self.assertEqual(item["max_bid"], "9" * 38)
        for key in ["bid", "min_bid", "max_bid", "initial_min_bid"]:
            for invalid in [9007199254740993, "-1", "01", "1.1", "9" * 39, "1\n"]:
                value = copy.deepcopy(self.example)
                value["snapshot"]["telemint"][key] = invalid
                with self.subTest(key=key, invalid=invalid), self.assertRaises(ValidationError):
                    self.validator.validate(value)
        for key, invalid in [("bid_ts", 0), ("bid_ts", "00"), ("bid_ts", "-1"),
                             ("last_transaction_lt", 18446744073709551615),
                             ("end_time_unix", -1), ("end_time_unix", 2147483648),
                             ("currency", "GRAM"), ("scale", 9)]:
            value = copy.deepcopy(self.example)
            value["snapshot"]["telemint"][key] = invalid
            with self.subTest(key=key, invalid=invalid), self.assertRaises(ValidationError):
                self.validator.validate(value)

    def test_nullable_facts_must_be_present_and_cannot_change_case(self):
        for key in ["code_hash", "data_hash", "created_at_unix", "last_transaction_lt", "token_name", "bid", "min_bid", "max_bid", "initial_min_bid", "bid_ts", "end_time_unix"]:
            for alias in [False, True]:
                value = copy.deepcopy(self.example)
                item = value["snapshot"]["telemint"]
                prior = item.pop(key)
                if alias:
                    item[key.upper()] = prior
                with self.subTest(key=key, alias=alias), self.assertRaises(ValidationError):
                    self.validator.validate(value)

    def test_missing_zero_empty_and_past_deadline_never_prove_an_outcome(self):
        for name in ["username", "number", "missing_name", "zero_bid", "past_deadline", "empty"]:
            value = self.fixture(name)
            self.validator.validate(value)
            self.assertEqual(value["facts"]["outcome"], "unavailable")
            for state in ["active", "ended", "sold", "assigned", "cancelled", "pending", "final"]:
                invalid = copy.deepcopy(value)
                invalid["facts"]["outcome"] = state
                with self.subTest(name=name, state=state), self.assertRaises(ValidationError):
                    self.validator.validate(invalid)
        zero = self.fixture("zero_bid")["snapshot"]["telemint"]
        self.assertEqual(zero["bid"], "0")
        self.assertEqual(zero["bid_ts"], "0")
        missing = self.fixture("missing_name")
        self.assertIsNone(missing["snapshot"]["telemint"]["token_name"])
        self.assertEqual(missing["facts"]["name_binding"], "unavailable")
        missing["facts"]["name_binding"] = "matched"
        with self.assertRaises(ValidationError):
            self.validator.validate(missing)


if __name__ == "__main__":
    unittest.main()
