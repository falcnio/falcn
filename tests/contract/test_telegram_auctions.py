"""Real SDK shapes, aggregate-only privacy boundary and bounded auction capture."""

import asyncio
import contextlib
import copy
import datetime as dt
import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import AsyncMock, patch

from jsonschema import Draft202012Validator, FormatChecker, ValidationError
from telethon import errors, types

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))
sys.path.insert(0, str(ROOT / "ops"))
from lochin_tg_ingest.adapter import AdapterError
from lochin_tg_ingest.auctions import AuctionAdapter, MAX_LEVELS, MAX_ROUNDS
import capture_telegram_auction as capture
from capture_telegram import bundle_digest, load_bundle, load_bundle_bytes
import telegram_schema_watch as watch
from test_telegram_adapter import sdk_objects

OBSERVED = "2026-12-01T00:00:00Z"
GIFT_ID = "5000000000000000001"


def at(day):
    return dt.datetime(2026, 12, day, tzinfo=dt.UTC)


def sdk_auction(kind="active"):
    catalog, _ = sdk_objects()
    gift = catalog.gifts[0]
    gift.auction = True
    if kind == "active":
        state = types.StarGiftAuctionState(version=7, start_date=at(1), end_date=at(2), min_bid_amount=9007199254740993,
            bid_levels=[types.AuctionBidLevel(1, (1 << 63) - 1, at(1)), types.AuctionBidLevel(200, 9007199254740993, at(1))],
            top_bidders=[8800011, 8800012], next_round_at=int(at(2).timestamp()), last_gift_num=100, gifts_left=200,
            current_round=1, total_rounds=10, rounds=[types.StarGiftAuctionRound(1, 60), types.StarGiftAuctionRoundExtendable(8, 120, 10, 30)])
    elif kind == "finished":
        state = types.StarGiftAuctionStateFinished(at(1) - dt.timedelta(days=2), at(1) - dt.timedelta(days=1),
            average_price=9007199254740993, listed_count=0, fragment_listed_count=None, fragment_listed_url="PRIVATE_SECRET_URL")
    else:
        state = types.StarGiftAuctionStateNotModified()
    response = types.payments.StarGiftAuctionState(gift, state, user_state="PRIVATE_SECRET_USER_STATE", timeout=30,
                                                  users="PRIVATE_SECRET_USERS", chats="PRIVATE_SECRET_CHATS")
    for obj in (response, state, gift):
        obj.to_dict = lambda: (_ for _ in ()).throw(AssertionError("Whole TL serialization is forbidden"))
    return catalog, response


def synthetic_bundle(kind="active"):
    adapter = AuctionAdapter()
    _, response = sdk_auction(kind)
    wire = adapter.sanitize(response, GIFT_ID, 7 if kind == "not_modified" else 0)
    records = [{"method": "payments.getStarGiftAuctionState", "observed_at": OBSERVED, "elapsed_ms": 0,
                "wire": wire, "observation": adapter.normalize(wire, OBSERVED)}]
    return {"schema_version": 1, "dataset": "synthetic-telegram-auction-v1", "privacy_policy": "auction-aggregates-v1", "client_layer": 233,
            "schema_selection_sha256": adapter.adapter.pin["selection_sha256"], "records_sha256": bundle_digest(records), "records": records}


class TelegramAuctionTests(unittest.TestCase):
    def setUp(self):
        self.adapter = AuctionAdapter()
        schema = json.loads((ROOT / "api/schemas/source-observation.schema.json").read_text())
        self.validator = Draft202012Validator({"$defs": schema["$defs"], "$ref": "#/$defs/GiftAuction"}, format_checker=FormatChecker())

    def test_all_variants_and_exact_stars_match_closed_schema(self):
        for kind in ("active", "finished", "not_modified"):
            with self.subTest(kind=kind):
                value = capture.replay(synthetic_bundle(kind))
                self.validator.validate(value)
                if kind == "active":
                    self.assertEqual(value["state"], "active_or_pending")
                    self.assertEqual(value["active"]["min_bid"]["amount"], "9007199254740993")
                    self.assertEqual(value["active"]["bid_levels"][0]["amount"]["amount"], "9223372036854775807")
                    self.assertIsNone(value["active"]["rounds"][0]["extend_top"])
                    self.assertEqual(value["active"]["rounds"][1]["extend_window_s"], 30)
                elif kind == "finished":
                    self.assertIsNone(value["finished"]["fragment_listed_count"])
                    self.assertEqual(value["finished"]["listed_count"], 0)
                else:
                    self.assertIsNone(value["active"])
                    self.assertIsNone(value["finished"])

    def test_private_fields_are_never_accessed_even_for_validation(self):
        def forbidden(_):
            raise AssertionError("Private field was accessed")
        _, response = sdk_auction()
        def shield(obj, private):
            fields = {k: v for k, v in vars(obj).items() if k not in private}
            return type(type(obj).__name__, (), {"CONSTRUCTOR_ID": obj.CONSTRUCTOR_ID, **fields,
                                                **{key: property(forbidden) for key in private}})()
        response.state.bid_levels = [shield(level, ("date",)) for level in response.state.bid_levels]
        response.state = shield(response.state, ("top_bidders",))
        response.gift = shield(response.gift, ("released_by", "sticker", "per_user_remains", "auction_slug"))
        response = shield(response, ("users", "chats", "user_state"))
        wire = self.adapter.sanitize(response, GIFT_ID)
        output = json.dumps([wire, self.adapter.normalize(wire, OBSERVED)])
        self.assertNotIn("PRIVATE_SECRET", output)
        self.assertNotIn("880001", output)
        self.assertNotIn("top_bidders", output)
        self.assertNotIn('"date"', output)
        _, finished = sdk_auction("finished")
        finished.state = shield(finished.state, ("fragment_listed_url",))
        self.adapter.sanitize(finished, GIFT_ID)

    def test_identity_constructor_missing_and_invalid_fields_fail_closed(self):
        cases = [("gift", "id", 1), ("gift", "auction", False), ("state", "CONSTRUCTOR_ID", 1),
                 ("state", "min_bid_amount", -1), ("state", "min_bid_amount", 1 << 63),
                 ("state", "version", True), ("state", "current_round", 11), ("state", "next_round_at", None),
                 ("state", "end_date", at(1)), ("state", "gifts_left", None)]
        for target, key, value in cases:
            with self.subTest(target=target, key=key, value=value):
                _, response = sdk_auction()
                setattr(getattr(response, target), key, value)
                with self.assertRaises(AdapterError):
                    self.adapter.sanitize(response, GIFT_ID)
        _, response = sdk_auction()
        response.CONSTRUCTOR_ID = 0
        with self.assertRaises(AdapterError):
            self.adapter.sanitize(response, GIFT_ID)
        _, response = sdk_auction()
        del response.state.gifts_left
        with self.assertRaises(AdapterError):
            self.adapter.sanitize(response, GIFT_ID)

    def test_vectors_sparse_order_and_round_variants_are_bounded(self):
        for mutation in ("levels", "rounds", "duplicate_pos", "round_order", "unknown_round", "extension", "wrong_level_id"):
            with self.subTest(mutation=mutation):
                _, response = sdk_auction()
                state = response.state
                if mutation == "levels":
                    state.bid_levels *= MAX_LEVELS
                elif mutation == "rounds":
                    state.rounds *= MAX_ROUNDS
                elif mutation == "duplicate_pos":
                    state.bid_levels[1].pos = state.bid_levels[0].pos
                elif mutation == "round_order":
                    state.rounds.reverse()
                elif mutation == "unknown_round":
                    state.rounds = [object()]
                elif mutation == "extension":
                    state.rounds[1].extend_window = 0
                else:
                    state.bid_levels[0].CONSTRUCTOR_ID = 1
                with self.assertRaises(AdapterError):
                    self.adapter.sanitize(response, GIFT_ID)

    def test_control_and_old_versions_do_not_invent_fresh_state(self):
        _, response = sdk_auction("not_modified")
        with self.assertRaises(AdapterError):
            self.adapter.sanitize(response, GIFT_ID, 0)
        _, response = sdk_auction()
        wire = self.adapter.sanitize(response, GIFT_ID, 8)
        value = self.adapter.normalize(wire, OBSERVED)
        self.assertEqual(value["active"]["version"], 7)  # Preserve stale response evidence; no cache is applied.
        self.assertEqual(value["requested_version"], 8)
        self.assertNotIn("freshness", value)

    def test_unknown_private_alias_duplicate_and_forged_replay_fail(self):
        for mutation in ("pin", "hash", "wire_private", "observation_private", "case_alias", "wrong_type", "missing"):
            bundle = synthetic_bundle()
            record = bundle["records"][0]
            if mutation == "pin":
                bundle["schema_selection_sha256"] = "0" * 64
            elif mutation == "hash":
                bundle["records_sha256"] = "0" * 64
            elif mutation == "wire_private":
                record["wire"]["state"]["top_bidders"] = [8800011]
            elif mutation == "observation_private":
                record["observation"]["users"] = []
            elif mutation == "case_alias":
                record["wire"]["state"]["Version"] = record["wire"]["state"].pop("version")
            elif mutation == "wrong_type":
                record["observation"]["active"]["current_round"] = True
            else:
                del record["wire"]["state"]["gifts_left"]
            if mutation != "hash":
                bundle["records_sha256"] = bundle_digest(bundle["records"])
            with self.subTest(mutation=mutation), self.assertRaises(AdapterError):
                capture.replay(bundle)
        with self.assertRaises(AdapterError):
            load_bundle_bytes(b'{"state":1,"state":2}')

    def test_schema_rejects_mixed_states_and_private_fields(self):
        value = capture.replay(synthetic_bundle())
        for mutation in ("private", "mixed", "null", "missing", "extension"):
            changed = copy.deepcopy(value)
            if mutation == "private":
                changed["active"]["top_bidders"] = []
            elif mutation == "mixed":
                changed["state"] = "finished"
            elif mutation == "null":
                changed["active"]["min_bid"] = None
            elif mutation == "missing":
                del changed["finished"]
            else:
                changed["active"]["rounds"][0]["extend_top"] = 1
            with self.subTest(mutation=mutation), self.assertRaises(ValidationError):
                self.validator.validate(changed)

    def test_supplemental_pin_integrity_and_all_committed_fixtures(self):
        config = watch.load_watchlist(ROOT / "api/upstream/telegram-auction-watchlist.json")
        pin = self.adapter.adapter.pin
        watch.verify_pin(pin, config)
        for name, definition in pin["symbols"].items():
            if name.startswith("constructor:"):
                cls = getattr(types.payments if definition["name"].startswith("payments.") else types,
                              definition["name"].rsplit(".", 1)[-1][0].upper() + definition["name"].rsplit(".", 1)[-1][1:])
                self.assertEqual(f"{cls.CONSTRUCTOR_ID:08x}", definition["id"])
        paths = sorted((ROOT / "tests/fixtures/telegram-auctions").glob("*.json"))
        self.assertEqual(len(paths), 3)
        for path in paths:
            value = capture.replay(load_bundle(path))
            self.validator.validate(value)


class AuctionCaptureTests(unittest.IsolatedAsyncioTestCase):
    async def test_exactly_one_observed_auction_request(self):
        catalog, response = sdk_auction()
        client = AsyncMock(return_value=response)
        sample = capture.Capture(GIFT_ID)
        result = await sample(client, catalog)
        self.assertEqual(result["auction_request_count"], 1)
        request = client.await_args.args[0]
        self.assertEqual(request.auction.gift_id, int(GIFT_ID))
        self.assertEqual(request.version, 0)
        self.assertEqual(client.await_count, 1)
        self.assertIsNotNone(sample.bundle)
        self.assertNotIn("PRIVATE_SECRET", json.dumps(sample.bundle))

    async def test_unknown_or_nonauction_candidate_makes_zero_requests(self):
        for candidate in ("1", GIFT_ID):
            catalog, _ = sdk_auction()
            if candidate == GIFT_ID:
                catalog.gifts[0].auction = None
            client = AsyncMock()
            sample = capture.Capture(candidate)
            result = await sample(client, catalog)
            self.assertEqual(result["error_code"], "no_observed_auction")
            client.assert_not_called()
            self.assertIsNone(sample.bundle)

    async def test_rpc_errors_timeout_and_cancellation_never_retry_or_publish(self):
        for error in (errors.FloodWaitError(request=None, capture=9), asyncio.TimeoutError(), asyncio.CancelledError()):
            with self.subTest(error=type(error).__name__):
                catalog, _ = sdk_auction()
                client = AsyncMock(side_effect=error)
                sample = capture.Capture()
                with self.assertRaises(type(error)):
                    await sample(client, catalog)
                self.assertEqual(client.await_count, 1)
                self.assertIsNone(sample.bundle)

    async def test_collect_sanitizes_raw_parser_errors_and_response_mismatch(self):
        async def fake_probe(config, after_catalog):
            catalog, response = sdk_auction()
            response.gift = copy.deepcopy(response.gift)
            response.gift.id = 1
            return await after_catalog(AsyncMock(return_value=response), catalog)
        with patch.object(capture.probe, "probe_telegram", side_effect=fake_probe):
            result, bundle = await capture.collect({}, capture.Capture())
        self.assertIsNone(bundle)
        self.assertEqual(result["error_code"], "unsupported_or_invalid_observation")
        self.assertNotIn("PRIVATE_SECRET", json.dumps(result))


class AuctionCLITests(unittest.TestCase):
    def test_offline_replay_and_exclusive_output_require_no_login(self):
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "sample.json"
            source.write_text(json.dumps(synthetic_bundle()))
            original = source.read_bytes()
            with patch.object(capture.probe, "probe_telegram", side_effect=AssertionError("No login")), contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()):
                self.assertEqual(capture.main(["--replay", str(source)]), 0)
                with self.assertRaises(SystemExit):
                    capture.main(["--output", str(source)])
            self.assertEqual(source.read_bytes(), original)


if __name__ == "__main__":
    unittest.main()
