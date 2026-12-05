"""Indexed fixed-price source facts never become private or finalized sales."""

import copy
import json
from pathlib import Path
import unittest

from jsonschema import Draft202012Validator, FormatChecker, ValidationError

ROOT = Path(__file__).resolve().parents[2]


class ToncenterSaleContracts(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        schema = json.loads((ROOT / "api/schemas/toncenter-sale.schema.json").read_text())
        Draft202012Validator.check_schema(schema)
        cls.validator = Draft202012Validator(schema, format_checker=FormatChecker())
        cls.example = json.loads((ROOT / "tests/fixtures/toncenter-sales/not_complete.json").read_text())

    def test_all_four_explicitly_synthetic_variants_match_the_contract(self):
        paths = sorted((ROOT / "tests/fixtures/toncenter-sales").glob("*.json"))
        self.assertEqual(len(paths), 4)
        for path in paths:
            value = json.loads(path.read_text())
            self.validator.validate(value)
            self.assertEqual(value["dataset"], "synthetic-toncenter-sale-v1")

    def test_owners_bidders_raw_metadata_and_publication_fields_are_excluded(self):
        for location, key in [("root", "raw_response"), ("root", "address_book"), ("root", "metadata"),
                              ("sale", "nft_owner_address"), ("sale", "bidder_address"), ("sale", "nft_item"),
                              ("sale", "marketplace_fee_address"), ("facts", "finality"), ("facts", "event_id"),
                              ("facts", "freshness"), ("sale", "currency"), ("sale", "decimal")]:
            value = copy.deepcopy(self.example)
            target = value if location == "root" else value["snapshot"]["sale"] if location == "sale" else value["facts"]
            target[key] = "PRIVATE_SECRET"
            with self.subTest(location=location, key=key), self.assertRaises(ValidationError):
                self.validator.validate(value)

    def test_prices_logical_times_and_nullable_facts_keep_their_source_types(self):
        for key, invalid in [("full_price", 9007199254740993), ("full_price", "1.0"), ("full_price", "-1"),
                             ("full_price", "01"), ("full_price", "9" * 39), ("full_price", "123\n"),
                             ("last_transaction_lt", 18446744073709551615), ("is_complete", 0)]:
            value = copy.deepcopy(self.example)
            value["snapshot"]["sale"][key] = invalid
            with self.subTest(key=key, invalid=invalid), self.assertRaises(ValidationError):
                self.validator.validate(value)
        value = copy.deepcopy(self.example)
        value["snapshot"]["sale"]["full_price"] = "0"
        value["snapshot"]["sale"]["last_transaction_lt"] = "0"
        self.validator.validate(value)
        self.assertEqual(value["snapshot"]["sale"]["is_complete"], False)

    def test_nullable_fields_are_required_and_cannot_be_renamed(self):
        for key in ["code_hash", "data_hash", "created_at_unix", "last_transaction_lt", "is_complete", "full_price"]:
            for alias in [False, True]:
                value = copy.deepcopy(self.example)
                item = value["snapshot"]["sale"]
                prior = item.pop(key)
                if alias:
                    item[key.upper()] = prior
                with self.subTest(key=key, alias=alias), self.assertRaises(ValidationError):
                    self.validator.validate(value)

    def test_complete_and_empty_do_not_claim_a_sold_or_removed_listing(self):
        for name, completion in [("complete", "complete_outcome_unavailable"), ("empty", "unavailable"), ("unknown", "unavailable")]:
            value = json.loads((ROOT / f"tests/fixtures/toncenter-sales/{name}.json").read_text())
            self.validator.validate(value)
            self.assertEqual(value["facts"]["completion"], completion)
            for false_claim in ["sold", "cancelled", "active", "pending", "final"]:
                invalid = copy.deepcopy(value)
                invalid["facts"]["completion"] = false_claim
                with self.subTest(name=name, false_claim=false_claim), self.assertRaises(ValidationError):
                    self.validator.validate(invalid)
        invalid = copy.deepcopy(self.example)
        invalid["facts"]["completion"] = "complete_outcome_unavailable"
        with self.assertRaises(ValidationError):
            self.validator.validate(invalid)


if __name__ == "__main__":
    unittest.main()
