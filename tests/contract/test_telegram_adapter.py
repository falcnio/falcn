"""Exercise real SDK object shapes without network access or real account data."""

import base64
import binascii
import copy
import datetime as dt
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import AsyncMock

from jsonschema import Draft202012Validator, FormatChecker
from telethon import types

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))
sys.path.insert(0, str(ROOT / "ops"))
from falcn_tg_ingest.adapter import Adapter, AdapterError, raw_address
from capture_telegram import Capture, bundle_digest, load_bundle, replay

OBSERVED = "2026-12-01T00:00:00Z"


def sdk_objects():
    document = types.Document(id=6000000000000000001, access_hash=777,
                              file_reference=b"PRIVATE_SECRET_REFERENCE", date=dt.datetime(2026, 12, 1, tzinfo=dt.UTC),
                              mime_type="application/x-tgsticker", size=100, dc_id=1, attributes=[])
    attributes = [
        types.StarGiftAttributeModel("Alpha", document, types.StarGiftAttributeRarity(15)),
        types.StarGiftAttributePattern("Orbit", document, types.StarGiftAttributeRarityRare()),
        types.StarGiftAttributeBackdrop("Charcoal", 77, 0x2c2c2c, 0xb0b0b, 0x4a4a4a, 0xffffff,
                                       types.StarGiftAttributeRarityLegendary()),
        types.StarGiftAttributeOriginalDetails(recipient_id=types.PeerUser(8800001),
                                               date=dt.datetime(2026, 12, 1, tzinfo=dt.UTC), sender_id=types.PeerUser(8800002),
                                               message=types.TextWithEntities("PRIVATE_SECRET_MESSAGE", [])),
    ]
    gift = types.StarGiftUnique(id=7000000000000000001, gift_id=5000000000000000001,
                               title="A display name", slug="FixtureBloom-1", num=1, attributes=attributes,
                               availability_issued=3, availability_total=100,
                               owner_id=types.PeerUser(8800003), owner_name="PRIVATE_SECRET_OWNER",
                               owner_address="PRIVATE_SECRET_WALLET", released_by=types.PeerUser(8800004),
                               host_id=types.PeerUser(8800005), gift_address="0:" + "A" * 64)
    base = types.StarGift(id=5000000000000000001, sticker=document, stars=100, convert_stars=50,
                         title=None, limited=True, availability_total=100, availability_remains=90,
                         availability_resale=1, released_by=types.PeerUser(8800004))
    catalog = types.payments.StarGifts(hash=-1, gifts=[base], chats=[], users=[])
    # Unknown optional fields and these envelope values must never be traversed.
    catalog.users = "PRIVATE_SECRET_USERS"
    catalog.chats = "PRIVATE_SECRET_CHATS"
    gift.future_optional_field = "PRIVATE_SECRET_OPTIONAL"
    for obj in (catalog, gift, document, *attributes):
        obj.to_dict = lambda: (_ for _ in ()).throw(AssertionError("Whole TL serialization is forbidden"))
    return catalog, gift


def synthetic_bundle():
    adapter = Adapter()
    catalog, gift = sdk_objects()
    records = []
    for method, wire in [("payments.getStarGifts", adapter.sanitize_catalog(catalog)),
                         ("payments.getResaleStarGifts", adapter.sanitize_gift(gift)),
                         ("payments.getUniqueStarGift", adapter.sanitize_gift(gift))]:
        normalize = adapter.normalize_catalog if wire["kind"] == "catalog" else adapter.normalize_gift
        records.append({"method": method, "observed_at": OBSERVED, "elapsed_ms": 0,
                        "wire": wire, "observation": normalize(wire, OBSERVED)})
    return {"schema_version": 1, "dataset": "synthetic-telegram-wire-v1", "privacy_policy": "gift-public-facts-v1",
            "client_layer": 233, "schema_selection_sha256": adapter.pin["selection_sha256"],
            "records_sha256": bundle_digest(records), "records": records}


class TelegramAdapterTests(unittest.TestCase):
    def setUp(self):
        self.adapter = Adapter()
        self.catalog, self.gift = sdk_objects()
        self.schema = json.loads((ROOT / "api/schemas/source-observation.schema.json").read_text())

    def validate(self, name, value):
        Draft202012Validator({"$defs": self.schema["$defs"], "$ref": "#/$defs/" + name},
                             format_checker=FormatChecker()).validate(value)

    def test_sdk_constructor_ids_match_pin_and_private_fields_never_serialize(self):
        wire = self.adapter.sanitize_gift(self.gift)
        value = self.adapter.normalize_gift(wire, OBSERVED)
        self.validate("Gift", value)
        output = json.dumps([wire, value])
        self.assertNotIn("PRIVATE_SECRET", output)
        self.assertNotIn("880000", output)
        self.assertNotIn("original_details", output)
        self.assertEqual(value["slug"], "FixtureBloom-1")
        self.assertEqual(value["attributes"]["model"]["document_id"], "6000000000000000001")
        self.assertEqual(value["attributes"]["pattern"]["rarity"], {"tier": "rare"})
        self.assertEqual(value["attributes"]["backdrop"]["colors"]["edge"], "#0b0b0b")
        self.assertEqual(value["nft_address"], "0:" + "a" * 64)

    def test_catalog_unknown_facts_do_not_become_remaining_stock_or_zero(self):
        wire = self.adapter.sanitize_catalog(self.catalog)
        value = self.adapter.normalize_catalog(wire, OBSERVED)
        self.validate("Catalog", value)
        row = value["collections"][0]
        self.assertEqual(row["original"], {
            "document_id": str(self.catalog.gifts[0].sticker.id),
            "mime_type": "application/x-tgsticker", "stars": "100"})
        wire["gifts"][0]["original"]["access_hash"] = 1
        with self.assertRaises(AdapterError):
            self.adapter.normalize_catalog(wire, OBSERVED)
        self.assertIsNone(row["issued"])
        self.assertIsNone(row["title"])
        self.assertEqual(row["total"], 100)
        self.assertNotIn("PRIVATE_SECRET", json.dumps(wire))
        self.catalog.gifts[0].availability_total = None
        self.catalog.gifts[0].availability_remains = None
        value = self.adapter.normalize_catalog(self.adapter.sanitize_catalog(self.catalog), OBSERVED)
        self.assertIsNone(value["collections"][0]["total"])
        self.validate("Catalog", value)

    def test_catalog_resale_facts_flow_when_present_and_stay_null_when_absent(self):
        catalog, _gift = sdk_objects()
        row = self.adapter.normalize_catalog(
            self.adapter.sanitize_catalog(catalog), OBSERVED)["collections"][0]
        self.assertEqual(row["availability_resale"], 1)  # sdk_objects fixture value
        self.assertIsNone(row["resell_min_stars"])
        catalog.gifts[0].availability_resale = 900
        catalog.gifts[0].resell_min_stars = 140000
        wire = self.adapter.sanitize_catalog(catalog)
        row = self.adapter.normalize_catalog(wire, OBSERVED)["collections"][0]
        self.assertEqual(row["availability_resale"], 900)
        self.assertEqual(row["resell_min_stars"], 140000)
        self.validate("Catalog", {"schema_version": 1, "source": "telegram",
                                   "provider": "telegram", "observed_at": OBSERVED,
                                   "hash": "-1", "not_modified": False,
                                   "collections": [row]})

    def test_required_constructor_and_attribute_changes_fail_closed(self):
        for mutation in ("id", "missing", "duplicate", "unknown", "rarity", "color"):
            with self.subTest(mutation=mutation):
                _, gift = sdk_objects()
                if mutation == "id":
                    gift.CONSTRUCTOR_ID = 1
                elif mutation == "missing":
                    gift.attributes = gift.attributes[1:]
                elif mutation == "duplicate":
                    gift.attributes.append(gift.attributes[0])
                elif mutation == "unknown":
                    gift.attributes.append(object())
                elif mutation == "rarity":
                    gift.attributes[0].rarity.permille = 1001
                else:
                    gift.attributes[2].center_color = -1
                with self.assertRaises(AdapterError) as raised:
                    self.adapter.sanitize_gift(gift)
                self.assertNotIn("PRIVATE_SECRET", str(raised.exception))

    def test_resale_listing_extraction_stars_and_ton_fail_closed(self):
        _, gift = sdk_objects()
        # No resell_amount: not listed.
        self.assertEqual(self.adapter.sanitize_listing(gift), [])
        # StarsAmount whole stars.
        gift.resell_amount = [types.StarsAmount(amount=140000, nanos=0)]
        wires = self.adapter.sanitize_listing(gift)
        self.assertEqual(len(wires), 1)
        value = self.adapter.normalize_listing(wires[0], OBSERVED)
        self.assertEqual((value["currency"], value["price_native"], value["market"]), ("STARS", "140000", "telegram"))
        self.assertEqual((value["slug"], value["num"], value["listed_at"]), ("FixtureBloom-1", 1, OBSERVED))
        self.assertNotIn("PRIVATE_SECRET", json.dumps(value))
        # StarsTonAmount nano-GRAM.
        gift.resell_amount = [types.StarsTonAmount(amount=1250000000000)]
        wires = self.adapter.sanitize_listing(gift)
        value = self.adapter.normalize_listing(wires[0], OBSERVED)
        self.assertEqual((value["currency"], value["price_native"]), ("GRAM", "1250000000000"))
        self.assertEqual((value["currency_2"], value["price_native_2"]), (None, None))
        # Dual-currency: ONE listing, Stars primary by default, TON
        # primary when resale_ton_only; entry order does not matter.
        gift.resale_ton_only = None
        gift.resell_amount = [types.StarsTonAmount(amount=5000000000),
                              types.StarsAmount(amount=140000, nanos=0)]
        value = self.adapter.normalize_listing(
            self.adapter.sanitize_listing(gift)[0], OBSERVED)
        self.assertEqual((value["currency"], value["price_native"]), ("STARS", "140000"))
        self.assertEqual((value["currency_2"], value["price_native_2"]), ("GRAM", "5000000000"))
        gift.resale_ton_only = True
        value = self.adapter.normalize_listing(
            self.adapter.sanitize_listing(gift)[0], OBSERVED)
        self.assertEqual((value["currency"], value["price_native"]), ("GRAM", "5000000000"))
        self.assertEqual((value["currency_2"], value["price_native_2"]), ("STARS", "140000"))
        gift.resale_ton_only = None
        # Fail-closed variants.
        for amounts in ([types.StarsAmount(amount=1, nanos=5)], [types.StarsAmount(amount=0, nanos=0)],
                        [types.StarsAmount(amount=1, nanos=0), types.StarsAmount(amount=2, nanos=0)],
                        [types.StarsTonAmount(amount=0)], ["PRIVATE_SECRET"]):
            gift.resell_amount = amounts
            with self.subTest(amounts=type(amounts[0]).__name__):
                with self.assertRaises(AdapterError):
                    self.adapter.sanitize_listing(gift)
        # Normalize rejects tampered currency/constructor pairing.
        gift.resell_amount = [types.StarsAmount(amount=5, nanos=0)]
        wire = self.adapter.sanitize_listing(gift)[0]
        wire["currency"] = "GRAM"
        with self.assertRaises(AdapterError):
            self.adapter.normalize_listing(wire, OBSERVED)

    def test_replay_rejects_unknown_private_fields_missing_flags_and_lossy_ids(self):
        wire = self.adapter.sanitize_gift(self.gift)
        for mutation in ("private", "missing", "numeric_id", "slug", "duplicate_kind", "boolean"):
            changed = copy.deepcopy(wire)
            if mutation == "private":
                changed["owner_id"] = "PRIVATE_SECRET"
            elif mutation == "missing":
                del changed["burned"]
            elif mutation == "numeric_id":
                changed["gift_id"] = 5000000000000000001
            elif mutation == "slug":
                changed["slug"] = "FixtureBloom-2"
            elif mutation == "duplicate_kind":
                changed["attributes"][1] = changed["attributes"][0]
            else:
                changed["num"] = True
            with self.subTest(mutation=mutation), self.assertRaises(AdapterError):
                self.adapter.normalize_gift(changed, OBSERVED)

    def test_address_crc_tag_and_workchain_are_verified(self):
        body = bytes([0x11, 0xff]) + b"\x01" * 32
        friendly = base64.urlsafe_b64encode(body + binascii.crc_hqx(body, 0).to_bytes(2, "big")).decode()
        self.assertEqual(raw_address(friendly), "-1:" + "01" * 32)
        for invalid in (friendly[:-1] + ("A" if friendly[-1] != "A" else "B"), "128:" + "a" * 64, "-0:" + "a" * 64):
            with self.subTest(invalid=invalid), self.assertRaises(AdapterError):
                raw_address(invalid)
        body = bytes([0x91, 0]) + b"\x01" * 32
        testnet = base64.urlsafe_b64encode(body + binascii.crc_hqx(body, 0).to_bytes(2, "big")).decode()
        with self.assertRaises(AdapterError):
            raw_address(testnet)

    def test_sanitized_bundle_replays_and_tampering_is_detected(self):
        bundle = synthetic_bundle()
        values = replay(bundle, self.adapter)
        self.assertEqual(len(values), 3)
        self.validate("Catalog", values[0])
        self.validate("Gift", values[1])
        changed = copy.deepcopy(bundle)
        changed["records"][1]["wire"]["slug"] = "Changed-1"
        with self.assertRaises(AdapterError):
            replay(changed, self.adapter)
        changed["records_sha256"] = bundle_digest(changed["records"])
        with self.assertRaises(AdapterError):
            replay(changed, self.adapter)
        with tempfile.TemporaryDirectory() as directory:
            file = Path(directory) / "fixture.json"
            file.write_text('{"records":[],"records":[]}', encoding="utf-8")
            with self.assertRaises(AdapterError):
                load_bundle(file)

    def test_cross_method_identity_and_complete_capture_are_required(self):
        bundle = synthetic_bundle()
        changed = copy.deepcopy(bundle)
        changed["records"][2]["wire"]["id"] = "7000000000000000002"
        changed["records_sha256"] = bundle_digest(changed["records"])
        with self.assertRaises(AdapterError):
            replay(changed, self.adapter)
        changed = copy.deepcopy(bundle)
        changed["records"] = changed["records"][:1]
        changed["records_sha256"] = bundle_digest(changed["records"])
        with self.assertRaises(AdapterError):
            replay(changed, self.adapter)

    def test_committed_wire_bundles_are_closed_and_replayable(self):
        fixtures = sorted((ROOT / "tests/fixtures/telegram").glob("*.json"))
        fixtures += sorted((ROOT / "tests/recorded/telegram").glob("*.json"))
        self.assertTrue(fixtures)
        for path in fixtures:
            with self.subTest(path=path.name):
                bundle = load_bundle(path)
                values = replay(bundle, self.adapter)
                for value in values:
                    self.validate("Catalog" if "collections" in value else "GiftValue" if "estimate" in value else "Gift", value)


class CaptureFlowTests(unittest.IsolatedAsyncioTestCase):
    async def test_capture_is_bounded_and_discards_resale_envelope_identities(self):
        adapter = Adapter()
        catalog, gift = sdk_objects()
        resale = types.payments.ResaleStarGifts(count=1, gifts=[gift], chats=[], users=[])
        resale.users, resale.chats = "PRIVATE_SECRET_USERS", "PRIVATE_SECRET_CHATS"
        detail = types.payments.UniqueStarGift(gift=gift, chats=[], users=[])
        detail.users = "PRIVATE_SECRET_USERS"
        client = AsyncMock(side_effect=[resale, detail])
        capture = Capture(adapter)
        result = await capture(client, catalog)
        self.assertEqual(result["captured_methods"], 3)
        self.assertEqual(client.await_count, 2)
        request = client.await_args_list[0].args[0]
        self.assertEqual(request.limit, 1)
        self.assertEqual(request.offset, "")
        self.assertEqual(request.gift_id, catalog.gifts[0].id)
        self.assertEqual(client.await_args_list[1].args[0].slug, gift.slug)
        self.assertNotIn("PRIVATE_SECRET", json.dumps(capture.bundle))
        self.assertEqual(len(replay(capture.bundle, adapter)), 3)

    async def test_wrong_collection_stops_before_detail_and_writes_no_bundle(self):
        catalog, gift = sdk_objects()
        gift.gift_id = 99
        client = AsyncMock(return_value=types.payments.ResaleStarGifts(count=1, gifts=[gift], chats=[], users=[]))
        capture = Capture(Adapter())
        with self.assertRaises(AdapterError):
            await capture(client, catalog)
        self.assertIsNone(capture.bundle)
        self.assertEqual(client.await_count, 1)


if __name__ == "__main__":
    unittest.main()
