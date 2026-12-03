"""Closed asset-fact projections; Go additionally checks identities and evidence."""

import copy
import json
from pathlib import Path
import unittest

from jsonschema import Draft202012Validator, FormatChecker, ValidationError

ROOT = Path(__file__).resolve().parents[2]


class ToncenterSampleTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.schema = json.loads((ROOT / "api/schemas/toncenter-sample.schema.json").read_text())
        Draft202012Validator.check_schema(cls.schema)
        cls.validator = Draft202012Validator(cls.schema, format_checker=FormatChecker())
        cls.synthetic = json.loads((ROOT / "tests/fixtures/toncenter/synthetic.json").read_text())

    def test_all_synthetic_and_recorded_samples_match_the_closed_contract(self):
        paths = sorted((ROOT / "tests/fixtures/toncenter").glob("*.json"))
        paths += sorted((ROOT / "tests/recorded/toncenter").glob("*.json"))
        self.assertGreaterEqual(len(paths), 2)
        for path in paths:
            with self.subTest(path=path.name):
                self.validator.validate(json.loads(path.read_text()))

    def test_private_fields_and_payloads_cannot_enter_persisted_projection(self):
        for location, field in [("transfer", "old_owner"), ("transfer", "new_owner"),
                                 ("transaction", "message_content"), ("head", "created_by")]:
            value = copy.deepcopy(self.synthetic)
            value["snapshot"][location][field] = "PRIVATE_SECRET"
            with self.subTest(location=location, field=field), self.assertRaises(ValidationError):
                self.validator.validate(value)
        value = copy.deepcopy(self.synthetic)
        value["snapshot"]["transaction"]["incoming"]["source"] = "PRIVATE_SECRET"
        with self.assertRaises(ValidationError):
            self.validator.validate(value)

    def test_large_logical_time_requires_string_and_missing_finality_is_null(self):
        value = copy.deepcopy(self.synthetic)
        value["snapshot"]["transfer"]["lt"] = 18446744073709551615
        with self.assertRaises(ValidationError):
            self.validator.validate(value)
        value = copy.deepcopy(self.synthetic)
        value["facts"] = {"msg_index": None, "finality": None, "observation_id": None,
                          "reason": "transaction_unavailable"}
        value["snapshot"]["transaction"] = None
        self.validator.validate(value)
        value["facts"]["finality"] = "pending"
        with self.assertRaises(ValidationError):
            self.validator.validate(value)

    def test_required_nullable_evidence_fields_cannot_silently_disappear(self):
        value = copy.deepcopy(self.synthetic)
        del value["facts"]["msg_index"]
        with self.assertRaises(ValidationError):
            self.validator.validate(value)
        value = copy.deepcopy(self.synthetic)
        value["facts"]["finality"] = None
        with self.assertRaises(ValidationError):
            self.validator.validate(value)


if __name__ == "__main__":
    unittest.main()
