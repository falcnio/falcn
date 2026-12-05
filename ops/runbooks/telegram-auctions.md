# Bounded Telegram release-auction check

This Phase 0 tool checks one release-auction response. It does not bid, discover
auctions from account participation, persist sessions, poll, publish events or
expose the public auction API. See [ADR 0010](../../docs/decisions/0010-telegram-auction-aggregates.md).

Install the development/probe dependencies from the repository's pinned
requirements. Offline checks require no credentials or upstream requests:

```powershell
.venv/Scripts/python.exe ops/telegram_schema_watch.py verify --watchlist api/upstream/telegram-auction-watchlist.json --pin api/upstream/telegram-auction-schema-pin.json
.venv/Scripts/python.exe ops/capture_telegram_auction.py --replay tests/fixtures/telegram-auctions/active.json
.venv/Scripts/python.exe ops/capture_telegram_auction.py --replay tests/fixtures/telegram-auctions/finished.json
.venv/Scripts/python.exe ops/capture_telegram_auction.py --replay tests/fixtures/telegram-auctions/not_modified.json
```

For a live sample, use a dedicated authorized Telegram account in an interactive
terminal. The credentials remain in the external file described in
[source checks](source-checks.md). Phone, login code and 2FA are entered hidden;
the session lives only in memory and logout is attempted. Never upload the
credential file or a session to the test server or a container.

```powershell
.venv/Scripts/python.exe ops/capture_telegram_auction.py --output tests/recorded/telegram-auctions/sample.json
```

The default selects the first catalog gift whose auction flag is actually set.
Optionally pass `--gift-id <observed-decimal-id>`. An ID absent from that catalog,
or a catalog without auctions, yields `no_observed_auction` and no auction call.
An explicit `--version <known-version>` requires `--gift-id`; start with version
0 for full state. Capture uses one catalog call and at most one auction call.
The auction RPC deadline is 30 seconds; login/logout each have the shared
helper's finite deadlines. Flood waits, timeouts, auth failures and invalid
constructors stop the operation without automatic retry or a raw response dump.

Success reports `status=connected`, `auction_request_count=1`, and
`bundle_written=true`; inspect the separate `logout` result. This is a sample,
not a safe rate, readiness claim or completed Spike A. Output is exclusive-create
and at most 1 MiB. The replay record includes source method, observation time,
elapsed milliseconds, client layer, pin hash and a digest over its typed fields.
Only synthetic fixtures are committed so far. Do not label them as recorded.

The public facts omit bidder identities, user/chats vectors, the session's own
bid/recipient state, per-bid dates, URLs and all artwork. Missing finished counts
stay null; known zero counts stay zero. Money remains signed-64-source-bounded
decimal Stars strings. `active_or_pending` reports a constructor, and
`not_modified` contains no state that could be labeled fresh. The tool performs
no cache transition; future projection must reject old active versions and
prevent a finished auction from reopening. Auction counts are not a coverage
denominator and do not authorize guessed gift slugs or mint events.

For schema errors, retain only the fixed safe error code, not exception text or
SDK serialization. Compare the watched metadata; patch the parser and add a
sanitized fixture before replaying. The nightly auction watch retains metadata
and fails on drift/unavailability. Draft-PR publication on actual drift still
depends on the existing repository opt-in and has not been exercised here.
Production quarantine, metrics dashboards, alerting, subscription/polling and
live auction compatibility remain future work. The bounded CLI exposes safe
status/count/timing fields only; no production telemetry claim is made.
