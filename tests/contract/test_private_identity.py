"""Closed internal ciphertext and explicit owner-projection wire contracts."""

import copy
import json
from pathlib import Path
import unittest

from jsonschema import Draft202012Validator, ValidationError

ROOT = Path(__file__).resolve().parents[2]


class PrivateIdentityContracts(unittest.TestCase):
    def setUp(self):
        self.schema = json.loads((ROOT / "api/schemas/private-identity.schema.json").read_text())
        Draft202012Validator.check_schema(self.schema)
        self.encrypted = Draft202012Validator({"$defs": self.schema["$defs"], "$ref": "#/$defs/EncryptedIdentity"})
        self.view = Draft202012Validator({"$defs": self.schema["$defs"], "$ref": "#/$defs/OwnerView"})
        self.fixture = json.loads((ROOT / "tests/fixtures/privacy/structural-envelope.json").read_text())

    def test_explicitly_structural_and_redacted_fixtures_match_contract(self):
        paths = sorted((ROOT / "tests/fixtures/privacy").glob("*.json"))
        self.assertEqual(len(paths), 3)
        validator = Draft202012Validator(self.schema)
        for path in paths:
            validator.validate(json.loads(path.read_text()))
        self.assertEqual(self.fixture["scope"], "synthetic-contract")
        self.assertNotIn("peer_id", self.fixture)

    def test_storage_rejects_plaintext_original_details_bidder_and_key_material(self):
        for key in ["owner_id", "display_name", "original_sender", "recipient", "message", "bidder_id", "phone", "session", "key", "wrapped_key"]:
            with self.subTest(key=key):
                changed = copy.deepcopy(self.fixture)
                changed[key] = "PRIVATE_SYNTHETIC"
                with self.assertRaises(ValidationError):
                    self.encrypted.validate(changed)

    def test_routing_metadata_and_crypto_format_are_bounded(self):
        for key, value in [("scope", "x" * 65), ("scope", "test\n"), ("subject_id", "9007199254740993"),
                           ("subject_id", self.fixture["subject_id"].upper()), ("key_ref", "https://example.test/key"),
                           ("ciphertext", ""), ("ciphertext", "not_base64"), ("ciphertext", "A" * 2772),
                           ("schema_version", 2), ("schema_version", True), ("algorithm", "AES-CBC")]:
            with self.subTest(key=key, value=value):
                changed = copy.deepcopy(self.fixture)
                changed[key] = value
                with self.assertRaises(ValidationError):
                    self.encrypted.validate(changed)

    def test_required_storage_fields_cannot_be_missing_null_or_case_aliased(self):
        for key in self.fixture:
            for change in ["missing", "null", "case"]:
                with self.subTest(key=key, change=change):
                    changed = copy.deepcopy(self.fixture)
                    if change == "null":
                        changed[key] = None
                    else:
                        value = changed.pop(key)
                        if change == "case":
                            changed[key.upper()] = value
                    with self.assertRaises(ValidationError):
                        self.encrypted.validate(changed)

    def test_redacted_and_unavailable_views_require_null_personal_fields(self):
        for state in ["redacted", "unavailable"]:
            value = {"state": state, "peer_kind": None, "peer_id": None, "display_name": None}
            self.view.validate(value)
            for key, private in [("peer_kind", "user"), ("peer_id", "9007199254740993"), ("display_name", "SYNTHETIC")]:
                changed = {**value, key: private}
                with self.subTest(state=state, key=key), self.assertRaises(ValidationError):
                    self.view.validate(changed)
            for key in value:
                changed = value.copy()
                changed.pop(key)
                with self.subTest(state=state, missing=key), self.assertRaises(ValidationError):
                    self.view.validate(changed)

    def test_only_explicit_available_views_have_typed_exact_peer_identifiers(self):
        value = {"state": "available", "peer_kind": "user", "peer_id": "9007199254740993", "display_name": None}
        self.view.validate(value)
        for key, invalid in [("peer_id", 9007199254740993), ("peer_id", "01"), ("peer_id", "-1"),
                             ("peer_kind", "bidder"), ("display_name", "bad\nname"), ("state", "fresh"),
                             ("subject_id", self.fixture["subject_id"]), ("owner_wallet", "PRIVATE_SYNTHETIC")]:
            with self.subTest(key=key, invalid=invalid), self.assertRaises(ValidationError):
                self.view.validate({**value, key: invalid})


if __name__ == "__main__":
    unittest.main()
