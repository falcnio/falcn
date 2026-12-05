# Fragment purchase facts: offline replay

Scope: Phase 0 constructor and privacy validation for
`fragment.getCollectibleInfo`, plan §6.2.1/§6.6. See
[ADR 0011](../../docs/decisions/0011-fragment-purchase-facts.md).

## Run

From the repository root, with development/probe dependencies installed:

```powershell
.\.venv\Scripts\python.exe ops/replay_telegram_collectible.py --replay tests/fixtures/telegram-collectibles/username_usd.json
.\.venv\Scripts\python.exe ops/replay_telegram_collectible.py --replay tests/fixtures/telegram-collectibles/number_jpy.json
.\.venv\Scripts\python.exe ops/replay_telegram_collectible.py --replay tests/fixtures/telegram-collectibles/unknown_units.json
.\.venv\Scripts\python.exe -m unittest discover -s tests/contract -p test_telegram_collectibles.py -v
go test ./libs/sources -run CollectiblePurchase
```

Replay is offline, bounded to 1 MiB and one record. It checks the dataset label,
method, schema/fiat pins, record digest, constructor IDs, request context and
normalized facts. It never fetches a supplied URL or connects to Telegram.
Successful output contains only status, observation count and zero source
requests. Invalid input exits 2 with a safe error; paths and input facts are not
echoed. No output bundle or credential option exists.

## Interpret facts

- `purchased_at` is a historical purchase date; `observed_at` is when the
  response was observed. This does not imply present ownership or freshness.
- Fiat money uses exact source minor-unit strings and the pinned exponent.
  Unknown fiat units have null exponent/decimal. There is no FX conversion.
- Crypto retains its source name and integer smallest units. Its scale and
  formatted amount remain null. No TON/GRAM alias is assumed here.
- Request identifiers supply context because the response does not echo one.
  SDK-shaped synthetic replay proves parser consistency, not live response
  provenance, a chain sale or publicly visible ownership.
- Missing dates/prices and unsupported constructors fail closed; zero is
  retained only when explicitly present. No coverage denominator is derived.

## Privacy and operation

The adapter selects only purchase facts and the request's collectible. URL,
account/profile identifiers, owners and wallet links are absent. Poisoned SDK
properties and closed JSON tests enforce this boundary. The default fixture
suite runs in CI; the existing nightly schema watch already includes all four
symbols used here, so no duplicate watch/pin is added.

Only fictional, explicitly synthetic values are supplied. Do not substitute
session-visible live personal data: the encrypted identity lifecycle and
public-visibility policy must be completed before a capture path is enabled.
There is no poller, runtime dashboard or alert for this offline tool. Production
source metrics/quarantine and all complete Phase 0 measurements remain open.
