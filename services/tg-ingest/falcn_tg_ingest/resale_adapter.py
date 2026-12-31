"""Production-shape Telegram resale-page adapter (plan 6.2.2/6.2.3).

This module is the Python side of the paged source the Go scheduler
consumes through ``libs/resalepoll.Source``::

    Go:  ResalePage(ctx, giftID, offset, limit) -> Page{Listings, NextOffset, HasMore}
    Python (here): resale_page(gift_id, offset, limit) ->
        {"listings": [...], "gifts": [...], "skipped_gifts": int,
         "next_offset": str, "has_more": bool}

Each listing is exactly the ``sources.Listing`` JSON shape carried by
``services/scheduler/telegram_replay.go`` and its testdata
(``services/scheduler/testdata/telegram-listings.json``) -- the closed
field set ``LISTING_KEYS`` below, produced by reusing
``adapter.Adapter.sanitize_listing`` + ``normalize_listing``.  The Go
decoder uses ``DisallowUnknownFields``; any extra field (or any
sender/recipient/message/owner/host/bidder field) would fail closed
there, so this adapter fails closed here first: nothing outside
``gifts``/``next_offset`` of the upstream envelope is ever traversed,
and ``OriginalDetails`` attributes are skipped by the existing
sanitizer without inspecting their values.

Per-gift isolation on pages (``_page_from_raw``): a gift whose
``sanitize_gift``/``normalize_gift``/``sanitize_listing``/
``normalize_listing`` raises (``AdapterError`` or any other exception
from those calls) is skipped and counted in ``skipped_gifts`` -- a
count only, never the failed gift's slug or payload, and nothing is
logged -- so one malformed gift (burned flag, multi-entry
``resell_amount``, fractional Stars, ...) cannot block its whole
page/backfill shard.  An all-gifts-failed page still returns with
empty listings/gifts and the upstream paging cursor.  Scope/protocol
violations after successful normalization (wrong ``gift_id``,
duplicate slug/listing in the page, normalized shape mismatch)
remain hard ``ResaleProtocolError``.  ``gift_detail`` stays
fail-closed with no skipping.

Session discipline (plan 6.2.2, one account / one session):

- Default, sanctioned probe pattern: an in-memory Telethon client is
  injected by the caller (``client=`` or ``MemorySessionProvider``).
  No session is created, connected or persisted by this module in
  that mode.
- Broker mode (``BrokerSessionProvider``): the session string is
  projected in memory from the hardened envelope store
  (``session_store.EncryptedSessionFile.load`` over the loopback
  custody broker, mandatory token of at least 32 chars mirroring
  ``services/custody/cmd/broker``) and handed to an injected client
  factory.  The envelope file is read-only here; this module never
  writes a session string (or a token) to disk or logs either value.
  Sealing a session into the envelope store stays the operator's
  provisioning step via ``EncryptedSessionFile.save``.

Importing this module does no work: no Telethon import, no pin read,
no environment read, no network.  All of that happens behind explicit
construction / first use.  Live calls go exclusively through the
injected client interface (``fetch_resale_page``), so unit tests run
fully offline against fakes.

Pacing: one shared token bucket per source (injectable to share),
default 1 request/s with a hard cap of 1 rps (the plan 6.2.2
single-account budget; higher rates need separate evidence and a
constant change, not a config value).  One upstream call is ever in
flight.  A provider flood wait is surfaced exactly once as
``ResaleFloodWaitError`` carrying the provider seconds, and parks the
bucket for the full wait; nothing here retries inside a page fetch.
The Go scheduler applies its own limiter/backoff on top when it
consumes these pages, so error pages must be treated there as a
failed task with no events and no removals (``resalepoll.Sweep``
returns the error; partial sweeps never emit ``listing.removed``).
"""

import asyncio
import datetime as dt
import logging
import math
import os
import re
import time
from pathlib import Path

from .adapter import Adapter, AdapterError
from .session_store import EncryptedSessionFile, SessionStore, SessionStoreError

# --- Go contract constants (libs/sources, services/scheduler) -------------

#: libs/sources MaxPageSize: a page request may never exceed this.
MAX_PAGE_SIZE = 200
#: services/scheduler Config.PageSize default.
DEFAULT_PAGE_SIZE = 100
#: services/scheduler Config.MaxPagesPerSweep default.
DEFAULT_MAX_PAGES_PER_SWEEP = 20
#: scheduler default MaxItemsPerSweep = PageSize * MaxPagesPerSweep.
DEFAULT_MAX_ITEMS_PER_SWEEP = DEFAULT_PAGE_SIZE * DEFAULT_MAX_PAGES_PER_SWEEP
#: services/scheduler Config.CallTimeout default (20s per fetch).
DEFAULT_CALL_TIMEOUT_SECONDS = 20.0
#: Plan 6.2.2 current budget: one shared start-rate cap of 1 rps.
DEFAULT_MAX_RPS = 1.0
#: Hard cap: adapter refuses any configured rate above the single-account
#: budget.  Raising this requires new rate evidence, not configuration.
HARD_MAX_RPS = 1.0

#: The exact closed listing field set of sources.Listing JSON as carried
#: by telegram_replay.go / testdata/telegram-listings.json.
LISTING_KEYS = frozenset({
    "schema_version", "source", "provider", "observed_at",
    "gift_id", "slug", "num", "market", "currency", "price_native",
    "currency_2", "price_native_2",
    "listed_at", "price_changed_at",
})

#: The exact closed gift field set of sources.Gift JSON (adapter
#: normalize_gift output), carried alongside listings in pages/details
#: for the backfill bundle (ADR 0042): a resale/detail observation is a
#: complete gift object upstream, and discarding its attributes/custody/
#: supply facts is what forced the minted-before-listing recovery hacks.
GIFT_KEYS = frozenset({
    "schema_version", "source", "provider", "observed_at",
    "gift_id", "slug", "num", "nft_address", "attributes",
    "crafted", "burned", "custody", "issued", "total",
})

#: Custody broker minimum (services/custody/cmd/broker tokenDigest).
MIN_CUSTODY_TOKEN_CHARS = 32
MAX_CUSTODY_TOKEN_CHARS = 512
DEFAULT_CUSTODY_TOKEN_ENV = "LOCHIN_CUSTODY_TOKEN"
_MAX_OFFSET_CHARS = 512
_GIFT_ID = re.compile(r"[1-9][0-9]{0,18}")
_API_HASH = re.compile(r"[0-9a-f]{32}")
# Mirror ops/probe_sources WAIT_ERRORS: these Telegram errors carry a
# provider-mandated wait in their ``seconds`` attribute.
_FLOOD_ERROR_NAMES = frozenset({
    "FloodWaitError", "FloodPremiumWaitError",
    "FloodTestPhoneWaitError", "SlowModeWaitError",
})


# --- Typed errors (static messages; upstream text is never echoed) --------


class ResaleAdapterError(ValueError):
    """Base for adapter failures. Messages never carry secret material."""


class ResaleConfigError(ResaleAdapterError):
    """Refused configuration (session mode, token, bounds, pacing cap)."""


class ResaleValidationError(ResaleAdapterError):
    """Invalid page request (gift_id / offset / limit / sweep bounds)."""


class ResaleProtocolError(ResaleAdapterError):
    """Upstream page violated the paging/scope protocol; fail closed."""


class ResaleSanitizationError(ResaleAdapterError):
    """Upstream gift failed the closed allow-list sanitizer; fail closed."""


class ResaleSourceError(ResaleAdapterError):
    """Generic upstream failure (single attempt, no retry, no echo)."""


class ResaleTimeoutError(ResaleSourceError):
    """The per-call timeout expired; the attempt was abandoned."""


class ResaleSlugInvalidError(ResaleSourceError):
    """Upstream answered STARGIFT_SLUG_INVALID for a probed slug.

    This is a first-class backfill outcome (plan 6.9 absent-attempt
    schedule), not a transport failure: the number may be unissued yet,
    burned-side hidden, or not yet visible. Bucket parking does not
    apply beyond normal pacing.
    """

    def __init__(self):
        super().__init__("Telegram slug invalid; number not yet observable")


class ResaleFloodWaitError(ResaleSourceError):
    """Provider flood wait, surfaced once with its full wait in seconds."""

    def __init__(self, seconds):
        self.seconds = int(seconds)
        super().__init__(
            "Telegram flood wait; retry after the provider wait (seconds=%d)" % self.seconds)

    @property
    def retry_after_seconds(self):
        return self.seconds


# --- Validation helpers ----------------------------------------------------


def _valid_gift_id(value):
    if not isinstance(value, str) or _GIFT_ID.fullmatch(value) is None:
        raise ResaleValidationError("gift_id must be a canonical positive decimal string")
    number = int(value)
    if number > (1 << 63) - 1 or str(number) != value:
        raise ResaleValidationError("gift_id must be a canonical positive decimal string")
    return value


def _valid_limit(value):
    if type(value) is not int or not 1 <= value <= MAX_PAGE_SIZE:
        raise ResaleValidationError("limit must be an integer between 1 and the page-size cap")
    return value


def _valid_offset(value):
    if (not isinstance(value, str) or len(value) > _MAX_OFFSET_CHARS
            or any(c.isspace() or ord(c) < 0x20 or ord(c) == 0x7f for c in value)):
        raise ResaleValidationError("offset must be an opaque string cursor")
    return value


def _valid_positive_int(value, what):
    if type(value) is not int or value < 1:
        raise ResaleValidationError("%s must be a positive integer" % what)
    return value


def _finite_number(value):
    return type(value) in (int, float) and math.isfinite(float(value))


def _valid_custody_token(value):
    if (not isinstance(value, str)
            or not MIN_CUSTODY_TOKEN_CHARS <= len(value) <= MAX_CUSTODY_TOKEN_CHARS
            or any(c.isspace() or ord(c) < 0x20 or ord(c) == 0x7f for c in value)):
        raise ResaleConfigError(
            "custody token is missing or too weak; broker mode refused")
    return value


def _resolve_custody_token(token, token_env, token_file):
    """Explicit token > environment > external file; any present-but-invalid
    source fails loud instead of silently falling through to a weaker one."""
    if token is not None:
        return _valid_custody_token(token)
    if token_env is not None:
        if not isinstance(token_env, str) or not token_env or any(c.isspace() for c in token_env):
            raise ResaleConfigError("custody token environment name is invalid")
        value = os.environ.get(token_env)
        if value:
            return _valid_custody_token(value)
    if token_file is not None:
        path = Path(token_file)
        try:
            resolved = path.resolve()
        except (OSError, RuntimeError):
            raise ResaleConfigError("custody token file is unavailable") from None
        # Secrets never live inside the source checkout (cf. probe rules).
        if resolved.is_relative_to(Path(__file__).resolve().parents[3]):
            raise ResaleConfigError("custody token file must live outside the source checkout")
        try:
            raw = resolved.read_bytes()
        except OSError:
            raise ResaleConfigError("custody token file is unavailable") from None
        if len(raw) > MAX_CUSTODY_TOKEN_CHARS + 2:
            raise ResaleConfigError(
                "custody token is missing or too weak; broker mode refused")
        try:
            text = raw.decode("utf-8")
        except UnicodeDecodeError:
            raise ResaleConfigError(
                "custody token is missing or too weak; broker mode refused") from None
        # Tolerate only the trailing newline a text file conventionally ends
        # with; surrounding whitespace otherwise stays invalid (broker rule).
        return _valid_custody_token(text.rstrip("\r\n"))
    return None


def _valid_api_credentials(api_id, api_hash):
    ok_id = (type(api_id) is int and 1 <= api_id <= 9_999_999_999) or \
        (isinstance(api_id, str) and re.fullmatch(r"[1-9][0-9]{0,9}", api_id) is not None)
    if not ok_id or not isinstance(api_hash, str) or _API_HASH.fullmatch(api_hash) is None:
        raise ResaleConfigError("Telegram application credentials are unavailable or malformed")
    return int(api_id), api_hash


def _is_slug_invalid(error):
    """Duck-typed STARGIFT_SLUG_INVALID detection by exception type name.

    Telethon's generated error class name embeds the RPC error; the
    upstream message is never read or echoed.
    """
    return "sluginvalid" in type(error).__name__.lower().replace("_", "")


_SLUG_RE = re.compile(r"[A-Za-z][A-Za-z0-9]*-[1-9][0-9]*")


def _valid_slug(value):
    if (not isinstance(value, str) or len(value) > 256
            or _SLUG_RE.fullmatch(value) is None):
        raise ResaleValidationError("slug must be a canonical gift slug")
    return value


def _flood_wait_seconds(error):
    """Provider wait seconds for known flood-wait error types, else None.

    Mirrors ops/probe_sources.telegram_wait_seconds.  Duck-typed by type
    name so no Telethon import is needed (and fakes parse identically).
    """
    if type(error).__name__ not in _FLOOD_ERROR_NAMES:
        return None
    seconds = getattr(error, "seconds", None)
    if type(seconds) is int and 0 <= seconds <= 2147483647:
        return seconds
    return None


def _wrap_client(client):
    """Normalize an injected client to the fetch_resale_page protocol."""
    if client is None:
        raise ResaleConfigError("a Telegram resale client is required")
    if (callable(getattr(client, "fetch_resale_page", None))
            or callable(getattr(client, "fetch_gift_detail", None))
            or callable(getattr(client, "fetch_catalog", None))):
        return client
    if callable(client):
        return TelethonResaleClient(client)
    raise ResaleConfigError("injected Telegram client does not expose a resale page call")


# --- Pacing: shared token bucket (start-rate spacing, Go Limiter analogue) -


class TokenBucket:
    """Start-slot spacing at ``max_rps`` with failure/flood parking.

    Mirrors services/scheduler/limiter.go semantics: successive starts
    are spaced ``1/max_rps`` apart (no burst), a failure parks later
    starts with exponential backoff, and a flood wait parks for the
    full provider wait when that is longer.  ``monotonic``/``sleep``
    are injectable so tests drive a fake clock; production defaults
    are ``time.monotonic`` / ``asyncio.sleep``.
    """

    def __init__(self, max_rps=DEFAULT_MAX_RPS, *, monotonic=None, sleep=None,
                 hard_max_rps=HARD_MAX_RPS, base_backoff_seconds=1.0,
                 max_backoff_seconds=300.0):
        if not _finite_number(max_rps) or not 0 < float(max_rps) <= float(hard_max_rps):
            raise ResaleConfigError(
                "max_rps must be positive and within the single-account hard cap")
        if not _finite_number(base_backoff_seconds) or float(base_backoff_seconds) <= 0:
            raise ResaleConfigError("base backoff must be a positive number of seconds")
        if (not _finite_number(max_backoff_seconds)
                or float(max_backoff_seconds) < float(base_backoff_seconds)):
            raise ResaleConfigError("max backoff must be at least the base backoff")
        if monotonic is not None and not callable(monotonic):
            raise ResaleConfigError("monotonic clock must be callable")
        if sleep is not None and not callable(sleep):
            raise ResaleConfigError("sleep must be callable")
        self.max_rps = float(max_rps)
        self._interval = 1.0 / self.max_rps
        self._monotonic = monotonic if monotonic is not None else time.monotonic
        self._sleep = sleep if sleep is not None else asyncio.sleep
        self._base_backoff = float(base_backoff_seconds)
        self._max_backoff = float(max_backoff_seconds)
        self._lock = asyncio.Lock()
        self._next_start = None
        self._parked_until = None
        self._failures = 0

    async def wait(self):
        """Reserve the next start slot and sleep until it (if in future)."""
        async with self._lock:
            now = float(self._monotonic())
            start = now
            if self._next_start is not None and self._next_start > start:
                start = self._next_start
            if self._parked_until is not None and self._parked_until > start:
                start = self._parked_until
            self._next_start = start + self._interval
            delay = start - now
        if delay > 0:
            await self._sleep(delay)

    def park_for(self, seconds):
        if not _finite_number(seconds) or float(seconds) < 0:
            raise ResaleConfigError("park duration must be a non-negative number of seconds")
        until = float(self._monotonic()) + float(seconds)
        if self._parked_until is None or until > self._parked_until:
            self._parked_until = until
        return float(seconds)

    def record_success(self):
        self._failures = 0

    def record_failure(self, retry_after_seconds=None):
        """Park later starts (exponential, capped) or the full provider wait."""
        self._failures += 1
        expo = min(self._failures - 1, 30)
        park = min(self._base_backoff * (2.0 ** expo), self._max_backoff)
        if retry_after_seconds is not None:
            if not _finite_number(retry_after_seconds) or float(retry_after_seconds) < 0:
                raise ResaleConfigError("retry-after must be a non-negative number of seconds")
            park = max(park, float(retry_after_seconds))
        self.park_for(park)
        return park

    @property
    def failures(self):
        return self._failures

    def __repr__(self):
        return "TokenBucket(max_rps=%r)" % (self.max_rps,)


# --- Client interface -------------------------------------------------------


class TelethonResaleClient:
    """Adapts a raw Telethon client callable to ``fetch_resale_page``.

    The request is built lazily inside the call (Telethon is imported
    only then, never at import/construction), uses the default order
    (most recently repriced first -- ``resalepoll`` depends on it, so
    no sort flags are set) and ``attributes_hash=0`` (this adapter does
    not consume the attribute catalog).  No retry happens here: one
    call, one attempt; the owning Telethon client is expected to have
    been built with ``request_retries=0`` and
    ``flood_sleep_threshold=0`` (see the default factory below) so a
    flood wait surfaces instead of being slept through hiddenly.
    """

    def __init__(self, client):
        if client is None or not callable(client):
            raise ResaleConfigError("a callable Telethon client is required")
        self._client = client

    # Opt-in capability flag: ResalePageSource passes sort_by_price only
    # to clients advertising it (duck-typed fakes keep the 3-arg call).
    supports_sort_by_price = True

    async def fetch_resale_page(self, gift_id, offset, limit, sort_by_price=False, *, filters=None):
        from telethon import functions, types

        attributes = None
        if filters:
            attributes = [
                *(types.StarGiftAttributeIdModel(int(value)) for value in filters.get("model", [])),
                *(types.StarGiftAttributeIdPattern(int(value)) for value in filters.get("pattern", [])),
                *(types.StarGiftAttributeIdBackdrop(int(value)) for value in filters.get("backdrop", [])),
            ]

        # sort_by_num: full reads walk in num order so price changes
        # cannot shift the page window mid-sweep (owner direction
        # 2026-12-13). sort_by_price (floor pass): Telegram sorts by
        # price ascending (official method docs, verified 2026-12-13);
        # the two are mutually exclusive. The Go resalepoll early-stop
        # path consumes replay/fixture pages, not this client, so its
        # repriced-first assumption is unaffected.
        request = functions.payments.GetResaleStarGiftsRequest(
            gift_id=int(gift_id), offset=offset, limit=limit,
            attributes_hash=0 if filters is None else None, attributes=attributes,
            sort_by_price=True if sort_by_price else None,
            sort_by_num=None if sort_by_price else True)
        return await self._client(request)

    async def fetch_gift_detail(self, slug):
        """One getUniqueStarGift call (plan 6.9 gap probing)."""
        from telethon import functions

        request = functions.payments.GetUniqueStarGiftRequest(slug=slug)
        return await self._client(request)

    async def fetch_collectible_info(self, kind, value):
        """One fragment.getCollectibleInfo call (plan 6.6)."""
        from telethon import functions, types

        item = (types.InputCollectibleUsername(username=value) if kind == "username"
                else types.InputCollectiblePhone(phone=value))
        return await self._client(functions.fragment.GetCollectibleInfoRequest(collectible=item))

    async def fetch_catalog(self):
        """One unconditional getStarGifts call (hash=0: full catalog)."""
        from telethon import functions

        request = functions.payments.GetStarGiftsRequest(hash=0)
        return await self._client(request)

    async def fetch_upgrade_attributes(self, gift_id):
        """One getStarGiftUpgradeAttributes call (catalog art, no owners)."""
        from telethon import functions

        return await self._client(functions.payments.GetStarGiftUpgradeAttributesRequest(gift_id=int(gift_id)))

    async def download(self, document, thumb=None):
        """One sticker file, or one of its thumbnails, into memory."""
        return await asyncio.wait_for(self._client.download_media(document, file=bytes, thumb=thumb), 60)

    async def connect(self):
        """Connect the wrapped client (no login/auth attempt is made here)."""
        connect = getattr(self._client, "connect", None)
        if not callable(connect):
            raise ResaleConfigError("wrapped Telethon client does not expose connect()")
        result = connect()
        if asyncio.iscoroutine(result):
            await result

    async def disconnect(self):
        disconnect = getattr(self._client, "disconnect", None)
        if callable(disconnect):
            result = disconnect()
            if asyncio.iscoroutine(result):
                await result

    def __repr__(self):
        return "TelethonResaleClient(mode='telethon-callable')"


# --- Session providers ------------------------------------------------------


class MemorySessionProvider:
    """Memory-only default: wrap a caller-owned in-memory client.

    Sanctioned probe pattern (ops/probe_sources.py): the caller built
    the client on a ``MemorySession`` (or a StringSession held only in
    memory); this provider stores nothing, connects nothing and
    persists nothing.  The caller owns the client lifecycle.
    """

    mode = "memory"

    def __init__(self, client):
        self._client = _wrap_client(client)

    def get_client(self):
        return self._client

    def __repr__(self):
        return "MemorySessionProvider(mode='memory')"


def _default_client_factory(session_string, api_id, api_hash):
    """Build a Telethon client on an in-memory StringSession (no connect).

    Mirrors the probe hardening: no updates, no retries, no automatic
    reconnect, and ``flood_sleep_threshold=0`` so flood waits raise
    (they are surfaced typed by the source, never slept through here).
    The session string exists only as a local handed to StringSession.
    """
    api_id, api_hash = _valid_api_credentials(api_id, api_hash)
    if (not isinstance(session_string, str) or not session_string
            or len(session_string) > 1024
            or any(c.isspace() or ord(c) < 0x20 or ord(c) == 0x7f for c in session_string)):
        raise ResaleConfigError("broker-projected Telegram session is unavailable")
    from telethon import TelegramClient
    from telethon.sessions import StringSession

    logger = logging.getLogger("lochin.tg_ingest.resale")
    logger.handlers = [logging.NullHandler()]
    logger.propagate = False
    session = StringSession(session_string)
    try:
        session.save_entities = False
    except Exception:
        pass
    return TelegramClient(
        session, api_id, api_hash,
        receive_updates=False, request_retries=0, connection_retries=0,
        auto_reconnect=False, flood_sleep_threshold=0, timeout=15,
        base_logger=logger)


class BrokerSessionProvider:
    """Broker-backed session: project from the custody envelope, in memory.

    Construction validates everything fail-loud (loopback broker URL
    and subject via ``SessionStore``, mandatory >=32-char custody
    token from argument/environment/external file, envelope path,
    API credentials when using the default factory) but performs no
    broker call.  The first ``get_client()`` projects the session
    string from the envelope store over the loopback broker into
    memory, hands it to the client factory, and caches only the
    resulting client -- never the session string, never to disk.

    ``store=`` injection (tests, or a caller that already built the
    hardened ``SessionStore``) replaces URL/subject/token resolution;
    an explicitly passed token is still validated if supplied.
    """

    mode = "broker"

    def __init__(self, *, base_url=None, subject_id=None, token=None,
                 token_env=DEFAULT_CUSTODY_TOKEN_ENV, token_file=None,
                 envelope_path=None, store=None, opener=None,
                 broker_timeout=10, api_id=None, api_hash=None,
                 client_factory=None):
        if envelope_path is None:
            raise ResaleConfigError("broker mode requires an envelope-store path")
        if not _finite_number(broker_timeout) or float(broker_timeout) <= 0:
            raise ResaleConfigError("broker timeout must be a positive number of seconds")
        if store is None:
            resolved = _resolve_custody_token(token, token_env, token_file)
            if resolved is None:
                raise ResaleConfigError(
                    "custody token is missing or too weak; broker mode refused")
            try:
                store = SessionStore(base_url, subject_id, token=resolved,
                                     timeout=float(broker_timeout), opener=opener)
            except SessionStoreError:
                raise ResaleConfigError(
                    "custody broker binding is unavailable; broker mode refused") from None
        else:
            if token is not None:
                _valid_custody_token(token)
            if base_url is not None and getattr(store, "base_url", None) is not None \
                    and str(base_url).rstrip("/") != store.base_url:
                raise ResaleConfigError("broker base URL does not match the injected store")
            if subject_id is not None and getattr(store, "subject_id", None) is not None \
                    and subject_id != store.subject_id:
                raise ResaleConfigError("broker subject does not match the injected store")
        if client_factory is None:
            _valid_api_credentials(api_id, api_hash)
        elif not callable(client_factory):
            raise ResaleConfigError("broker client factory must be callable")
        self._store = store
        self._envelope_file = EncryptedSessionFile(store, Path(envelope_path))
        self._api_id = api_id
        self._api_hash = api_hash
        self._client_factory = client_factory
        self._client = None

    def get_client(self):
        if self._client is not None:
            return self._client
        try:
            session_string = self._envelope_file.load()
        except SessionStoreError:
            raise ResaleConfigError(
                "broker-backed Telegram session is unavailable") from None
        try:
            factory = self._client_factory or _default_client_factory
            raw_client = factory(session_string, self._api_id, self._api_hash)
        except ResaleConfigError:
            raise
        except Exception:
            raise ResaleConfigError(
                "broker-backed Telegram client could not be constructed") from None
        finally:
            session_string = None
        self._client = _wrap_client(raw_client)
        return self._client

    def __repr__(self):
        return "BrokerSessionProvider(mode='broker')"


# --- The paged source -------------------------------------------------------


def _raw_field(obj, name):
    try:
        return getattr(obj, name)
    except Exception:
        raise ResaleProtocolError("upstream resale page is missing a required field") from None


class ResalePageSource:
    """Telegram resale pages in the exact shape ``resalepoll.Source`` expects.

    Exactly one session source must be supplied: ``client=`` (memory,
    default) or ``session_provider=`` (memory wrapper or broker).
    Construction validates configuration and builds the sanitizer and
    pacing bucket; it performs no network call, no broker project and
    no Telegram auth.  Broker session material is projected lazily on
    first use and then only the constructed client is retained.
    """

    def __init__(self, *, client=None, session_provider=None, adapter=None,
                 bucket=None, max_rps=DEFAULT_MAX_RPS,
                 call_timeout_seconds=DEFAULT_CALL_TIMEOUT_SECONDS,
                 monotonic=None, sleep=None, wall_now=None):
        if (client is None) == (session_provider is None):
            raise ResaleConfigError("supply exactly one of client or session_provider")
        if session_provider is not None:
            if not callable(getattr(session_provider, "get_client", None)):
                raise ResaleConfigError("session_provider must expose get_client()")
            self._provider = session_provider
            self._client = None
        else:
            self._provider = MemorySessionProvider(client)
            self._client = self._provider.get_client()
        if adapter is None:
            adapter = Adapter()
        elif not (callable(getattr(adapter, "sanitize_listing", None))
                  and callable(getattr(adapter, "normalize_listing", None))):
            raise ResaleConfigError("adapter must expose sanitize_listing/normalize_listing")
        self._adapter = adapter
        if bucket is not None:
            if not (callable(getattr(bucket, "wait", None))
                    and callable(getattr(bucket, "record_success", None))
                    and callable(getattr(bucket, "record_failure", None))):
                raise ResaleConfigError("bucket must expose wait/record_success/record_failure")
            self._bucket = bucket
        else:
            self._bucket = TokenBucket(max_rps, monotonic=monotonic, sleep=sleep)
        if not _finite_number(call_timeout_seconds) or float(call_timeout_seconds) <= 0:
            raise ResaleConfigError("call timeout must be a positive number of seconds")
        if wall_now is not None and not callable(wall_now):
            raise ResaleConfigError("wall_now must be callable")
        self._call_timeout = float(call_timeout_seconds)
        self._wall_now = wall_now if wall_now is not None else (lambda: dt.datetime.now(dt.UTC))
        self._inflight = asyncio.Lock()

    @property
    def mode(self):
        return getattr(self._provider, "mode", "memory")

    @property
    def bucket(self):
        return self._bucket

    def _resolve_client(self):
        if self._client is None:
            self._client = _wrap_client(self._provider.get_client())
        return self._client

    async def connect(self):
        """Connect the resolved client once, before the first page.

        A raw Telethon callable does not auto-connect on request, so
        broker-mode integrations call this explicitly.  Injected
        protocol clients without ``connect`` are assumed already
        usable and this is a no-op for them.  No login or authorization
        attempt is made: the session must already be authorized
        (memory probe flow, or the broker-sealed envelope).
        """
        client = self._resolve_client()
        connect = getattr(client, "connect", None)
        if callable(connect):
            try:
                result = connect()
                if asyncio.iscoroutine(result):
                    await result
            except ResaleAdapterError:
                raise
            except Exception:
                raise ResaleSourceError("Telegram client connect failed") from None

    def media_mirror(self, directory):
        """A catalog-art copier on this source's client and request budget."""
        from .media_mirror import MediaMirror

        return MediaMirror(directory, self._resolve_client(), self._bucket)

    async def aclose(self):
        """Disconnect the resolved client if it supports it (caller-owned
        memory clients: only called when the caller asks)."""
        client = self._client
        disconnect = getattr(client, "disconnect", None) if client is not None else None
        if callable(disconnect):
            try:
                result = disconnect()
                if asyncio.iscoroutine(result):
                    await result
            except Exception:
                raise ResaleSourceError("Telegram client disconnect failed") from None

    def __repr__(self):
        return "ResalePageSource(mode=%r, max_rps=%r)" % (
            self.mode, getattr(self._bucket, "max_rps", None))

    # -- one page ------------------------------------------------------------

    async def resale_page(self, gift_id, offset="", limit=DEFAULT_PAGE_SIZE,
                          sort_by_price=False, *, filters=None):
        """Fetch one resale page: ``{listings, gifts, skipped_gifts, next_offset, has_more}``.

        ``next_offset`` is the upstream opaque cursor passed through
        verbatim (``""`` with ``has_more=False`` when exhausted) --
        exactly the Go ``Page{Listings, NextOffset, HasMore}`` shape
        after snake-casing.  One upstream attempt; transport,
        envelope and protocol failures raise a typed
        ``ResaleAdapterError`` and return no partial page.  The one
        exception is per-gift sanitization: a gift failing
        ``sanitize_*``/``normalize_*`` is skipped and counted in
        ``skipped_gifts`` (count only) while the rest of the page
        returns successfully, so paging can progress even when every
        gift on the page was skipped.
        """
        gift_id = _valid_gift_id(gift_id)
        limit = _valid_limit(limit)
        offset = _valid_offset(offset)
        client = self._resolve_client()
        async with self._inflight:
            await self._bucket.wait()
            try:
                if filters is not None:
                    fetch = client.fetch_resale_page(int(gift_id), offset, limit, filters=filters)
                elif sort_by_price and getattr(client, "supports_sort_by_price", False):
                    fetch = client.fetch_resale_page(int(gift_id), offset, limit, True)
                else:
                    fetch = client.fetch_resale_page(int(gift_id), offset, limit)
                raw = await asyncio.wait_for(fetch, timeout=self._call_timeout)
            except TimeoutError:
                self._bucket.record_failure()
                raise ResaleTimeoutError("Telegram resale call timed out") from None
            except ResaleAdapterError:
                self._bucket.record_failure()
                raise
            except Exception as exc:
                seconds = _flood_wait_seconds(exc)
                if seconds is not None:
                    self._bucket.record_failure(retry_after_seconds=seconds)
                    raise ResaleFloodWaitError(seconds) from None
                self._bucket.record_failure()
                raise ResaleSourceError("Telegram resale call failed") from None
            try:
                page = self._page_from_raw(raw, gift_id, offset, limit)
            except ResaleAdapterError:
                self._bucket.record_failure()
                raise
            self._bucket.record_success()
            return page

    async def checked_resale_page(self, gift_id, filters, limit):
        """A first page only. A partial or out-of-scope response cannot verify a filter."""
        if not isinstance(filters, dict) or not filters.keys() <= {"model", "pattern", "backdrop"}:
            raise ResaleValidationError("invalid resale filters")
        for kind, values in filters.items():
            maximum = 2147483647 if kind == "backdrop" else 9223372036854775807
            if not isinstance(values, list) or not 1 <= len(values) <= 32 or any(
                    not isinstance(v, str) or not v.isascii() or not v.isdigit()
                    or len(v) > 19 or not 0 < int(v) <= maximum for v in values):
                raise ResaleValidationError("invalid resale attribute IDs")
        page = await self.resale_page(gift_id, limit=limit, filters=filters)
        if (page["skipped_gifts"] or len(page["gifts"]) != len(page["listings"])
                or (not page["gifts"] and page["count"] != 0)):
            raise ResaleProtocolError("incomplete filtered page")
        for gift in page["gifts"]:
            for kind, values in filters.items():
                key = "backdrop_id" if kind == "backdrop" else "document_id"
                if str(gift["attributes"][kind][key]) not in values:
                    raise ResaleProtocolError("filtered page contains an unexpected attribute")
        return page

    async def collectible_info(self, kind, value):
        """When and for how much a collectible username or +888 number was
        bought, or None when Telegram has nothing to show. Only the date and
        amounts leave this method; the rest of the response is dropped."""
        pattern = {"username": r"[a-z0-9_]{1,32}", "number": r"888[0-9]{1,29}"}.get(kind)
        if pattern is None or not isinstance(value, str) or re.fullmatch(pattern, value) is None:
            raise ResaleValidationError("invalid collectible")
        client = self._resolve_client()
        fetch = getattr(client, "fetch_collectible_info", None)
        if not callable(fetch):
            raise ResaleConfigError("injected Telegram client does not expose a collectible call")
        async with self._inflight:
            await self._bucket.wait()
            try:
                raw = await asyncio.wait_for(fetch(kind, value), timeout=self._call_timeout)
            except TimeoutError:
                self._bucket.record_failure()
                raise ResaleTimeoutError("Telegram collectible call timed out") from None
            except ResaleAdapterError:
                self._bucket.record_failure()
                raise
            except Exception as exc:
                seconds = _flood_wait_seconds(exc)
                if seconds is not None:
                    self._bucket.record_failure(retry_after_seconds=seconds)
                    raise ResaleFloodWaitError(seconds) from None
                # An unknown or invisible collectible is an answer, not a fault.
                reason = str(getattr(exc, "message", "")) + type(exc).__name__
                if "COLLECTIBLE_" in reason or "Collectible" in reason:
                    return None
                self._bucket.record_failure()
                raise ResaleSourceError("Telegram collectible call failed") from None
        date = getattr(raw, "purchase_date", None)
        amounts = [getattr(raw, name, None) for name in ("amount", "crypto_amount")]
        currencies = [getattr(raw, name, None) for name in ("currency", "crypto_currency")]
        if (not isinstance(date, dt.datetime) or date.tzinfo is None
                or any(type(v) is not int or not 0 <= v < 2 ** 63 for v in amounts)
                or any(not isinstance(v, str) or re.fullmatch(r"[A-Z]{3,5}", v) is None for v in currencies)):
            raise ResaleSanitizationError("upstream collectible failed sanitization")
        return {"purchased_at": date.astimezone(dt.timezone.utc).isoformat(timespec="seconds").replace("+00:00", "Z"),
                "currency": currencies[0], "amount": str(amounts[0]),
                "crypto_currency": currencies[1], "crypto_amount": str(amounts[1])}

    # Go-name mirror (resalepoll.Source.ResalePage).
    ResalePage = resale_page

    # -- catalog (backfill step 0: collection universe + titles) ----------

    async def catalog(self):
        """Fetch the full base-gift catalog: normalized catalog dict.

        Same pacing/inflight discipline as pages/details (one shared
        Telegram budget). The normalized form carries gift_id/title/total
        per collection with issued=None: catalog objects expose no
        collectible issued count, and availability_remains must never
        become a denominator (plan 6.9); issued comes from gift objects.
        """
        client = self._resolve_client()
        fetch = getattr(client, "fetch_catalog", None)
        if not callable(fetch):
            raise ResaleConfigError("injected Telegram client does not expose a catalog call")
        async with self._inflight:
            await self._bucket.wait()
            try:
                raw = await asyncio.wait_for(
                    fetch(), timeout=self._call_timeout)
            except TimeoutError:
                self._bucket.record_failure()
                raise ResaleTimeoutError("Telegram catalog call timed out") from None
            except ResaleAdapterError:
                self._bucket.record_failure()
                raise
            except Exception as exc:
                seconds = _flood_wait_seconds(exc)
                if seconds is not None:
                    self._bucket.record_failure(retry_after_seconds=seconds)
                    raise ResaleFloodWaitError(seconds) from None
                self._bucket.record_failure()
                raise ResaleSourceError("Telegram catalog call failed") from None
            try:
                observed_at = self._observed_at()
                wire = self._adapter.sanitize_catalog(raw)
                result = self._adapter.normalize_catalog(wire, observed_at)
            except AdapterError:
                self._bucket.record_failure()
                raise ResaleSanitizationError(
                    "upstream catalog failed sanitization") from None
            except Exception:
                self._bucket.record_failure()
                raise ResaleSanitizationError(
                    "upstream catalog failed sanitization") from None
            if not isinstance(result, dict) or not isinstance(result.get("collections"), list):
                self._bucket.record_failure()
                raise ResaleProtocolError("normalized catalog left the closed shape")
            self._bucket.record_success()
            return result

    # -- one detail probe (backfill gap enumeration, plan 6.9 step 3) ------

    async def gift_detail(self, slug):
        """Probe one slug: ``{"gift": ..., "listing": ... | None}``.

        Shares the page pacing bucket/inflight lock (one Telegram budget
        across methods, plan 6.2.2). A STARGIFT_SLUG_INVALID answer raises
        ResaleSlugInvalidError (a recorded backfill outcome, not a fetch
        failure); flood waits park the bucket for the full provider wait.
        The returned listing is the telegram-market resale fact carried
        by the same object, or None when unlisted/burned.
        """
        slug = _valid_slug(slug)
        client = self._resolve_client()
        fetch = getattr(client, "fetch_gift_detail", None)
        if not callable(fetch):
            raise ResaleConfigError("injected Telegram client does not expose a gift detail call")
        async with self._inflight:
            await self._bucket.wait()
            try:
                raw = await asyncio.wait_for(
                    fetch(slug), timeout=self._call_timeout)
            except TimeoutError:
                self._bucket.record_failure()
                raise ResaleTimeoutError("Telegram detail call timed out") from None
            except ResaleAdapterError:
                self._bucket.record_failure()
                raise
            except Exception as exc:
                if _is_slug_invalid(exc):
                    self._bucket.record_success()
                    raise ResaleSlugInvalidError() from None
                seconds = _flood_wait_seconds(exc)
                if seconds is not None:
                    self._bucket.record_failure(retry_after_seconds=seconds)
                    raise ResaleFloodWaitError(seconds) from None
                self._bucket.record_failure()
                raise ResaleSourceError("Telegram detail call failed") from None
            try:
                result = self._detail_from_raw(raw, slug)
            except ResaleAdapterError:
                self._bucket.record_failure()
                raise
            self._bucket.record_success()
            return result

    def _detail_from_raw(self, raw, slug):
        observed_at = self._observed_at()
        inner = raw
        if type(raw).__name__ == "UniqueStarGift" and callable(getattr(self._adapter, "expect", None)):
            try:
                self._adapter.expect(raw, "payments.uniqueStarGift")
            except Exception:
                raise ResaleSanitizationError(
                    "upstream detail envelope failed its constructor check") from None
            inner = _raw_field(raw, "gift")
        try:
            gift_wire = self._adapter.sanitize_gift(inner)
            normalized_gift = self._adapter.normalize_gift(gift_wire, observed_at)
        except AdapterError:
            raise ResaleSanitizationError(
                "upstream detail gift failed sanitization") from None
        except Exception:
            raise ResaleSanitizationError(
                "upstream detail gift failed sanitization") from None
        if not isinstance(normalized_gift, dict) or set(normalized_gift) != GIFT_KEYS:
            raise ResaleProtocolError("normalized detail gift left the closed Go shape")
        if normalized_gift["slug"] != slug:
            raise ResaleProtocolError("detail gift does not match the probed slug")
        listing = None
        if not normalized_gift["burned"]:
            try:
                wires = self._adapter.sanitize_listing(inner)
            except AdapterError:
                raise ResaleSanitizationError(
                    "upstream detail gift failed sanitization") from None
            except Exception:
                raise ResaleSanitizationError(
                    "upstream detail gift failed sanitization") from None
            if not isinstance(wires, list) or len(wires) > 1:
                raise ResaleProtocolError("sanitizer returned an invalid listing set")
            for wire in wires:
                try:
                    listing = self._adapter.normalize_listing(wire, observed_at)
                except AdapterError:
                    raise ResaleSanitizationError(
                        "upstream detail gift failed normalization") from None
                except Exception:
                    raise ResaleSanitizationError(
                        "upstream detail gift failed normalization") from None
                if not isinstance(listing, dict) or set(listing) != LISTING_KEYS:
                    raise ResaleProtocolError("normalized listing left the closed Go shape")
                if listing["slug"] != slug or listing["market"] != "telegram":
                    raise ResaleProtocolError("detail listing is outside the probed scope")
        return {"gift": normalized_gift, "listing": listing}

    def observed_at(self):
        return self._observed_at()

    def _observed_at(self):
        value = self._wall_now()
        if (not isinstance(value, dt.datetime) or value.tzinfo is None
                or value.utcoffset() != dt.timedelta()):
            raise ResaleSourceError("observation clock is unavailable")
        return value.isoformat(timespec="seconds").replace("+00:00", "Z")

    def _page_from_raw(self, raw, gift_id, offset, limit):
        observed_at = self._observed_at()
        # Envelope constructor check when the upstream object is a real TL
        # resale envelope; duck-typed transport DTOs from injected fakes
        # expose the same two fields and skip this.  Only ``gifts`` and
        # ``next_offset`` are ever read below -- users/chats/attributes/
        # counters (identity-bearing or unneeded) are never traversed.
        if type(raw).__name__ == "ResaleStarGifts" and callable(getattr(self._adapter, "expect", None)):
            try:
                self._adapter.expect(raw, "payments.resaleStarGifts")
            except AdapterError:
                raise ResaleSanitizationError(
                    "upstream resale envelope failed its constructor check") from None
            except Exception:
                raise ResaleSanitizationError(
                    "upstream resale envelope failed its constructor check") from None
        gifts = _raw_field(raw, "gifts")
        next_raw = _raw_field(raw, "next_offset")
        # Upstream total-count reported for this resale list (public
        # catalog fact): journaled for later DB comparison. Absent or
        # malformed counts stay None instead of failing the page.
        raw_count = getattr(raw, "count", None)
        page_count = raw_count if (type(raw_count) is int and raw_count >= 0) else None
        if not isinstance(gifts, list):
            raise ResaleProtocolError("upstream resale gifts must be a list")
        if len(gifts) > limit:
            raise ResaleProtocolError("upstream resale page exceeds the requested limit")
        if next_raw is None:
            next_offset, has_more = "", False
        elif isinstance(next_raw, str):
            try:
                _valid_offset(next_raw)
            except ResaleValidationError:
                raise ResaleProtocolError("upstream next_offset must be a string cursor") from None
            next_offset, has_more = next_raw, bool(next_raw)
        else:
            raise ResaleProtocolError("upstream next_offset must be a string cursor")
        if has_more and not gifts:
            raise ResaleProtocolError("upstream resale page is empty but claims a continuation")
        if has_more and next_offset == offset:
            raise ResaleProtocolError("upstream resale page made no paging progress")
        listings = []
        gift_facts = []
        seen = set()
        seen_gifts = set()
        skipped_gifts = 0
        for gift in gifts:
            # Complete gift facts ride along with the listing (ADR 0042):
            # the same upstream object carries attributes/custody/supply.
            # Per-gift isolation: a sanitize/normalize failure skips only
            # this gift (counted below; its slug/payload never enter the
            # page, logs or exceptions).  Protocol/scope violations after
            # successful normalization still fail the whole page closed.
            try:
                gift_wire = self._adapter.sanitize_gift(gift)
                normalized_gift = self._adapter.normalize_gift(gift_wire, observed_at)
            except Exception:
                skipped_gifts += 1
                continue
            if not isinstance(normalized_gift, dict) or set(normalized_gift) != GIFT_KEYS:
                raise ResaleProtocolError("normalized gift left the closed Go shape")
            if normalized_gift["gift_id"] != gift_id:
                raise ResaleProtocolError("resale gift is outside the requested collection scope")
            if normalized_gift["slug"] in seen_gifts:
                raise ResaleProtocolError("duplicate resale gift within one page")
            try:
                wires = self._adapter.sanitize_listing(gift)
            except Exception:
                skipped_gifts += 1
                continue
            if not isinstance(wires, list) or len(wires) > 1:
                raise ResaleProtocolError("sanitizer returned an invalid listing set")
            candidate_listings = []
            candidate_keys = []
            skip_gift = False
            for wire in wires:
                try:
                    listing = self._adapter.normalize_listing(wire, observed_at)
                except Exception:
                    skipped_gifts += 1
                    skip_gift = True
                    break
                if not isinstance(listing, dict) or set(listing) != LISTING_KEYS:
                    raise ResaleProtocolError("normalized listing left the closed Go shape")
                if listing["gift_id"] != gift_id or listing["market"] != "telegram":
                    raise ResaleProtocolError("resale listing is outside the requested collection scope")
                key = listing["slug"] + "\x00" + listing["market"]
                if key in seen or key in candidate_keys:
                    raise ResaleProtocolError("duplicate resale listing within one page")
                candidate_listings.append(listing)
                candidate_keys.append(key)
            if skip_gift:
                continue
            # Commit only once gift + listing both sanitized cleanly, so a
            # skipped gift contributes neither a fact nor a seen-slug.
            seen_gifts.add(normalized_gift["slug"])
            gift_facts.append(normalized_gift)
            for key, listing in zip(candidate_keys, candidate_listings):
                seen.add(key)
                listings.append(listing)
        return {"listings": listings, "gifts": gift_facts,
                "skipped_gifts": skipped_gifts, "count": page_count,
                "next_offset": next_offset, "has_more": has_more}

    # -- bounded whole sweep (convenience; Go owns sweep/diff semantics) -----

    async def collect_sweep(self, gift_id, *, page_size=DEFAULT_PAGE_SIZE,
                            max_pages=DEFAULT_MAX_PAGES_PER_SWEEP, max_items=None):
        """Fetch every page to exhaustion or raise -- never a partial result.

        Bounds mirror the scheduler defaults (page <= 200, at most
        ``max_pages`` pages and ``max_items`` listings).  A mid-sweep
        error raises the typed page error and discards everything
        fetched so far: the caller must treat that as a failed sweep
        with no removals implied (on the Go side ``resalepoll.Sweep``
        likewise returns the error and the scheduler emits no events,
        so ``listing.removed`` can never result from a partial sweep).
        Per-gift sanitization skips are not sweep errors: they are
        aggregated into the result as ``skipped_gifts``, so the
        caller can treat a sweep with ``skipped_gifts > 0`` as
        incomplete even though it completed paging.
        """
        gift_id = _valid_gift_id(gift_id)
        page_size = _valid_limit(page_size)
        max_pages = _valid_positive_int(max_pages, "max_pages")
        if max_items is None:
            max_items = page_size * max_pages
        max_items = _valid_positive_int(max_items, "max_items")
        listings = []
        gifts = []
        skipped_gifts = 0
        last_count = None
        seen = set()
        seen_gifts = set()
        offset = ""
        pages = 0
        while True:
            if pages >= max_pages:
                raise ResaleProtocolError("resale sweep exceeded the page bound")
            page = await self.resale_page(gift_id, offset, page_size)
            pages += 1
            skipped_gifts += page.get("skipped_gifts", 0)
            if page.get("count") is not None:
                last_count = page["count"]
            for gift_fact in page.get("gifts", []):
                if gift_fact["slug"] in seen_gifts:
                    raise ResaleProtocolError("duplicate resale gift within one sweep")
                seen_gifts.add(gift_fact["slug"])
                gifts.append(gift_fact)
            for listing in page["listings"]:
                key = listing["slug"] + "\x00" + listing["market"]
                if key in seen:
                    raise ResaleProtocolError("duplicate resale listing within one sweep")
                seen.add(key)
                listings.append(listing)
            if len(listings) > max_items:
                raise ResaleProtocolError("resale sweep exceeded the item bound")
            if not page["has_more"]:
                break
            offset = page["next_offset"]
        return {"listings": listings, "gifts": gifts, "complete": True,
                "pages": pages, "skipped_gifts": skipped_gifts, "count": last_count}


__all__ = [
    "Adapter", "BrokerSessionProvider", "MemorySessionProvider",
    "ResaleAdapterError", "ResaleConfigError", "ResaleFloodWaitError",
    "ResalePageSource", "ResaleProtocolError", "ResaleSanitizationError",
    "ResaleSlugInvalidError", "ResaleSourceError", "ResaleTimeoutError",
    "ResaleValidationError", "TelethonResaleClient", "TokenBucket",
    "DEFAULT_CALL_TIMEOUT_SECONDS", "DEFAULT_MAX_ITEMS_PER_SWEEP",
    "DEFAULT_MAX_PAGES_PER_SWEEP", "DEFAULT_MAX_RPS", "DEFAULT_PAGE_SIZE",
    "GIFT_KEYS", "HARD_MAX_RPS", "LISTING_KEYS", "MAX_PAGE_SIZE",
]
