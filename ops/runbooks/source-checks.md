# Phase 0 source checks

These are bounded connection and schema checks, not live ingest or the completed
Spike A/B measurements. Raw source responses, wallet addresses and account data
are never written by these tools. Keep the gateway disconnected until the typed
parser, encryption/privacy boundary and durable event path exist.

## Telegram schema pin and drift

The public [machine-readable schema](https://core.telegram.org/schema/json) is
reduced to the constructors/methods in `api/upstream/telegram-watchlist.json`.
The pin contains complete selected TL signatures, not gift/user records. It
includes all concrete variants of watched result types, so a new rarity or
gift variant triggers review. `starGiftAttributeOriginalDetails` is excluded;
this metadata exclusion does not implement the future runtime privacy filter.

```sh
python ops/telegram_schema_watch.py verify
python ops/telegram_schema_watch.py check --report report.json --candidate candidate.json
```

`verify` is offline and runs in CI. `check` makes one bounded public request;
exit 0 means unchanged, 1 means drift, and 2 means unavailable/invalid input.
Ordered parameters, flag bits, type IDs, return types and union membership are
compared. JSON formatting, symbol ordering and unrelated symbols are ignored.
Outputs cannot overwrite the inputs. A failed fetch never accepts a new pin.

The nightly workflow runs at 02:17 UTC and is manually dispatchable on `main`
after merge. Reports and drift candidates are retained as workflow artifacts
for 30 days. Drift/unavailability fails the run. When the organization allows
Actions-created PRs and repository variable `LOCHIN_SCHEMA_AUTOPR=true`, drift
also opens a draft PR and dispatches foundation checks for its branch. Bot PRs
are never approved or merged by this workflow. Previously closed candidates
remain closed; an existing branch without a PR requires maintainer review.

Review the upstream definitions, parser changes and sanitized fixtures before
accepting a candidate. Missing required-field contracts deliberately fail offline
verification until both code and watchlist are reviewed. To repin explicitly:

```sh
python ops/telegram_schema_watch.py pin --input reviewed-upstream-schema.json
python ops/telegram_schema_watch.py verify
```

The public JSON endpoint does not publish a layer number. Content hashes and
retrieval time identify the baseline; client-library layer numbers are recorded
separately and do not prove protocol compatibility.

## Protected development credentials

The temporary development configuration lives outside the checkout:
`%LOCALAPPDATA%\Lochin\secrets\dev-credentials.json` on Windows. Its directory
has an owner-only ACL. Linux defaults to `~/.config/lochin/secrets/` and needs
owner-only directory/file permissions. No file was copied to the test server,
source archive, containers or GitHub. The existing AWS secret was not overwritten,
and no cross-account IAM access was configured.

Configuration shape (placeholders only):

```json
{
  "schema_version": 1,
  "telegram": {"api_id": "API_ID", "api_hash": "API_HASH"},
  "chain": {"provider": "toncenter", "api_key": "TONCENTER_KEY"}
}
```

Use `--credentials` for an external path. The tool refuses credentials inside
the checkout. Supply no credential values on a command line or in reports.

## Toncenter connection

```powershell
python ops/probe_sources.py toncenter
```

One HTTPS request goes directly to `toncenter.com` using `X-API-Key`, with a
15-second socket timeout, a 1 MiB response ceiling, no redirect and no retry.
The fixed v3 transfer query uses `limit=1`. Only HTTP status, elapsed time and
row count are emitted; all response data and error bodies are discarded.
`--report <path>` optionally stores these aggregates. A 200 response with an
empty list confirms connectivity, not completeness. It also does not establish
the account's rate tier because this endpoint permits limited anonymous reads.

References: [v3 overview](https://docs.ton.org/ecosystem/api/toncenter/v3/overview)
and [NFT transfers/authentication](https://docs.ton.org/api/v3/nfts/get-nft-transfers).

## Interactive Telegram catalog connection

The app API ID/hash are configured, but account authorization still needs a
dedicated Telegram account. Run this yourself in a terminal:

```powershell
.\.venv\Scripts\python.exe -m pip install -r requirements-probes.txt
.\.venv\Scripts\python.exe ops/probe_sources.py telegram
```

The phone, login code and optional 2FA password are entered at hidden terminal
prompts. Do not send them in chat. The probe uses Telethon's `MemorySession`,
disables entity persistence and updates, calls `payments.getStarGifts(hash=0)`
once, emits only count/timing/client layer, then attempts to log out. A report
explicitly distinguishes confirmed and unconfirmed logout. No session file or
session string is exported. It stops on flood waits without sleeping/retrying.
Errors expose only a fixed `error_code` and operation `stage`, never exception
text or login input. `login_code_invalid`/`login_code_expired` requires the newest
code from the current attempt. `two_factor_password_invalid` refers to the
account's 2FA password. Stop on rate/flood codes and respect the reported wait.
Interactive login is performed by the user. The first attempt returned unavailable
before the catalog call. After the diagnostic refinement, the user-run probe
returned 151 catalog entries in 558.53 ms at `2026-12-03T07:27:05Z`, with logout
confirmed. Only this aggregate terminal result was shared. A one-call smoke check
does not establish a complete inventory, all-method compatibility or a rate budget.

This transient probe does not provision the four persistent dedicated sessions
needed for Spike A. Session encryption/lifecycle, broader sanitized wire
fixtures, per-method budgets and the production adapter remain separate work.

## Sanitized Telegram replay sample

After the privacy/adapter tests pass, the dedicated-account operator can run:

```powershell
.\.venv\Scripts\python.exe ops/capture_telegram.py --output tests/recorded/telegram/2026-12-03-public-sample.json
```

The output path must be new; existing evidence and credentials cannot be
overwritten. This uses the same memory-only login/logout helper and makes at
most three source requests: catalog; one resale item from an observed collection;
then that exact observed slug's detail. Flood waits stop the attempt without
sleeping/retrying. No gift numbers, collection IDs or slug prefixes are guessed.

The adapter selects public fields before serialization, verifies used constructor
IDs against the pin, and discards private envelope/attribute data completely.
The bundle includes a closed wire projection and expected normalized observations,
plus method, UTC time, client layer, per-call timing and digests. It contains no
original raw TL frame, credentials, sessions, owner/host identity, users/chats,
sender/recipient/message/bidder data, document access references or downloaded media.

Catalog `issued` is explicitly null. Remaining base stock does not establish
collectible issued supply. Unavailable title/total are also null. Consumers must
not coerce null into zero, a guessed label or fresh/complete coverage.

```powershell
.\.venv\Scripts\python.exe ops/capture_telegram.py --replay tests/recorded/telegram/2026-12-03-public-sample.json
.\.venv\Scripts\python.exe -m unittest discover -s tests/contract -v
go test ./libs/sources
```

Python normalizes the wire projection again and compares it with the recorded
expected observation. Go independently decodes and validates that observation.
This is a sampled parser check, not the plan's full 24-hour replay or an upstream
rate benchmark. Unsupported required constructors/attributes fail the capture;
no unsafe raw dump or partial successful bundle is retained.

## Localized Telegram value-info sample

After adapter/privacy tests pass, opt in to one extra value-info request:

```powershell
.\.venv\Scripts\python.exe ops/capture_telegram.py --include-value --output tests/recorded/telegram/2026-12-03-value-sample.json
.\.venv\Scripts\python.exe ops/capture_telegram.py --replay tests/recorded/telegram/2026-12-03-value-sample.json
```

This makes four read calls in the same memory-only login: catalog, one resale
gift, that exact slug's detail, then value info for that slug. Logout is attempted
as before; flood waits stop the attempt. The output path must be new.

V2 bundles retain localized source currency/minor units and pin the verified
currency-exponent table. They do not infer USD, FX, ownership, recommendations or
fresh/complete coverage. Unknown currency units and absent optional facts stay
unavailable. Prices are decimal strings; a known zero is distinct from null.
The default command and v1 fixtures keep their three-method behavior. Source
estimate/last-sale/floor/average amounts are reported separately from initial Stars.

The current user-run sample returned UZS (exponent 2). Only public asset facts
were retained; owner/profile data and Fragment URLs are omitted. See
[ADR 0007](../../docs/decisions/0007-telegram-localized-value-units.md).

References: [Telethon session storage](https://docs.telethon.dev/en/stable/concepts/sessions.html)
and [Telegram catalog method](https://core.telegram.org/method/payments.getStarGifts).
