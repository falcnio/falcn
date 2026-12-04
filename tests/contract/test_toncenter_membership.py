"""Check the public getter evidence shape and its recorded discovery link."""

import copy
import json
from pathlib import Path
import unittest

from jsonschema import Draft202012Validator, FormatChecker, ValidationError
from referencing import Registry, Resource

ROOT = Path(__file__).resolve().parents[2]


class MembershipContractTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        schemas = ROOT / "api/schemas"
        discovery = json.loads((schemas / "toncenter-gift-discovery.schema.json").read_text())
        schema = json.loads((schemas / "toncenter-gift-membership.schema.json").read_text())
        Draft202012Validator.check_schema(schema)
        registry = Registry().with_resource(discovery["$id"], Resource.from_contents(discovery))
        cls.validator = Draft202012Validator(schema, registry=registry, format_checker=FormatChecker())
        cls.discovery = json.loads((ROOT / "tests/recorded/gift-discovery/2026-12-03-ChillFlame-337.json").read_text())

    def test_recorded_membership_embeds_the_same_discovery(self):
        paths = list((ROOT / "tests/recorded/gift-membership").glob("*.json"))
        self.assertTrue(paths, "A recorded membership bundle is required")
        for path in paths:
            with self.subTest(path=path.name):
                evidence = json.loads(path.read_text())
                self.validator.validate(evidence)
                self.assertEqual(evidence["snapshot"]["discovery"], self.discovery)

    def test_schema_rejects_raw_stack_owner_and_rounded_index(self):
        path = ROOT / "tests/recorded/gift-membership/2026-12-04-ChillFlame-337.json"
        value = json.loads(path.read_text())
        index = value["snapshot"]["item"]["index"]
        for field, bad in (("index", int(index)), ("owner_address", "private"), ("stack", [])):
            changed = copy.deepcopy(value)
            changed["snapshot"]["item"][field] = bad
            with self.subTest(field=field), self.assertRaises(ValidationError):
                self.validator.validate(changed)
        changed = copy.deepcopy(value)
        changed["dataset"] = "synthetic-toncenter-gift-membership-v1"
        with self.assertRaises(ValidationError):
            self.validator.validate(changed)
