"""Fragment purchase boundaries: SDK constructors, exact units and privacy."""

import contextlib
import copy
import datetime as dt
import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

from jsonschema import Draft202012Validator, FormatChecker, ValidationError
from telethon import functions, types
from telethon.tl.alltlobjects import LAYER

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))
sys.path.insert(0, str(ROOT / "ops"))
from lochin_tg_ingest.adapter import AdapterError
from lochin_tg_ingest.collectibles import CollectibleAdapter, collectible_value
from capture_telegram import bundle_digest, load_bundle, load_bundle_bytes
import replay_telegram_collectible as replay_tool

OBSERVED = "2026-12-04T00:00:00Z"


def sdk_purchase(kind="username", currency="USD", crypto="TON", amount=9007199254740993):
    target = types.InputCollectibleUsername("@Fixture_Name") if kind == "username" else types.InputCollectiblePhone("+88800000001")
    request = functions.fragment.GetCollectibleInfoRequest(target)
    response = types.fragment.CollectibleInfo(purchase_date=dt.datetime(2026, 12, 1, tzinfo=dt.UTC),
        currency=currency, amount=amount, crypto_currency=crypto, crypto_amount=(1 << 63) - 1,
        url="PRIVATE_SECRET_PROFILE_URL")
    for obj in (request, target, response):
        obj.to_dict = lambda: (_ for _ in ()).throw(AssertionError("Whole TL serialization is forbidden"))
    return request, response


def synthetic_bundle(kind="username", currency="USD", crypto="TON", amount=9007199254740993):
    adapter = CollectibleAdapter()
    wire = adapter.sanitize(*sdk_purchase(kind, currency, crypto, amount))
    records = [{"method": "fragment.getCollectibleInfo", "observed_at": OBSERVED, "elapsed_ms": 0,
                "wire": wire, "observation": adapter.normalize(wire, OBSERVED)}]
    return {"schema_version": 1, "dataset": "synthetic-telegram-collectible-v1", "privacy_policy": "collectible-purchases-v1",
            "client_layer": LAYER, "schema_selection_sha256": adapter.adapter.pin["selection_sha256"],
            "fiat_registry_sha256": adapter.values.registry_hash, "records_sha256": bundle_digest(records), "records": records}


class TelegramCollectibleTests(unittest.TestCase):
    def setUp(self):
        self.adapter = CollectibleAdapter()
        schema = json.loads((ROOT / "api/schemas/source-observation.schema.json").read_text())
        self.validator = Draft202012Validator({"$defs": schema["$defs"], "$ref": "#/$defs/CollectiblePurchase"}, format_checker=FormatChecker())

    def test_sdk_username_and_number_shapes_keep_exact_purchase_prices(self):
        for kind, value in [("username", "fixture_name"), ("number", "88800000001")]:
            result = replay_tool.replay(synthetic_bundle(kind))
            self.validator.validate(result)
            self.assertEqual(result["value"], value)
            self.assertEqual(result["fiat_price"]["minor_units"], "9007199254740993")
            self.assertEqual(result["fiat_price"]["decimal"], "90071992547409.93")
            self.assertEqual(result["crypto_price"], {"currency": "TON", "minor_units": "9223372036854775807", "exponent": None, "decimal": None})
            self.assertEqual(result["purchased_at"], "2026-12-01T00:00:00Z")

    def test_currency_exponents_and_zero_remain_explicit_without_fx_or_aliases(self):
        for currency, decimal in [("JPY", "0"), ("BHD", "0.000"), ("ZZZ", None)]:
            result = replay_tool.replay(synthetic_bundle(currency=currency, crypto="BTC", amount=0))
            self.validator.validate(result)
            self.assertEqual(result["fiat_price"]["minor_units"], "0")
            self.assertEqual(result["fiat_price"]["decimal"], decimal)
            self.assertEqual(result["crypto_price"]["currency"], "BTC")
            self.assertIsNone(result["crypto_price"]["exponent"])
            self.assertNotIn("usd", result)

    def test_privacy_fields_are_never_traversed(self):
        request, response = sdk_purchase()
        def forbidden(_):
            raise AssertionError("Private property was traversed")
        fields = {k: v for k, v in vars(response).items() if k != "url"}
        response = type("CollectibleInfo", (), {**fields, "CONSTRUCTOR_ID": response.CONSTRUCTOR_ID,
            **{name: property(forbidden) for name in ("url", "owner_id", "owner_wallet", "user", "phone", "to_json")}})()
        bundle = self.adapter.sanitize(request, response)
        self.assertNotIn("PRIVATE_SECRET", json.dumps(bundle))
        self.assertNotIn('"url"', json.dumps(bundle))

    def test_missing_malformed_future_or_unrecognized_sdk_facts_fail_closed(self):
        for key, invalid in [("amount", None), ("amount", True), ("amount", -1), ("amount", 1 << 63),
                             ("crypto_amount", 1.5), ("crypto_amount", "1"), ("currency", "usd"),
                             ("crypto_currency", "TON\n"), ("purchase_date", None),
                             ("purchase_date", dt.datetime(2026, 12, 1)), ("CONSTRUCTOR_ID", 1)]:
            with self.subTest(key=key, invalid=invalid):
                request, response = sdk_purchase()
                setattr(response, key, invalid)
                with self.assertRaises(AdapterError):
                    self.adapter.sanitize(request, response)
        wire = self.adapter.sanitize(*sdk_purchase())
        for date in [0, -1, True, 1 << 31, int(dt.datetime(2026, 12, 5, tzinfo=dt.UTC).timestamp())]:
            changed = copy.deepcopy(wire)
            changed["purchase_date"] = date
            with self.assertRaises(AdapterError):
                self.adapter.normalize(changed, OBSERVED)

    def test_input_shape_is_validated_without_guessing_issuance_or_identity(self):
        for kind, value in [("username", "@"), ("username", "x" * 33), ("username", "Ｆoo"),
                            ("username", "İ"), ("number", "+998900000000"), ("number", "888 000"),
                            ("number", "888"), ("number", "888" + "1" * 30), ("gift", "Fixture-1")]:
            with self.subTest(kind=kind, value=value), self.assertRaises(AdapterError):
                collectible_value(kind, value)
        self.assertEqual(collectible_value("username", "@A"), "a")  # Shape, not registration policy.
        self.assertEqual(collectible_value("number", "+8880"), "8880")
        request, response = sdk_purchase()
        request.CONSTRUCTOR_ID = 1
        with self.assertRaises(AdapterError):
            self.adapter.sanitize(request, response)
        request, response = sdk_purchase()
        request.collectible.CONSTRUCTOR_ID = 1
        with self.assertRaises(AdapterError):
            self.adapter.sanitize(request, response)

    def test_normalized_json_cannot_smuggle_private_fields_or_fabricated_state(self):
        value = replay_tool.replay(synthetic_bundle())
        for key in ["owner_id", "owner_wallet", "url", "assigned", "state", "freshness", "sale_id"]:
            changed = copy.deepcopy(value)
            changed[key] = "PRIVATE_SECRET"
            with self.assertRaises(ValidationError):
                self.validator.validate(changed)
        for key in ["exponent", "decimal"]:
            changed = copy.deepcopy(value)
            changed["crypto_price"][key] = 9 if key == "exponent" else "1.000000000"
            with self.assertRaises(ValidationError):
                self.validator.validate(changed)

    def test_wire_context_and_all_consumed_fields_are_closed_and_required(self):
        wire = self.adapter.sanitize(*sdk_purchase())
        for key in list(wire):
            changed = copy.deepcopy(wire)
            del changed[key]
            with self.subTest(key=key), self.assertRaises(AdapterError):
                self.adapter.normalize(changed, OBSERVED)
        for key, invalid in [("value", "Fixture_Name"), ("asset_type", "gift"), ("constructor_id", "a2e214a4"), ("owner_id", 123)]:
            changed = copy.deepcopy(wire)
            changed["collectible"][key] = invalid
            with self.subTest(key=key), self.assertRaises(AdapterError):
                self.adapter.normalize(changed, OBSERVED)

    def test_bundle_pins_labels_digests_types_and_method_are_bound(self):
        for key, invalid in [("schema_version", True), ("dataset", "recorded-sanitized-telegram-collectible-v1"),
                             ("privacy_policy", "raw"), ("schema_selection_sha256", "0" * 64),
                             ("fiat_registry_sha256", "0" * 64), ("records_sha256", "0" * 64)]:
            bundle = synthetic_bundle()
            bundle[key] = invalid
            with self.subTest(key=key), self.assertRaises(AdapterError):
                replay_tool.replay(bundle)
        for key, invalid in [("method", "users.getFullUser"), ("elapsed_ms", float("nan")), ("elapsed_ms", True)]:
            bundle = synthetic_bundle()
            bundle["records"][0][key] = invalid
            bundle["records_sha256"] = bundle_digest(bundle["records"])
            with self.subTest(key=key), self.assertRaises(AdapterError):
                replay_tool.replay(bundle)
        bundle = synthetic_bundle()
        bundle["records"][0]["observation"]["schema_version"] = True
        bundle["records_sha256"] = bundle_digest(bundle["records"])
        with self.assertRaises(AdapterError):
            replay_tool.replay(bundle)

    def test_fixture_replay_is_deterministic_and_matches_closed_schema(self):
        paths = sorted((ROOT / "tests/fixtures/telegram-collectibles").glob("*.json"))
        self.assertEqual(len(paths), 3)
        for path in paths:
            with self.subTest(path=path.name):
                bundle = load_bundle(path)
                value = replay_tool.replay(bundle)
                self.validator.validate(value)
                self.assertEqual(value, bundle["records"][0]["observation"])

    def test_cli_is_offline_and_errors_never_echo_values_paths_or_raw_data(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "PRIVATE_SECRET.json"
            path.write_text(json.dumps(synthetic_bundle()))
            for bad in [False, True]:
                if bad:
                    path.write_text('{"PRIVATE_SECRET_OWNER":1}')
                output = io.StringIO()
                with patch("socket.create_connection", side_effect=AssertionError("No network allowed")), contextlib.redirect_stdout(output):
                    code = replay_tool.main(["--replay", str(path)])
                self.assertEqual(code, 2 if bad else 0)
                self.assertNotIn("PRIVATE_SECRET", output.getvalue())
                self.assertNotIn(str(path), output.getvalue())
        with self.assertRaises(AdapterError):
            load_bundle_bytes(b'{"value":1,"value":2}')
        with self.assertRaises(AdapterError):
            load_bundle_bytes(b" " * (1024 * 1024 + 1))


if __name__ == "__main__":
    unittest.main()
