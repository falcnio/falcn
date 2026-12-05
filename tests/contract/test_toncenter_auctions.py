"""Provider auction flags and exact amounts do not identify bidders or sales."""

import copy
import json
from pathlib import Path
import unittest

from jsonschema import Draft202012Validator, FormatChecker, ValidationError

ROOT = Path(__file__).resolve().parents[2]


class ToncenterAuctionContracts(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        schema = json.loads((ROOT / "api/schemas/toncenter-auction.schema.json").read_text())
        Draft202012Validator.check_schema(schema)
        cls.validator = Draft202012Validator(schema, format_checker=FormatChecker())
        cls.example = cls.fixture("not_ended")

    @staticmethod
    def fixture(name):
        return json.loads((ROOT / f"tests/fixtures/toncenter-auctions/{name}.json").read_text())

    def test_all_six_variants_are_explicitly_synthetic_and_closed(self):
        paths = sorted((ROOT / "tests/fixtures/toncenter-auctions").glob("*.json"))
        self.assertEqual(len(paths), 6)
        for path in paths:
            value = json.loads(path.read_text())
            self.validator.validate(value)
            self.assertEqual(value["dataset"], "synthetic-toncenter-auction-v1")
            self.assertEqual(value["privacy"], "auction-asset-facts-only-v1")

    def test_bidder_owner_fee_and_metadata_fields_are_excluded(self):
        for location, keys in [
            ("root", ["raw_response", "address_book", "metadata", "last_member"]),
            ("auction", ["last_member", "bidder_address", "nft_owner_address", "nft_item", "mp_fee_address", "royalty_fee_address"]),
            ("facts", ["winner", "bid_count", "event_id", "finality", "freshness", "next_bid"]),
        ]:
            for key in keys:
                value = copy.deepcopy(self.example)
                target = value if location == "root" else value["snapshot"]["auction"] if location == "auction" else value["facts"]
                target[key] = "PRIVATE_SECRET"
                with self.subTest(location=location, key=key), self.assertRaises(ValidationError):
                    self.validator.validate(value)

    def test_source_amounts_keep_precision_without_currency_or_scale_claims(self):
        auction = self.example["snapshot"]["auction"]
        self.assertEqual(auction["last_bid"], "9007199254740993")
        self.assertEqual(auction["max_bid"], "9" * 38)
        for key in ["last_bid", "min_bid", "max_bid"]:
            for invalid in [9007199254740993, "-1", "01", "1.0", "9" * 39, "1\n"]:
                value = copy.deepcopy(self.example)
                value["snapshot"]["auction"][key] = invalid
                with self.subTest(key=key, invalid=invalid), self.assertRaises(ValidationError):
                    self.validator.validate(value)
        for key in ["currency", "scale", "decimals", "price_usd", "fee_amount"]:
            value = copy.deepcopy(self.example)
            value["snapshot"]["auction"][key] = "unverified"
            with self.subTest(key=key), self.assertRaises(ValidationError):
                self.validator.validate(value)

    def test_nullable_fields_cannot_disappear_or_change_case(self):
        for key in ["code_hash", "data_hash", "created_at_unix", "last_transaction_lt", "end_flag", "end_time_unix", "last_bid", "min_bid", "max_bid", "last_bid_at_unix", "is_canceled"]:
            for alias in [False, True]:
                value = copy.deepcopy(self.example)
                auction = value["snapshot"]["auction"]
                prior = auction.pop(key)
                if alias:
                    auction[key.upper()] = prior
                with self.subTest(key=key, alias=alias), self.assertRaises(ValidationError):
                    self.validator.validate(value)

    def test_zero_false_null_empty_and_cancel_flags_do_not_become_outcomes(self):
        zero = self.fixture("zero_bid")
        unknown = self.fixture("unknown")
        empty = self.fixture("empty")
        canceled = self.fixture("canceled")
        for value in [zero, unknown, empty, canceled]:
            self.validator.validate(value)
        self.assertEqual(zero["snapshot"]["auction"]["last_bid"], "0")
        self.assertIs(zero["snapshot"]["auction"]["end_flag"], False)
        self.assertIsNone(unknown["snapshot"]["auction"]["last_bid"])
        self.assertEqual(unknown["facts"]["end_state"], "unavailable")
        self.assertIsNone(empty["snapshot"]["auction"])
        self.assertIs(empty["facts"]["indexed_record"], False)
        self.assertIs(canceled["snapshot"]["auction"]["is_canceled"], True)
        self.assertEqual(canceled["facts"]["end_state"], "ended_outcome_unavailable")
        for state in ["sold", "cancelled", "active", "pending", "final", "ended_outcome_unavailable"]:
            value = copy.deepcopy(self.example)
            value["facts"]["end_state"] = state
            with self.subTest(state=state), self.assertRaises(ValidationError):
                self.validator.validate(value)

    def test_deadlines_and_flags_remain_independent_provider_facts(self):
        value = copy.deepcopy(self.example)
        # The existing fixture already has a past deadline. A future deadline
        # or raw cancel flag does not override the reported end flag either.
        value["snapshot"]["auction"]["end_time_unix"] = 4294967295
        value["snapshot"]["auction"]["is_canceled"] = True
        self.validator.validate(value)
        self.assertEqual(value["facts"]["end_state"], "not_ended")
        for key, invalid in [("end_time_unix", -1), ("end_time_unix", 4294967296),
                             ("last_bid_at_unix", "0"), ("end_flag", 0), ("is_canceled", "false"),
                             ("provider_kind", "telemint"), ("last_transaction_lt", 18446744073709551615)]:
            value = copy.deepcopy(self.example)
            value["snapshot"]["auction"][key] = invalid
            with self.subTest(key=key, invalid=invalid), self.assertRaises(ValidationError):
                self.validator.validate(value)


if __name__ == "__main__":
    unittest.main()
