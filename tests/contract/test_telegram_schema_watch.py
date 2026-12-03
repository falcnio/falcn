"""Offline drift and pin-safety contracts; all protocol definitions are synthetic."""

import contextlib
import copy
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

from ops import telegram_schema_watch as watch


def definition(name, kind="constructor", result="Gift", params=None, number="1"):
    return {"predicate" if kind == "constructor" else "method": name,
            "id": number, "type": result, "params": params or []}


class TelegramSchemaWatchTests(unittest.TestCase):
    def setUp(self):
        self.config = {
            "schema_version": 1, "source_url": watch.SOURCE_URL,
            "methods": ["getGifts"], "constructors": ["document"],
            "result_types": ["Gift"],
            "excluded_constructors": {"privateDetails": "Discard private data"},
            "required_fields": {"constructor:gift": {"id": "long"}},
        }
        self.schema = {
            "constructors": [
                definition("gift", params=[{"name": "id", "type": "long"},
                                            {"name": "optional", "type": "flags.0?string"}]),
                definition("document", result="Document", number="-1"),
                definition("privateDetails"), definition("unrelated", result="Other")],
            "methods": [definition("getGifts", "method", number="2")],
        }
        self.pin = self.make_pin(self.schema)

    def make_pin(self, schema):
        return watch.make_pin(json.dumps(schema).encode(), self.config, "2026-12-03T00:00:00Z")

    def compare(self, schema):
        return watch.compare(self.pin, self.make_pin(schema), self.config)

    def test_pin_integrity_and_private_constructor_exclusion(self):
        watch.verify_pin(self.pin, self.config)
        self.assertEqual(len(self.pin["symbols"]), 3)
        self.assertNotIn("constructor:privateDetails", self.pin["symbols"])
        self.assertEqual(self.pin["symbols"]["constructor:document"]["id"], "ffffffff")

    def test_unrelated_changes_order_and_id_sign_do_not_drift(self):
        changed = copy.deepcopy(self.schema)
        changed["constructors"][-1]["id"] = "55"
        changed["constructors"][2]["params"] = [{"name": "private", "type": "string"}]
        changed["constructors"][1]["id"] = "4294967295"
        changed["constructors"].reverse()
        self.assertEqual(self.compare(changed)["status"], "unchanged")

    def test_used_id_parameter_order_type_and_optional_bit_drift(self):
        for mutation in ("id", "order", "type", "flag"):
            with self.subTest(mutation=mutation):
                changed = copy.deepcopy(self.schema)
                gift = changed["constructors"][0]
                if mutation == "id":
                    gift["id"] = "3"
                elif mutation == "order":
                    gift["params"].reverse()
                elif mutation == "type":
                    gift["params"][0]["type"] = "int"
                else:
                    gift["params"][1]["type"] = "flags.1?string"
                report = self.compare(changed)
                self.assertEqual(report["status"], "drift")
                self.assertEqual(report["changes"][0]["change"], "changed")
                self.assertEqual(bool(report["contract_violations"]), mutation == "type")

    def test_new_union_variant_and_missing_symbols_are_detected(self):
        changed = copy.deepcopy(self.schema)
        changed["constructors"].append(definition("newGift", number="99"))
        self.assertEqual(self.compare(changed)["changes"][0]["change"], "added")
        changed["methods"] = []
        report = self.compare(changed)
        self.assertTrue(any(v["reason"] == "missing_symbol" for v in report["contract_violations"]))
        changed["constructors"] = [d for d in changed["constructors"] if d["type"] != "Gift"]
        self.assertTrue(any(v["reason"] == "missing_result_type" for v in self.compare(changed)["contract_violations"]))

    def test_malformed_and_duplicate_schema_is_rejected(self):
        for mutation in ("duplicate", "parameter", "id", "boolean"):
            with self.subTest(mutation=mutation):
                changed = copy.deepcopy(self.schema)
                if mutation == "duplicate":
                    changed["constructors"].append(changed["constructors"][0])
                elif mutation == "parameter":
                    changed["constructors"][0]["params"].append({"name": "id", "type": "long"})
                else:
                    changed["constructors"][0]["id"] = "4294967296" if mutation == "id" else True
                with self.assertRaises(watch.SchemaError):
                    self.make_pin(changed)
        with self.assertRaises(watch.SchemaError):
            watch.parse_json(b'{"methods": [], "methods": []}')
        with self.assertRaises(watch.SchemaError):
            watch.parse_json(b"x" * (watch.MAX_BYTES + 1))

    def test_tampered_pin_and_config_are_rejected(self):
        for field, value in [("name", None), ("kind", []), ("id", 42), ("params", None)]:
            changed = copy.deepcopy(self.pin)
            changed["symbols"]["constructor:gift"][field] = value
            changed["selection_sha256"] = watch.digest(changed["symbols"])
            with self.subTest(field=field), self.assertRaises(watch.SchemaError):
                watch.verify_pin(changed, self.config)
        changed = copy.deepcopy(self.pin)
        changed["symbols"]["constructor:gift"]["id"] = "00000004"
        with self.assertRaises(watch.SchemaError):
            watch.verify_pin(changed, self.config)
        config = copy.deepcopy(self.config)
        config["methods"].append("newMethod")
        with self.assertRaises(watch.SchemaError):
            watch.verify_pin(self.pin, config)

    def test_cli_exit_codes_and_active_pin_survives_errors(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            config, pin, source = [root / name for name in ["watch.json", "pin.json", "source.json"]]
            report, candidate = root / "report.json", root / "candidate.json"
            for path, value in [(config, self.config), (pin, self.pin), (source, self.schema)]:
                watch.write_json(path, value)
            original = pin.read_bytes()
            args = ["check", "--watchlist", str(config), "--pin", str(pin), "--input", str(source),
                    "--report", str(report), "--candidate", str(candidate)]
            with contextlib.redirect_stdout(io.StringIO()):
                self.assertEqual(watch.main(args), 0)
                self.assertFalse(candidate.exists())
                changed = copy.deepcopy(self.schema)
                changed["constructors"][0]["params"][0]["type"] = "int"
                watch.write_json(source, changed)
                self.assertEqual(watch.main(args), 1)
                self.assertTrue(candidate.exists())
                self.assertEqual(watch.read_json(report)["status"], "drift")
                source.write_bytes(b"invalid")
                self.assertEqual(watch.main(args), 2)
                self.assertEqual(watch.read_json(report)["status"], "unavailable")
                for option in ("--candidate", "--report"):
                    unsafe = args.copy()
                    unsafe[unsafe.index(option) + 1] = str(pin)
                    self.assertEqual(watch.main(unsafe), 2)
            self.assertEqual(pin.read_bytes(), original)

    def test_network_unavailability_is_not_drift(self):
        with patch.object(watch, "fetch_schema", side_effect=OSError("no network")):
            with contextlib.redirect_stdout(io.StringIO()) as output:
                self.assertEqual(watch.main(["check"]), 2)
            self.assertEqual(json.loads(output.getvalue())["status"], "unavailable")


if __name__ == "__main__":
    unittest.main()
