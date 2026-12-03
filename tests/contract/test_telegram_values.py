"""Localized fiat values remain exact, private-free and distinct from USD/FX."""

import copy
import datetime as dt
import json
from pathlib import Path
import sys
import unittest
from unittest.mock import AsyncMock

from jsonschema import Draft202012Validator, FormatChecker
from telethon import types

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))
sys.path.insert(0, str(ROOT / "ops"))
from lochin_tg_ingest.adapter import Adapter, AdapterError
from lochin_tg_ingest.values import ValueAdapter
from capture_telegram import Capture, bundle_digest, replay
from test_telegram_adapter import OBSERVED, sdk_objects, synthetic_bundle


def sdk_value(currency="USD", value=9007199254740993):
    info = types.payments.UniqueStarGiftValueInfo(
        currency=currency, value=value, initial_sale_date=dt.datetime(2026, 12, 1, tzinfo=dt.UTC),
        initial_sale_stars=0, initial_sale_price=12345, last_sale_price=None, last_sale_date=None,
        floor_price=0, average_price=None, listed_count=0, fragment_listed_count=None,
        fragment_listed_url="PRIVATE_SECRET_TRACKING_URL", value_is_average=True)
    info.owner_id = "PRIVATE_SECRET_OWNER"
    info.to_dict = lambda: (_ for _ in ()).throw(AssertionError("Whole TL serialization is forbidden"))
    return info


def synthetic_value_bundle():
    adapter, values = Adapter(), ValueAdapter()
    bundle = synthetic_bundle()
    gift = bundle["records"][1]["wire"]
    wire = values.sanitize(sdk_value(), gift["gift_id"], gift["slug"])
    record = {"method": "payments.getUniqueStarGiftValueInfo", "observed_at": OBSERVED,
              "elapsed_ms": 0, "wire": wire, "observation": values.normalize(wire, OBSERVED)}
    bundle.update(schema_version=2, dataset="synthetic-telegram-wire-v2", fiat_registry_sha256=values.registry_hash)
    bundle["records"].append(record)
    bundle["records_sha256"] = bundle_digest(bundle["records"])
    replay(bundle, adapter)
    return bundle


class TelegramValueTests(unittest.TestCase):
    def setUp(self):
        self.values = ValueAdapter()
        self.gift_id, self.slug = "5000000000000000001", "FixtureBloom-1"
        schema = json.loads((ROOT / "api/schemas/source-observation.schema.json").read_text())
        self.validator = Draft202012Validator({"$defs": schema["$defs"], "$ref": "#/$defs/GiftValue"}, format_checker=FormatChecker())

    def observe(self, info):
        return self.values.normalize(self.values.sanitize(info, self.gift_id, self.slug), OBSERVED)

    def test_usd_minor_units_are_exact_and_source_units_are_retained(self):
        value = self.observe(sdk_value())
        self.validator.validate(value)
        self.assertEqual(value["estimate"], {"currency": "USD", "minor_units": "9007199254740993", "exponent": 2, "decimal": "90071992547409.93"})
        self.assertEqual(value["initial_price"]["decimal"], "123.45")
        self.assertEqual(value["initial_stars"], {"currency": "STARS", "amount": "0"})

    def test_currency_scale_is_not_assumed_or_converted_through_fx(self):
        for currency, decimal, exponent in [("JPY", "12345", 0), ("BHD", "12.345", 3), ("ZZZ", None, None)]:
            with self.subTest(currency=currency):
                value = self.observe(sdk_value(currency, 12345))
                self.validator.validate(value)
                self.assertEqual(value["estimate"]["currency"], currency)
                self.assertEqual(value["estimate"]["decimal"], decimal)
                self.assertEqual(value["estimate"]["exponent"], exponent)
                self.assertNotIn("usd", value)

    def test_null_and_observed_zero_remain_distinct(self):
        value = self.observe(sdk_value())
        self.assertIsNone(value["last_price"])
        self.assertIsNone(value["last_sale_at"])
        self.assertIsNone(value["average"])
        self.assertIsNone(value["fragment_listed_count"])
        self.assertEqual(value["floor"]["minor_units"], "0")
        self.assertEqual(value["listed_count"], 0)
        self.assertTrue(value["value_is_average"])

    def test_private_optional_fields_and_urls_are_never_serialized(self):
        wire = self.values.sanitize(sdk_value(), self.gift_id, self.slug)
        self.assertNotIn("PRIVATE_SECRET", json.dumps(wire))
        self.assertNotIn("fragment_listed_url", wire)
        self.assertEqual(wire["slug"], self.slug)

    def test_invalid_units_prices_constructors_and_missing_facts_fail(self):
        for field, invalid in [("value", -1), ("value", 1.5), ("currency", "usd"), ("initial_sale_stars", None),
                               ("listed_count", True), ("CONSTRUCTOR_ID", 1)]:
            with self.subTest(field=field, invalid=invalid):
                info = sdk_value()
                setattr(info, field, invalid)
                with self.assertRaises(AdapterError):
                    self.values.sanitize(info, self.gift_id, self.slug)
        wire = self.values.sanitize(sdk_value(), self.gift_id, self.slug)
        del wire["floor_price"]
        with self.assertRaises(AdapterError):
            self.values.normalize(wire, OBSERVED)

    def test_v1_remains_replayable_and_v2_binds_currency_pin_and_item(self):
        self.assertEqual(len(replay(synthetic_bundle(), Adapter())), 3)
        bundle = synthetic_value_bundle()
        self.assertEqual(len(replay(bundle, Adapter())), 4)
        changed = copy.deepcopy(bundle)
        changed["fiat_registry_sha256"] = "0" * 64
        with self.assertRaises(AdapterError):
            replay(changed, Adapter())
        changed = copy.deepcopy(bundle)
        record = changed["records"][3]
        record["wire"]["slug"] = "OtherPrefix-1"
        record["observation"] = self.values.normalize(record["wire"], OBSERVED)
        changed["records_sha256"] = bundle_digest(changed["records"])
        with self.assertRaises(AdapterError):
            replay(changed, Adapter())


class ValueCaptureTests(unittest.IsolatedAsyncioTestCase):
    async def test_opt_in_adds_exactly_one_bound_value_request(self):
        catalog, gift = sdk_objects()
        resale = types.payments.ResaleStarGifts(count=1, gifts=[gift], chats=[], users=[])
        detail = types.payments.UniqueStarGift(gift=gift, chats=[], users=[])
        client = AsyncMock(side_effect=[resale, detail, sdk_value()])
        capture = Capture(Adapter(), include_value=True)
        result = await capture(client, catalog)
        self.assertEqual(result["captured_methods"], 4)
        self.assertEqual(client.await_count, 3)  # Catalog already fetched by shared login helper.
        self.assertEqual(client.await_args_list[2].args[0].slug, gift.slug)
        self.assertNotIn("PRIVATE_SECRET", json.dumps(capture.bundle))
        self.assertEqual(len(replay(capture.bundle, Adapter())), 4)


if __name__ == "__main__":
    unittest.main()
