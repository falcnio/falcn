"""Per-gift skip isolation for resale pages (offline fakes only).

Mirrors the fake-client style of test_tg_resale_adapter.py: real
Telethon TL types, synthetic StarGiftUnique gifts poisoned with
PRIVATE_SECRET identity fields, a queued FakeResaleClient and a fake
clock.  No live Telegram auth, broker or network is used.

Contract under test: a gift failing sanitize/normalize is skipped and
counted in ``skipped_gifts`` (count only) while the rest of the page
returns; scope/protocol violations after successful normalization
still raise ResaleProtocolError.
"""

import datetime as dt
import json
import sys
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))

from telethon import types

from lochin_tg_ingest.resale_adapter import (
    GIFT_KEYS,
    ResalePageSource,
    ResaleProtocolError,
)

GIFT_ID = "5000000000000000001"
OTHER_GIFT_ID = "5000000000000000009"


def _no_serialize():
    raise AssertionError("Whole TL serialization is forbidden")


def make_document(tag):
    document = types.Document(
        id=6000000000000000000 + tag, access_hash=777,
        file_reference=b"PRIVATE_SECRET_REFERENCE",
        date=dt.datetime(2026, 12, 1, tzinfo=dt.UTC),
        mime_type="application/x-tgsticker", size=100, dc_id=1, attributes=[])
    document.to_dict = _no_serialize
    return document


def make_gift(num, *, price=100, currency="STARS", gift_id=5000000000000000001,
              listed=True, prefix="FixtureBloom"):
    """Synthetic StarGiftUnique poisoned with identity-bearing fields."""
    document = make_document(num)
    attributes = [
        types.StarGiftAttributeModel("Alpha", document, types.StarGiftAttributeRarity(15)),
        types.StarGiftAttributePattern("Orbit", document, types.StarGiftAttributeRarityRare()),
        types.StarGiftAttributeBackdrop("Charcoal", 77, 0x2c2c2c, 0xb0b0b, 0x4a4a4a, 0xffffff,
                                        types.StarGiftAttributeRarityLegendary()),
        types.StarGiftAttributeOriginalDetails(
            recipient_id=types.PeerUser(8800001),
            date=dt.datetime(2026, 12, 1, tzinfo=dt.UTC), sender_id=types.PeerUser(8800002),
            message=types.TextWithEntities("PRIVATE_SECRET_MESSAGE", [])),
    ]
    gift = types.StarGiftUnique(
        id=7000000000000000000 + num, gift_id=gift_id,
        title="A display name", slug="%s-%d" % (prefix, num), num=num, attributes=attributes,
        availability_issued=3, availability_total=100,
        owner_id=types.PeerUser(8800003), owner_name="PRIVATE_SECRET_OWNER",
        owner_address="PRIVATE_SECRET_WALLET", released_by=types.PeerUser(8800004),
        host_id=types.PeerUser(8800005), gift_address="0:" + "A" * 64)
    gift.future_optional_field = "PRIVATE_SECRET_OPTIONAL"
    gift.bidder_id = types.PeerUser(8800006)
    gift.top_bidders = "PRIVATE_SECRET_BIDDERS"
    if listed:
        if currency == "STARS":
            gift.resell_amount = [types.StarsAmount(amount=price, nanos=0)]
        else:
            gift.resell_amount = [types.StarsTonAmount(amount=price)]
    gift.to_dict = _no_serialize
    for attribute in attributes:
        attribute.to_dict = _no_serialize
    return gift


def make_burned_gift(num):
    """Listed-shape gift whose burned flag the listing sanitizer rejects."""
    gift = make_gift(num)
    gift.burned = True
    return gift


def make_multi_entry_gift(num):
    """Gift with duplicate-currency resell_amount entries (invalid).

    A Stars+TON pair is a valid dual-currency listing since ADR 0042
    follow-up; two Stars entries stay fail-closed sanitization fodder.
    """
    gift = make_gift(num)
    gift.resell_amount = [
        types.StarsAmount(amount=100, nanos=0),
        types.StarsAmount(amount=200, nanos=0),
    ]
    return gift


def make_fractional_stars_gift(num):
    """Gift with fractional Stars (nonzero nanos) the sanitizer rejects."""
    gift = make_gift(num)
    gift.resell_amount = [types.StarsAmount(amount=100, nanos=500_000_000)]
    return gift


class RawPage:
    """Duck-typed resale envelope DTO with poisoned identity fields."""

    def __init__(self, gifts, next_offset=None, count=None):
        self.gifts = gifts
        self.next_offset = next_offset
        self.count = len(gifts) if count is None else count
        self.users = "PRIVATE_SECRET_USERS"
        self.chats = "PRIVATE_SECRET_CHATS"
        self.attributes = "PRIVATE_SECRET_ATTRIBUTES"
        self.counters = "PRIVATE_SECRET_COUNTERS"

    def to_dict(self):
        raise AssertionError("Whole TL serialization is forbidden")


class FakeResaleClient:
    """fetch_resale_page protocol fake: queue of RawPage / exception items."""

    def __init__(self, items):
        self.items = list(items)
        self.calls = []

    async def fetch_resale_page(self, gift_id, offset, limit):
        self.calls.append((gift_id, offset, limit))
        if not self.items:
            raise AssertionError("fake client called more often than queued")
        item = self.items.pop(0)
        if isinstance(item, BaseException):
            raise item
        return item


class FakeClock:
    def __init__(self, start=1000.0):
        self.now = start
        self.sleeps = []

    def monotonic(self):
        return self.now

    async def sleep(self, delay):
        self.sleeps.append(delay)
        self.now += delay

    def wall(self):
        return dt.datetime(2026, 12, 12, tzinfo=dt.UTC)


def make_source(client, clock=None, **kw):
    clock = clock or FakeClock()
    kw.setdefault("wall_now", clock.wall)
    return ResalePageSource(client=client, monotonic=clock.monotonic,
                            sleep=clock.sleep, **kw), clock


class ResalePageSkipTests(unittest.IsolatedAsyncioTestCase):
    async def test_bad_gift_skipped_good_gifts_survive_no_secret_leak(self):
        for label, bad_factory in (
            ("burned", make_burned_gift),
            ("duplicate-currency resell_amount", make_multi_entry_gift),
            ("fractional Stars nanos", make_fractional_stars_gift),
        ):
            with self.subTest(bad=label):
                client = FakeResaleClient([
                    RawPage([make_gift(1, price=250), bad_factory(2),
                             make_gift(3, price=400)], next_offset=None)])
                source, _ = make_source(client)
                page = await source.resale_page(GIFT_ID, "", 10)
                self.assertEqual(set(page), {"listings", "gifts", "skipped_gifts",
                                              "count", "next_offset", "has_more"})
                self.assertEqual(page["count"], 3)
                self.assertEqual([row["num"] for row in page["listings"]], [1, 3])
                self.assertEqual([row["num"] for row in page["gifts"]], [1, 3])
                self.assertEqual(page["skipped_gifts"], 1)
                self.assertIsInstance(page["skipped_gifts"], int)
                self.assertFalse(page["has_more"])
                self.assertEqual(page["next_offset"], "")
                for gift_fact in page["gifts"]:
                    self.assertEqual(set(gift_fact), GIFT_KEYS)
                output = json.dumps(page)
                # Nothing from the skipped gift (or any gift's identity
                # fields) may leak: no secrets, and not even its slug.
                self.assertNotIn("PRIVATE_SECRET", output)
                self.assertNotIn("FixtureBloom-2", output)

    async def test_collect_sweep_aggregates_skipped_gifts(self):
        client = FakeResaleClient([
            RawPage([make_gift(1), make_burned_gift(2)], next_offset="cursor-2"),
            RawPage([make_gift(3)], next_offset=None),
        ])
        source, _ = make_source(client)
        sweep = await source.collect_sweep(GIFT_ID, page_size=2)
        self.assertEqual(sweep["skipped_gifts"], 1)
        self.assertEqual(sweep["count"], 1)
        self.assertEqual([row["num"] for row in sweep["listings"]], [1, 3])
        self.assertEqual([row["num"] for row in sweep["gifts"]], [1, 3])
        self.assertTrue(sweep["complete"])
        self.assertEqual(sweep["pages"], 2)
        self.assertNotIn("PRIVATE_SECRET", json.dumps(sweep))
        self.assertNotIn("FixtureBloom-2", json.dumps(sweep))

    async def test_all_bad_page_returns_empty_with_paging_cursor(self):
        bad_page = [make_burned_gift(1), make_multi_entry_gift(2)]
        client = FakeResaleClient([RawPage(bad_page, next_offset="cursor-2")])
        source, _ = make_source(client)
        page = await source.resale_page(GIFT_ID, "", 10)
        self.assertEqual(page["listings"], [])
        self.assertEqual(page["gifts"], [])
        self.assertEqual(page["skipped_gifts"], len(bad_page))
        self.assertTrue(page["has_more"])
        self.assertEqual(page["next_offset"], "cursor-2")
        self.assertNotIn("PRIVATE_SECRET", json.dumps(page))

    async def test_scope_violation_still_raises_protocol_error(self):
        wrong_scope = make_gift(1, gift_id=int(OTHER_GIFT_ID))
        client = FakeResaleClient([RawPage([make_gift(4), wrong_scope])])
        source, _ = make_source(client)
        with self.assertRaises(ResaleProtocolError) as raised:
            await source.resale_page(GIFT_ID, "", 10)
        self.assertNotIn("PRIVATE_SECRET", str(raised.exception))
        self.assertNotIn("FixtureBloom-1", str(raised.exception))


if __name__ == "__main__":
    unittest.main()
