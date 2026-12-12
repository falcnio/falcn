"""Telegram resale-page adapter contracts (offline fakes only).

No live Telegram auth, broker or network is used.  Fake resale clients
return synthetic Telethon-shaped gifts (real TL types, exactly like
test_telegram_adapter.py) or duck-typed page DTOs; broker mode is
exercised against a fake opener and a pre-sealed envelope fixture in a
temp directory.  Must run under the pinned venv (.venv, Telethon
1.46.0): the sanitizer verifies TL constructor ids against the schema
pin, and a drifted system Telethon would fail closed here.
"""

import asyncio
import datetime as dt
import io
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "services/tg-ingest"))

from telethon import types

from lochin_tg_ingest.resale_adapter import (
    BrokerSessionProvider,
    MemorySessionProvider,
    ResaleConfigError,
    ResaleFloodWaitError,
    ResalePageSource,
    ResaleProtocolError,
    ResaleSanitizationError,
    ResaleSourceError,
    ResaleTimeoutError,
    ResaleValidationError,
    TelethonResaleClient,
    TokenBucket,
)
from lochin_tg_ingest.adapter import Adapter, AdapterError
from lochin_tg_ingest.session_store import SessionStore

OBSERVED = "2026-12-12T00:00:00Z"
GIFT_ID = "5000000000000000001"
OTHER_GIFT_ID = "5000000000000000009"
SUBJECT = "123e4567-e89b-42d3-a456-426614174000"
SESSION = "1synthetic-session-string-value"
LONG_TOKEN = "synthetic-custody-token-for-offline-tests-0123456789"
ENVELOPE = {
    "schema_version": 1,
    "algorithm": "AES-256-GCM-RANDOM-NONCE",
    "scope": "telegram-session",
    "subject_id": SUBJECT,
    "key_ref": "123e4567-e89b-42d3-a456-426614174001",
    "ciphertext": "c2VhbGVkLWZpeHR1cmUtdmFsdWUtd2l0aC1lbm91Z2gtbGVuZ3Ro",
}
LISTING_KEYS = {
    "schema_version", "source", "provider", "observed_at",
    "gift_id", "slug", "num", "market", "currency", "price_native",
    "listed_at", "price_changed_at",
}


class FloodWaitError(Exception):
    """Duck-typed telethon flood wait (type name + seconds), as probe parses."""

    def __init__(self, seconds, message="synthetic-wait"):
        super().__init__(message)
        self.seconds = seconds


def _no_serialize():
    raise AssertionError("Whole TL serialization is forbidden")


def make_document(tag):
    document = types.Document(
        id=6000000000000000000 + tag, access_hash=777,
        file_reference=b"PRIVATE_SECRET_REFERENCE", date=dt.datetime(2026, 12, 1, tzinfo=dt.UTC),
        mime_type="application/x-tgsticker", size=100, dc_id=1, attributes=[])
    document.to_dict = _no_serialize
    return document


def make_gift(num, *, price=100, currency="STARS", gift_id=5000000000000000001,
              listed=True, prefix="FixtureBloom"):
    """Synthetic StarGiftUnique poisoned with identity-bearing fields.

    Every gift carries OriginalDetails (sender/recipient/message), owner,
    host and bidder-bearing extras as PRIVATE_SECRET sentinels.  None of
    them may ever appear in adapter output.
    """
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

    def __init__(self, items, clock=None):
        self.items = list(items)
        self.calls = []
        self.starts = []
        self.clock = clock

    async def fetch_resale_page(self, gift_id, offset, limit):
        self.calls.append((gift_id, offset, limit))
        if self.clock is not None:
            self.starts.append(self.clock.monotonic())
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


class FakeResponse(io.BytesIO):
    def __enter__(self):
        return self

    def __exit__(self, *_exc):
        self.close()


class FakeBroker:
    """Custody endpoints fake, mirroring test_tg_session_store.FakeBroker."""

    def __init__(self):
        self.requests = []

    def __call__(self, request, timeout=None):
        body = json.loads(request.data.decode())
        self.requests.append((request.full_url, body, request.headers.get("X-custody-token")))
        if request.full_url.endswith("/v1/session/project"):
            return FakeResponse(json.dumps({"session_string": SESSION}).encode())
        if request.full_url.endswith("/v1/session/protect"):
            return FakeResponse(json.dumps(ENVELOPE).encode())
        raise AssertionError(request.full_url)


class CallableFakeClient:
    """Raw telethon-callable fake: records requests, returns queued envelopes."""

    def __init__(self, envelopes):
        self.envelopes = list(envelopes)
        self.requests = []

    async def __call__(self, request):
        self.requests.append(request)
        item = self.envelopes.pop(0)
        if isinstance(item, BaseException):
            raise item
        return item


def make_source(client, clock=None, **kw):
    clock = clock or FakeClock()
    kw.setdefault("wall_now", clock.wall)
    return ResalePageSource(client=client, monotonic=clock.monotonic,
                            sleep=clock.sleep, **kw), clock


def real_envelope(gifts, next_offset=None):
    envelope = types.payments.ResaleStarGifts(
        count=len(gifts), gifts=gifts, chats=[], users=[], next_offset=next_offset)
    envelope.users = "PRIVATE_SECRET_USERS"
    envelope.chats = "PRIVATE_SECRET_CHATS"
    envelope.to_dict = _no_serialize
    return envelope


class ResalePageSourceTests(unittest.IsolatedAsyncioTestCase):
    async def test_multi_page_shape_order_and_completion(self):
        client = FakeResaleClient([
            RawPage([make_gift(2, price=250), make_gift(4, price=400)], next_offset="cursor-2"),
            RawPage([make_gift(1, price=1000000000, currency="GRAM")], next_offset=None),
        ])
        source, _clock = make_source(client)
        page1 = await source.resale_page(GIFT_ID, "", 2)
        self.assertEqual(set(page1), {"listings", "next_offset", "has_more"})
        self.assertTrue(page1["has_more"])
        self.assertEqual(page1["next_offset"], "cursor-2")
        self.assertEqual([row["num"] for row in page1["listings"]], [2, 4])  # stream order kept
        for row in page1["listings"]:
            self.assertEqual(set(row), LISTING_KEYS)
            self.assertEqual(row["observed_at"], OBSERVED)
            self.assertEqual(row["listed_at"], OBSERVED)
            self.assertEqual(row["price_changed_at"], OBSERVED)
            self.assertEqual((row["schema_version"], row["source"], row["provider"]),
                             (1, "telegram", "telegram"))
            self.assertEqual((row["gift_id"], row["market"]), (GIFT_ID, "telegram"))
        self.assertEqual(page1["listings"][0]["price_native"], "250")
        page2 = await source.resale_page(GIFT_ID, page1["next_offset"], 2)
        self.assertFalse(page2["has_more"])
        self.assertEqual(page2["next_offset"], "")
        self.assertEqual(page2["listings"][0]["currency"], "GRAM")
        self.assertEqual(page2["listings"][0]["price_native"], "1000000000")
        self.assertEqual(client.calls, [(int(GIFT_ID), "", 2), (int(GIFT_ID), "cursor-2", 2)])

    async def test_collect_sweep_complete_and_empty(self):
        client = FakeResaleClient([
            RawPage([make_gift(2), make_gift(4)], next_offset="cursor-2"),
            RawPage([make_gift(1)], next_offset=None),
        ])
        source, _ = make_source(client)
        sweep = await source.collect_sweep(GIFT_ID, page_size=2)
        self.assertEqual([row["num"] for row in sweep["listings"]], [2, 4, 1])
        self.assertTrue(sweep["complete"])
        self.assertEqual(sweep["pages"], 2)
        empty_source, _ = make_source(FakeResaleClient([RawPage([], next_offset=None)]))
        empty = await empty_source.collect_sweep(GIFT_ID, page_size=5)
        self.assertEqual(empty, {"listings": [], "complete": True, "pages": 1})

    async def test_telethon_wrapper_request_shape_and_real_envelope(self):
        raw = CallableFakeClient([real_envelope([make_gift(3, price=777)], next_offset="next-3")])
        source, _ = make_source(TelethonResaleClient(raw))
        page = await source.resale_page(GIFT_ID, "", 10)
        self.assertEqual(page["listings"][0]["slug"], "FixtureBloom-3")
        self.assertEqual(page["next_offset"], "next-3")
        request = raw.requests[0]
        self.assertEqual(type(request).__name__, "GetResaleStarGiftsRequest")
        self.assertEqual(request.gift_id, int(GIFT_ID))
        self.assertEqual(request.offset, "")
        self.assertEqual(request.limit, 10)
        self.assertEqual(request.attributes_hash, 0)
        # Default order (most recently repriced first) must not be overridden.
        self.assertIsNone(request.sort_by_price)
        self.assertIsNone(request.sort_by_num)
        self.assertNotIn("PRIVATE_SECRET", json.dumps(page))

    async def test_memory_provider_wraps_raw_callable_client(self):
        clock = FakeClock()
        raw = CallableFakeClient([real_envelope([make_gift(1)])])
        provider = MemorySessionProvider(raw)
        source = ResalePageSource(session_provider=provider, monotonic=clock.monotonic,
                                  sleep=clock.sleep, wall_now=clock.wall)
        page = await source.resale_page(GIFT_ID, "", 5)
        self.assertEqual(len(page["listings"]), 1)
        self.assertEqual(source.mode, "memory")

    async def test_sanitization_negatives_never_leak_identity_fields(self):
        client = FakeResaleClient([
            RawPage([make_gift(1, price=140000),
                     make_gift(2, listed=False),  # unlisted: produces no listing
                     make_gift(3, price=1250000000000, currency="GRAM")], next_offset=None)])
        source, _ = make_source(client)
        page = await source.resale_page(GIFT_ID, "", 10)
        # Unlisted gift contributes nothing (no fabricated price).
        self.assertEqual([row["num"] for row in page["listings"]], [1, 3])
        output = json.dumps(page)
        for secret in ("PRIVATE_SECRET", "8800001", "8800002", "8800003", "8800004",
                       "8800005", "8800006", "sender", "recipient", "message",
                       "owner", "host", "bidder", "OriginalDetails", "original_details",
                       "users", "chats"):
            with self.subTest(secret=secret):
                self.assertNotIn(secret, output)
        for row in page["listings"]:
            self.assertEqual(set(row), LISTING_KEYS)

    async def test_partial_error_mid_sweep_raises_typed_and_returns_nothing(self):
        client = FakeResaleClient([
            RawPage([make_gift(2)], next_offset="cursor-2"),
            RuntimeError("PRIVATE_SECRET_UPSTREAM"),
        ])
        source, _ = make_source(client)
        with self.assertRaises(ResaleSourceError) as raised:
            await source.collect_sweep(GIFT_ID, page_size=1)
        # Go implication: resalepoll.Sweep returns this error, the scheduler
        # task fails with no events -- a partial sweep can never imply
        # removals.  Python side mirrors it by returning no partial page.
        self.assertNotIn("PRIVATE_SECRET", str(raised.exception))
        self.assertEqual(len(client.calls), 2)
        self.assertEqual(source.bucket.failures, 1)

    async def test_flood_wait_surfaced_once_and_parked_in_full(self):
        clock = FakeClock()
        client = FakeResaleClient([FloodWaitError(30, "PRIVATE_SECRET_FLOOD"),
                                   RawPage([make_gift(1)], next_offset=None)], clock=clock)
        source, _ = make_source(client, clock=clock)
        with self.assertRaises(ResaleFloodWaitError) as raised:
            await source.resale_page(GIFT_ID, "", 5)
        self.assertEqual(raised.exception.seconds, 30)
        self.assertEqual(raised.exception.retry_after_seconds, 30)
        self.assertNotIn("PRIVATE_SECRET", str(raised.exception))
        self.assertEqual(len(client.calls), 1)  # exactly one attempt, no spin-retry
        page = await source.resale_page(GIFT_ID, "", 5)
        self.assertEqual(len(page["listings"]), 1)
        self.assertEqual(client.starts, [1000.0, 1030.0])  # full provider wait parked
        self.assertEqual(clock.sleeps, [30.0])

    async def test_flood_wait_with_invalid_seconds_is_generic_source_error(self):
        client = FakeResaleClient([FloodWaitError("PRIVATE_SECRET", "PRIVATE_SECRET")])
        source, _ = make_source(client)
        with self.assertRaises(ResaleSourceError) as raised:
            await source.resale_page(GIFT_ID, "", 5)
        self.assertNotIsInstance(raised.exception, ResaleFloodWaitError)
        self.assertNotIn("PRIVATE_SECRET", str(raised.exception))

    async def test_per_call_timeout_surfaces_typed_once(self):
        class BlockingClient:
            def __init__(self):
                self.calls = 0

            async def fetch_resale_page(self, gift_id, offset, limit):
                self.calls += 1
                await asyncio.Event().wait()

        client = BlockingClient()
        source, _ = make_source(client, call_timeout_seconds=0.05)
        with self.assertRaises(ResaleTimeoutError):
            await source.resale_page(GIFT_ID, "", 5)
        self.assertEqual(client.calls, 1)

    async def test_scope_duplicate_and_protocol_violations_fail_closed(self):
        wrong_scope = FakeResaleClient([RawPage([make_gift(1, gift_id=int(OTHER_GIFT_ID))])])
        source, _ = make_source(wrong_scope)
        with self.assertRaises(ResaleProtocolError):
            await source.resale_page(GIFT_ID, "", 5)
        duplicate = FakeResaleClient([RawPage([make_gift(1), make_gift(1)])])
        source, _ = make_source(duplicate)
        with self.assertRaises(ResaleProtocolError):
            await source.resale_page(GIFT_ID, "", 5)
        over_limit = FakeResaleClient([RawPage([make_gift(1), make_gift(2)])])
        source, _ = make_source(over_limit)
        with self.assertRaises(ResaleProtocolError):
            await source.resale_page(GIFT_ID, "", 1)
        no_progress = FakeResaleClient([RawPage([make_gift(1)], next_offset="cursor-1")])
        source, _ = make_source(no_progress)
        with self.assertRaises(ResaleProtocolError):
            await source.resale_page(GIFT_ID, "cursor-1", 5)
        empty_continuation = FakeResaleClient([RawPage([], next_offset="cursor-9")])
        source, _ = make_source(empty_continuation)
        with self.assertRaises(ResaleProtocolError):
            await source.resale_page(GIFT_ID, "", 5)

    async def test_envelope_constructor_drift_fails_closed(self):
        envelope = real_envelope([make_gift(1)])
        envelope.CONSTRUCTOR_ID = 1
        source, _ = make_source(TelethonResaleClient(CallableFakeClient([envelope])))
        with self.assertRaises(ResaleSanitizationError):
            await source.resale_page(GIFT_ID, "", 5)

    async def test_collect_sweep_page_and_item_bounds_fail_closed(self):
        source, _ = make_source(FakeResaleClient([
            RawPage([make_gift(1), make_gift(2)], next_offset="cursor-2"),
            RawPage([make_gift(3)], next_offset=None)]))
        with self.assertRaises(ResaleProtocolError):
            await source.collect_sweep(GIFT_ID, page_size=2, max_pages=1)
        source, _ = make_source(FakeResaleClient([
            RawPage([make_gift(1), make_gift(2)], next_offset=None)]))
        with self.assertRaises(ResaleProtocolError):
            await source.collect_sweep(GIFT_ID, page_size=2, max_items=1)

    async def test_aclose_delegates_and_bad_wall_clock_fails_safe(self):
        class ClosingClient:
            def __init__(self):
                self.closed = False
                self.connected = False
                self.envelopes = [real_envelope([make_gift(1)])]

            async def connect(self):
                self.connected = True

            async def __call__(self, request):
                return self.envelopes.pop(0)

            async def disconnect(self):
                self.closed = True

        raw = ClosingClient()
        source, _ = make_source(raw)
        await source.connect()
        self.assertTrue(raw.connected)
        await source.resale_page(GIFT_ID, "", 5)
        await source.aclose()
        self.assertTrue(raw.closed)
        naive = ResalePageSource(
            client=FakeResaleClient([RawPage([make_gift(1)])]),
            wall_now=lambda: dt.datetime(2026, 12, 12))
        with self.assertRaises(ResaleSourceError):
            await naive.resale_page(GIFT_ID, "", 5)

    async def test_sanitization_failure_is_typed_and_safe(self):
        gift = make_gift(1)
        gift.num = 2  # slug/num mismatch -> adapter normalize fails closed
        client = FakeResaleClient([RawPage([gift])])
        source, _ = make_source(client)
        with self.assertRaises(ResaleSanitizationError) as raised:
            await source.resale_page(GIFT_ID, "", 5)
        self.assertNotIn("PRIVATE_SECRET", str(raised.exception))

    async def test_dual_currency_gift_yields_one_stars_listing_via_source(self):
        # Live gifts carry both representations of one offer; the page must
        # surface exactly one listing (no duplicate slug+market), STARS.
        gift = make_gift(1, listed=False)
        gift.resell_amount = [types.StarsTonAmount(amount=9000000000),
                              types.StarsAmount(amount=459, nanos=0)]
        source, _ = make_source(FakeResaleClient([RawPage([gift])]))
        page = await source.resale_page(GIFT_ID, "", 5)
        self.assertEqual(len(page["listings"]), 1)
        self.assertEqual(page["listings"][0]["currency"], "STARS")
        self.assertEqual(page["listings"][0]["price_native"], "459")

    async def test_duplicate_stars_amount_fails_sanitization_via_source(self):
        gift = make_gift(1, listed=False)
        gift.resell_amount = [types.StarsAmount(amount=459, nanos=0),
                              types.StarsAmount(amount=460, nanos=0)]
        source, _ = make_source(FakeResaleClient([RawPage([gift])]))
        with self.assertRaises(ResaleSanitizationError) as raised:
            await source.resale_page(GIFT_ID, "", 5)
        self.assertNotIn("PRIVATE_SECRET", str(raised.exception))

    async def test_invalid_requests_rejected_before_any_upstream_call(self):
        client = FakeResaleClient([RawPage([make_gift(1)])])
        source, _ = make_source(client)
        for gift_id in ("", "0", "01", "-1", "abc", "9223372036854775808", 123, None, True):
            with self.subTest(gift_id=gift_id), self.assertRaises(ResaleValidationError):
                await source.resale_page(gift_id, "", 5)
        for limit in (0, 201, -1, True, "10", 1.5, None):
            with self.subTest(limit=limit), self.assertRaises(ResaleValidationError):
                await source.resale_page(GIFT_ID, "", limit)
        for offset in (None, 7, "a b", "x" * 513, "bad\ncursor"):
            with self.subTest(offset=str(offset)[:12]), self.assertRaises(ResaleValidationError):
                await source.resale_page(GIFT_ID, offset, 5)
        self.assertEqual(client.calls, [])

    async def test_pacing_bucket_spacing_with_fake_clock(self):
        clock = FakeClock()
        client = FakeResaleClient([RawPage([]) for _ in range(3)], clock=clock)
        source, _ = make_source(client, clock=clock, max_rps=1.0)
        for _ in range(3):
            await source.resale_page(GIFT_ID, "", 5)
        self.assertEqual(client.starts, [1000.0, 1001.0, 1002.0])
        self.assertEqual(clock.sleeps, [1.0, 1.0])

    async def test_shared_bucket_spaces_calls_across_sources(self):
        clock = FakeClock()
        bucket = TokenBucket(1.0, monotonic=clock.monotonic, sleep=clock.sleep)
        first_client = FakeResaleClient([RawPage([])], clock=clock)
        second_client = FakeResaleClient([RawPage([])], clock=clock)
        first = ResalePageSource(client=first_client, bucket=bucket, wall_now=clock.wall)
        second = ResalePageSource(client=second_client, bucket=bucket, wall_now=clock.wall)
        await first.resale_page(GIFT_ID, "", 5)
        await second.resale_page(GIFT_ID, "", 5)
        self.assertEqual(first_client.starts, [1000.0])
        self.assertEqual(second_client.starts, [1001.0])

    def test_bucket_caps_and_failure_parking(self):
        for bad in (0, -1, 1.5, 2, float("nan"), float("inf"), True, "1"):
            with self.subTest(max_rps=bad), self.assertRaises(ResaleConfigError):
                TokenBucket(bad)

    async def test_bucket_failure_backoff_is_exponential(self):
        clock = FakeClock()
        bucket = TokenBucket(1.0, monotonic=clock.monotonic, sleep=clock.sleep,
                             base_backoff_seconds=2.0, max_backoff_seconds=100.0)
        self.assertEqual(bucket.record_failure(), 2.0)
        await bucket.wait()
        self.assertEqual(clock.sleeps, [2.0])
        self.assertEqual(bucket.record_failure(), 4.0)
        bucket.record_success()
        self.assertEqual(bucket.failures, 0)

    def test_constructor_refuses_missing_or_duplicate_session_source(self):
        with self.assertRaises(ResaleConfigError):
            ResalePageSource(wall_now=FakeClock().wall)
        client = FakeResaleClient([])
        with self.assertRaises(ResaleConfigError):
            ResalePageSource(client=client, session_provider=MemorySessionProvider(client),
                             wall_now=FakeClock().wall)
        with self.assertRaises(ResaleConfigError):
            ResalePageSource(client=object(), wall_now=FakeClock().wall)
        with self.assertRaises(ResaleConfigError):
            ResalePageSource(client=client, call_timeout_seconds=0, monotonic=FakeClock().monotonic)
        native = ResalePageSource(client=client, wall_now=FakeClock().wall)
        self.assertEqual(native.mode, "memory")
        self.assertNotIn("PRIVATE", repr(native))

    def test_import_does_not_import_telethon(self):
        code = ("import sys; sys.path.insert(0, r'%s'); "
                "import lochin_tg_ingest.resale_adapter; "
                "assert 'telethon' not in sys.modules, sorted(sys.modules)\n"
                % str(ROOT / "services/tg-ingest"))
        env = {k: v for k, v in os.environ.items()
               if k not in ("LOCHIN_CUSTODY_TOKEN",)}
        proc = subprocess.run([sys.executable, "-c", code], capture_output=True,
                              text=True, timeout=60, cwd=str(ROOT), env=env)
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(proc.stdout, "")


class SanitizeListingDualCurrencyTests(unittest.TestCase):
    """Adapter.sanitize_listing dual-representation semantics (offline).

    Live resale gifts carry one StarsAmount and one StarsTonAmount for the
    same offer (server diagnostic 2026-12-12: e.g. 459 STARS alongside
    9_000_000_000 nanoGRAM). Exactly one wire per gift must survive, and
    a corrupt non-chosen entry must still fail closed.
    """

    def _gift_with_amounts(self, amounts):
        gift = make_gift(1, listed=False)
        gift.resell_amount = amounts
        return gift

    def test_dual_entries_prefer_stars_regardless_of_order(self):
        stars = types.StarsAmount(amount=459, nanos=0)
        ton = types.StarsTonAmount(amount=9000000000)
        for amounts in ([ton, stars], [stars, ton]):
            with self.subTest(order=[type(entry).__name__ for entry in amounts]):
                wires = Adapter().sanitize_listing(self._gift_with_amounts(amounts))
                self.assertEqual(len(wires), 1)
                self.assertEqual(wires[0]["currency"], "STARS")
                self.assertEqual(wires[0]["price_native"], "459")

    def test_only_stars_amount_yields_stars_wire(self):
        wires = Adapter().sanitize_listing(
            self._gift_with_amounts([types.StarsAmount(amount=396, nanos=0)]))
        self.assertEqual(len(wires), 1)
        self.assertEqual(wires[0]["currency"], "STARS")
        self.assertEqual(wires[0]["price_native"], "396")

    def test_only_stars_ton_amount_yields_gram_wire(self):
        wires = Adapter().sanitize_listing(
            self._gift_with_amounts([types.StarsTonAmount(amount=7770000000)]))
        self.assertEqual(len(wires), 1)
        self.assertEqual(wires[0]["currency"], "GRAM")
        self.assertEqual(wires[0]["price_native"], "7770000000")

    def test_none_and_empty_amounts_yield_no_wire(self):
        for amounts in (None, []):
            with self.subTest(amounts=amounts):
                self.assertEqual(
                    Adapter().sanitize_listing(self._gift_with_amounts(amounts)), [])

    def test_duplicate_same_type_entries_fail_closed(self):
        duplicates = [
            [types.StarsAmount(amount=459, nanos=0), types.StarsAmount(amount=460, nanos=0)],
            [types.StarsTonAmount(amount=9000000000), types.StarsTonAmount(amount=9000000001)],
        ]
        for amounts in duplicates:
            with self.subTest(types=[type(entry).__name__ for entry in amounts]):
                with self.assertRaises(AdapterError):
                    Adapter().sanitize_listing(self._gift_with_amounts(amounts))

    def test_unknown_entry_type_alongside_valid_fails_closed(self):
        class UnknownAmount:
            CONSTRUCTOR_ID = 0
            amount = 1

        gift = self._gift_with_amounts(
            [types.StarsAmount(amount=459, nanos=0), UnknownAmount()])
        with self.assertRaises(AdapterError):
            Adapter().sanitize_listing(gift)

    def test_corrupt_non_chosen_entry_fails_closed(self):
        # Validation-before-preference: the StarsTonAmount would not be
        # chosen (StarsAmount wins the dual), but its wrong constructor id
        # must still fail the whole gift closed.
        ton = types.StarsTonAmount(amount=9000000000)
        ton.CONSTRUCTOR_ID = 1
        gift = self._gift_with_amounts(
            [types.StarsAmount(amount=459, nanos=0), ton])
        with self.assertRaises(AdapterError):
            Adapter().sanitize_listing(gift)


class BrokerModeTests(unittest.IsolatedAsyncioTestCase):
    def _provider(self, folder, store, factory):
        envelope = Path(folder) / "session-envelope.json"
        envelope.write_text(json.dumps(ENVELOPE))
        before = sorted(p.name for p in Path(folder).iterdir())
        provider = BrokerSessionProvider(store=store, envelope_path=envelope,
                                         client_factory=factory)
        return provider, before

    async def test_broker_mode_projects_session_into_memory_only(self):
        broker = FakeBroker()
        store = SessionStore("http://127.0.0.1:8091", SUBJECT, token=LONG_TOKEN, opener=broker)
        captured = {}
        raw = CallableFakeClient([real_envelope([make_gift(5, price=500)])])

        def factory(session_string, api_id, api_hash):
            captured["session_string"] = session_string
            captured["api"] = (api_id, api_hash)
            return raw

        with tempfile.TemporaryDirectory() as folder:
            provider, before = self._provider(folder, store, factory)
            clock = FakeClock()
            source = ResalePageSource(session_provider=provider, monotonic=clock.monotonic,
                                      sleep=clock.sleep, wall_now=clock.wall)
            self.assertEqual(source.mode, "broker")
            self.assertEqual(captured, {})  # nothing projected at construction
            page = await source.resale_page(GIFT_ID, "", 5)
            self.assertEqual(page["listings"][0]["price_native"], "500")
            self.assertEqual(captured["session_string"], SESSION)
            output = json.dumps(page) + repr(provider) + repr(source)
            self.assertNotIn(SESSION, output)
            self.assertNotIn(LONG_TOKEN, output)
            self.assertEqual(broker.requests[0][2], LONG_TOKEN)
            # Broker mode read the pre-sealed envelope; it wrote nothing.
            self.assertEqual(sorted(p.name for p in Path(folder).iterdir()), before)
            # Second page reuses the cached client (no re-projection).
            raw.envelopes.append(real_envelope([]))
            await source.resale_page(GIFT_ID, "", 5)
            projects = [r for r in broker.requests if r[0].endswith("/v1/session/project")]
            self.assertEqual(len(projects), 1)

    async def test_broker_token_from_env_and_external_file(self):
        with tempfile.TemporaryDirectory() as folder:
            envelope = Path(folder) / "envelope.json"
            envelope.write_text(json.dumps(ENVELOPE))
            token_file = Path(folder) / "custody-token.txt"
            token_file.write_text(LONG_TOKEN + "\n")

            def factory(session_string, api_id, api_hash):
                return FakeResaleClient([RawPage([make_gift(1)])])

            with mock.patch.dict(os.environ, {"LOCHIN_CUSTODY_TOKEN": LONG_TOKEN}):
                env_provider = BrokerSessionProvider(
                    base_url="http://127.0.0.1:8091", subject_id=SUBJECT,
                    envelope_path=envelope, opener=FakeBroker(), client_factory=factory)
                clock = FakeClock()
                source = ResalePageSource(session_provider=env_provider,
                                          monotonic=clock.monotonic, sleep=clock.sleep,
                                          wall_now=clock.wall)
                page = await source.resale_page(GIFT_ID, "", 5)
                self.assertEqual(len(page["listings"]), 1)
            file_provider = BrokerSessionProvider(
                base_url="http://127.0.0.1:8091", subject_id=SUBJECT,
                token_env=None, token_file=token_file,
                envelope_path=envelope, opener=FakeBroker(), client_factory=factory)
            clock = FakeClock()
            source = ResalePageSource(session_provider=file_provider,
                                      monotonic=clock.monotonic, sleep=clock.sleep,
                                      wall_now=clock.wall)
            page = await source.resale_page(GIFT_ID, "", 5)
            self.assertEqual(len(page["listings"]), 1)

    def test_broker_mode_refuses_missing_short_or_misplaced_token(self):
        opener_calls = []

        def spy_opener(request, timeout=None):
            opener_calls.append(request)
            raise AssertionError("broker must not be contacted")

        env = {k: v for k, v in os.environ.items() if k != "LOCHIN_CUSTODY_TOKEN"}
        with mock.patch.dict(os.environ, env, clear=True):
            cases = [
                {},  # no token anywhere
                {"token": ""},
                {"token": "short-token"},
                {"token": "has space in a long-enough synthetic token value"},
                {"token": LONG_TOKEN, "base_url": "http://203.0.113.9:8091"},
                {"token": LONG_TOKEN, "base_url": "https://127.0.0.1:8091"},
                {"token": None, "token_file": ROOT / "custody-token-inside-repo.txt"},
            ]
            for extra in cases:
                with self.subTest(extra={k: str(v)[:20] for k, v in extra.items()}):
                    kwargs = {"base_url": "http://127.0.0.1:8091", "subject_id": SUBJECT,
                              "envelope_path": "unused-envelope.json", "opener": spy_opener,
                              "client_factory": lambda *_a: None}
                    kwargs.update(extra)
                    with self.assertRaises(ResaleConfigError) as raised:
                        BrokerSessionProvider(**kwargs)
                    self.assertNotIn(LONG_TOKEN, str(raised.exception))
                    self.assertNotIn("short-token", str(raised.exception))
        self.assertEqual(opener_calls, [])
        # Missing envelope path and missing API credentials (default factory) refuse too.
        with self.assertRaises(ResaleConfigError):
            BrokerSessionProvider(base_url="http://127.0.0.1:8091", subject_id=SUBJECT,
                                  token=LONG_TOKEN, opener=FakeBroker())
        with self.assertRaises(ResaleConfigError):
            BrokerSessionProvider(base_url="http://127.0.0.1:8091", subject_id=SUBJECT,
                                  token=LONG_TOKEN, envelope_path="unused.json",
                                  opener=FakeBroker())

    def test_broker_provider_repr_leaks_no_secret(self):
        with tempfile.TemporaryDirectory() as folder:
            envelope = Path(folder) / "envelope.json"
            envelope.write_text(json.dumps(ENVELOPE))
            provider = BrokerSessionProvider(
                base_url="http://127.0.0.1:8091", subject_id=SUBJECT, token=LONG_TOKEN,
                token_env=None, envelope_path=envelope, opener=FakeBroker(),
                client_factory=lambda *_a: None)
            self.assertNotIn(LONG_TOKEN, repr(provider))
            self.assertNotIn(SESSION, repr(provider))


if __name__ == "__main__":
    unittest.main()
