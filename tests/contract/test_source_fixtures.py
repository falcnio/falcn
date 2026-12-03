"""Structural source contracts; Go also checks ranges, time and entity relations."""

import copy
import json
from pathlib import Path
import unittest

from jsonschema import Draft202012Validator, FormatChecker, ValidationError

ROOT = Path(__file__).resolve().parents[2]
FIXTURES = ROOT / "tests/fakes/fixtures"


class SourceFixtureContract(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.schema = json.loads((ROOT / "api/schemas/source-observation.schema.json").read_text(encoding="utf-8"))
        Draft202012Validator.check_schema(cls.schema)
        cls.catalog = json.loads((FIXTURES / "catalog.json").read_text(encoding="utf-8"))
        cls.gifts = json.loads((FIXTURES / "gifts.json").read_text(encoding="utf-8"))
        cls.transfers = json.loads((FIXTURES / "transfers.json").read_text(encoding="utf-8"))

    def validator(self, name):
        return Draft202012Validator(
            {"$defs": self.schema["$defs"], "$ref": f"#/$defs/{name}"},
            format_checker=FormatChecker(),
        )

    def test_all_synthetic_observations_match_the_contract(self):
        self.validator("Catalog").validate(self.catalog)
        for gift in self.gifts:
            self.validator("Gift").validate(gift)
        for transfer in self.transfers:
            self.validator("Transfer").validate(transfer)
        self.validator("TransferPage").validate({"transfers": self.transfers, "next_cursor": None})

    def test_private_and_unknown_fields_are_not_in_the_contract(self):
        for field in ["owner_id", "owner_name", "host_id", "original_details", "bidder_id"]:
            with self.subTest(field=field):
                gift = copy.deepcopy(self.gifts[0])
                gift[field] = "synthetic-rejected-value"
                with self.assertRaises(ValidationError):
                    self.validator("Gift").validate(gift)
        gift = copy.deepcopy(self.gifts[0])
        gift["attributes"]["model"]["original_details"] = {}
        with self.assertRaises(ValidationError):
            self.validator("Gift").validate(gift)

    def test_missing_observations_cannot_default_to_zero_or_end_of_feed(self):
        catalog = copy.deepcopy(self.catalog)
        del catalog["collections"][0]["issued"]
        with self.assertRaises(ValidationError):
            self.validator("Catalog").validate(catalog)
        for invalid in [{"transfers": []}, {"transfers": [], "next_cursor": "unexpected-more"}]:
            with self.assertRaises(ValidationError):
                self.validator("TransferPage").validate(invalid)
        gift = copy.deepcopy(self.gifts[0])
        gift["crafted"] = None
        with self.assertRaises(ValidationError):
            self.validator("Gift").validate(gift)

    def test_money_style_integer_precision_and_rarity_shapes(self):
        transfer = copy.deepcopy(self.transfers[0])
        transfer["lt"] = 9007199254740993
        with self.assertRaises(ValidationError):
            self.validator("Transfer").validate(transfer)
        gift = copy.deepcopy(self.gifts[0])
        gift["attributes"]["model"]["rarity"]["tier"] = "rare"
        with self.assertRaises(ValidationError):
            self.validator("Gift").validate(gift)


if __name__ == "__main__":
    unittest.main()
