"""Purchase lookups for collectible usernames and numbers (offline fakes only).

No live Telegram auth, broker or network is used.
"""

import asyncio
import datetime as dt
import json
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))
sys.path.insert(0, str(ROOT / "ops"))

from telethon import types

from falcn_tg_ingest.resale_adapter import (
    ResaleFloodWaitError,
    ResalePageSource,
    ResaleSanitizationError,
    ResaleSourceError,
    ResaleValidationError,
)
from telegram_refresh import COLLECTIBLES_PER_MINUTE, RefreshWorker


class CollectibleNotFoundError(Exception):
    pass


class FloodWaitError(Exception):
    seconds = 30


def info(**changes):
    values = dict(purchase_date=dt.datetime(2026, 1, 18, tzinfo=dt.UTC), currency="USD", amount=704,
                  crypto_currency="TON", crypto_amount=10_000_000_000, url="https://fragment.com/username/x")
    values.update(changes)
    return types.fragment.CollectibleInfo(**values)


class FakeClient:
    def __init__(self, *items):
        self.items, self.calls = list(items), []

    async def fetch_resale_page(self, gift_id, offset, limit):
        raise AssertionError("not a resale test")

    async def fetch_collectible_info(self, kind, value):
        self.calls.append((kind, value))
        item = self.items.pop(0)
        if isinstance(item, BaseException):
            raise item
        return item


async def no_sleep(_delay):
    return None


def make_source(client):
    return ResalePageSource(client=client, sleep=no_sleep)


class CollectibleInfoTests(unittest.TestCase):
    def test_only_date_and_amounts_leave_the_adapter(self):
        client = FakeClient(info())
        result = asyncio.run(make_source(client).collectible_info("username", "fixtureuser"))
        self.assertEqual(result, {"purchased_at": "2026-01-18T00:00:00Z", "currency": "USD", "amount": "704",
                                  "crypto_currency": "TON", "crypto_amount": "10000000000"})
        self.assertEqual(client.calls, [("username", "fixtureuser")])

    def test_invisible_collectible_is_none_and_faults_stay_faults(self):
        self.assertIsNone(asyncio.run(make_source(FakeClient(CollectibleNotFoundError())).collectible_info("number", "88800001314")))
        for error, expected in [(RuntimeError("PRIVATE_SECRET"), ResaleSourceError), (FloodWaitError(), ResaleFloodWaitError)]:
            with self.assertRaises(expected) as caught:
                asyncio.run(make_source(FakeClient(error)).collectible_info("username", "fixtureuser"))
            self.assertNotIn("PRIVATE_SECRET", str(caught.exception))

    def test_bad_input_and_bad_replies_are_refused(self):
        client = FakeClient()
        for kind, value in [("username", "Bad Name"), ("number", "12345"), ("wallet", "x")]:
            with self.assertRaises(ResaleValidationError):
                asyncio.run(make_source(client).collectible_info(kind, value))
        self.assertEqual(client.calls, [])
        for change in [{"purchase_date": None}, {"amount": -1}, {"crypto_currency": "ton coin"}]:
            with self.assertRaises(ResaleSanitizationError):
                asyncio.run(make_source(FakeClient(info(**change))).collectible_info("username", "fixtureuser"))

    def test_worker_answers_and_keeps_its_budget(self):
        class Source:
            async def collectible_info(self, kind, value):
                return None

        with tempfile.TemporaryDirectory() as directory:
            worker = RefreshWorker(Source(), Path(directory) / "park")

            async def run():
                return await worker.fetch({"collectible": "username", "value": "fixtureuser"}, [Writer()])

            class Writer:
                def is_closing(self):
                    return False

            self.assertEqual(json.loads(json.dumps(asyncio.run(run()))), {"found": False})
        taken = [worker.take_lookup() for _ in range(COLLECTIBLES_PER_MINUTE + 1)]
        self.assertEqual(taken.count(True), COLLECTIBLES_PER_MINUTE)
        self.assertFalse(taken[-1])


if __name__ == "__main__":
    unittest.main()
