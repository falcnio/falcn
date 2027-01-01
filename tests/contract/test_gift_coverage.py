"""The coverage measurement runs against fake SDK responses, without network access."""

import json
from pathlib import Path
import random
import sys
import unittest

from jsonschema.exceptions import ValidationError
from telethon import errors, types

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "ops"))
import measure_gift_coverage as coverage
from test_telegram_adapter import sdk_objects

# Everything that would identify a person. None of it may reach the report.
SECRETS = ("PRIVATE_SECRET", "private_secret", "7100000001", "7100000002", "99887766554433", "Fixture-")


def unique(num, **owner):
    return types.StarGiftUnique(id=5000000000 + num, gift_id=1, title="Fixture", slug=f"Fixture-{num}", num=num,
                                attributes=[], availability_issued=500, availability_total=600, **owner)


def user(identifier, minimal=False):
    return types.User(id=identifier, access_hash=99887766554433, first_name="PRIVATE_SECRET_NAME",
                      username="private_secret_handle", min=minimal or None)


def saved(gift):
    # Sender and message are present on the wire and must never be read.
    class Saved:
        def __init__(self):
            self.gift = gift

        def __getattr__(self, name):
            raise AssertionError("Only the gift may be read from a saved gift: " + name)

    return Saved()


class Clock:
    def __init__(self):
        self.now = 0.0

    def __call__(self):
        return self.now

    async def sleep(self, seconds):
        self.now += seconds


class Client:
    def __init__(self, fail_at=None, error=None, refuse_profiles=False):
        self.catalog, _ = sdk_objects()
        self.requests = []
        self.fail_at, self.error, self.refuse_profiles = fail_at, error, refuse_profiles

    async def __call__(self, request):
        self.requests.append(request)
        if len(self.requests) == self.fail_at:
            raise self.error
        name = type(request).__name__
        if name == "GetResaleStarGiftsRequest":
            gifts = [unique(1, owner_id=types.PeerUser(7100000001)), unique(2, owner_id=types.PeerUser(7100000001)),
                     unique(3, owner_address="PRIVATE_SECRET_WALLET"), unique(4, owner_name="PRIVATE_SECRET_NAME")]
            return types.payments.ResaleStarGifts(count=len(gifts), gifts=gifts, chats=[], users=[user(7100000001)])
        if name == "GetUniqueStarGiftRequest":
            return types.payments.UniqueStarGift(gift=unique(40, owner_id=types.PeerUser(7100000002)), chats=[],
                                                 users=[user(7100000002)])
        if name == "GetSavedStarGiftsRequest":
            if self.refuse_profiles:
                raise errors.BadRequestError(request=request, message="PEER_ID_INVALID", code=400)
            assert request.exclude_unlimited and request.exclude_upgradable and request.exclude_unupgradable
            mine = request.peer.user_id == 7100000001
            gifts = [unique(num) for num in ((1, 2, 5, 6) if mine else (40, 41))]
            gifts.append(unique(7 if mine else 42, host_id=types.PeerUser(request.peer.user_id)))
            return types.payments.SavedStarGifts(count=len(gifts), gifts=[saved(gift) for gift in gifts], chats=[], users=[])
        raise AssertionError("Unexpected method " + name)


def connection(status="connected", **extra):
    return {"status": status, "catalog_request_count": 1, "logout": "confirmed", **extra}


class CoverageTests(unittest.IsolatedAsyncioTestCase):
    async def run_measurement(self, settings=None, **client_options):
        clock = Clock()
        client = Client(**client_options)
        runner = coverage.Coverage(settings or coverage.config(1, 1, 3, 5, 3), clock=clock, sleep=clock.sleep,
                                   chooser=random.Random(1))
        result = await runner(client, client.catalog)
        report = runner.report(connection(result["status"]))
        coverage.validate_report(report)
        return client, clock, report

    async def test_counts_new_gifts_per_profile_read(self):
        client, clock, report = await self.run_measurement()
        self.assertEqual(report["outcome"], "completed")
        self.assertEqual(report["source_calls"], 1 + len(client.requests))
        self.assertEqual((report["listed"]["gifts"], report["listed"]["owner_telegram"], report["listed"]["owner_wallet"],
                          report["listed"]["owner_name_only"]), (4, 2, 1, 1))
        listed, numbers = report["profiles"]["listed"], report["profiles"]["numbers"]
        # Five shown, two of them already known from the listing.
        self.assertEqual((listed["sampled"], listed["requests"], listed["collectibles_returned"], listed["already_known"],
                          listed["hosted"], listed["size"]["two_to_five"]), (1, 1, 5, 2, 1, 1))
        self.assertEqual(listed["new_gifts_per_request"], 3)
        self.assertEqual((numbers["sampled"], numbers["new_gifts_per_request"]), (1, 2))
        self.assertEqual(report["projection"]["new_gifts_per_request"], 2.5)
        self.assertEqual(report["projection"]["days_at_1_rps"], 46.3)
        # One request a second, counting the catalog read of the login.
        self.assertEqual(clock.now, len(client.requests))

    async def test_report_holds_no_identity(self):
        _, _, report = await self.run_measurement()
        text = json.dumps(report)
        for secret in SECRETS:
            self.assertNotIn(secret, text)
        report["profiles"]["listed"]["owner"] = "PRIVATE_SECRET_NAME"
        with self.assertRaises(ValidationError):
            coverage.validate_report(report)

    async def test_first_flood_wait_stops_and_keeps_partial_counts(self):
        client, _, report = await self.run_measurement(fail_at=3, error=errors.FloodWaitError(request=None, capture=77))
        self.assertEqual((report["outcome"], report["wait_seconds"], len(client.requests)), ("flood_wait", 77, 3))
        self.assertEqual(report["listed"]["gifts"], 4)
        self.assertEqual(report["profiles"]["listed"]["requests"], 0)
        self.assertIsNone(report["projection"]["days_at_1_rps"])

    async def test_a_refused_profile_is_counted_and_the_run_goes_on(self):
        _, _, report = await self.run_measurement(refuse_profiles=True)
        self.assertEqual(report["outcome"], "completed")
        self.assertEqual((report["profiles"]["listed"]["refused"], report["profiles"]["numbers"]["refused"]), (1, 1))
        self.assertEqual(report["profiles"]["listed"]["new_gifts_per_request"], 0)

    async def test_holding_a_rate_records_how_long_it_lasted(self):
        _, _, report = await self.run_measurement(coverage.config(2, 1, 0, 1, 1, 1))
        self.assertEqual((report["rate"]["seconds"], report["rate"]["requests"]), (60, 120))
        self.assertIsNone(report["rate"]["flood_wait_after_seconds"])

    async def test_a_saved_session_is_never_logged_out(self):
        clock = Clock()

        class Saved(Client):
            closed = False

            async def connect(self):
                pass

            async def disconnect(self):
                self.closed = True

            def log_out(self):
                raise AssertionError("A saved session must never be logged out")

            async def __call__(self, request):
                if type(request).__name__ == "GetStarGiftsRequest":
                    return self.catalog
                return await super().__call__(request)

        client = Saved()
        runner = coverage.Coverage(coverage.config(1, 1, 1, 5, 1), clock=clock, sleep=clock.sleep, chooser=random.Random(1))
        outcome = await coverage.run_saved(runner, client)
        report = runner.report(outcome)
        coverage.validate_report(report)
        self.assertTrue(client.closed)
        self.assertEqual((report["outcome"], report["logout"]), ("completed", "not_needed"))

    def test_configuration_is_bounded(self):
        for bad in ({"rate": 4}, {"owners": 0}, {"soak_minutes": 999}, {"numbers": -1}):
            with self.assertRaises(ValueError):
                coverage.config(**bad)

    def test_unreadable_owners_are_not_read(self):
        gift = unique(1, owner_id=types.PeerUser(7100000001))
        response = types.payments.UniqueStarGift(gift=gift, chats=[], users=[user(7100000001, minimal=True)])
        self.assertEqual(coverage.owner_of(gift, response, types), ("telegram", None))


if __name__ == "__main__":
    unittest.main()
