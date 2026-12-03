# ADR 0003 — Typed observations before live source adapters

Date: 2026-12-03. Status: accepted for the first Phase 0 source-contract slice.
Plan references: §5.1, §6.2–6.3, §7.2, §7.7, §15.1, §16, §18, §20.2.

The foundation now has an actual private GitHub namespace and a reviewable
[foundation PR](https://github.com/lochin-app/lochin/pull/1). Its Windows, Ubuntu
and full-platform GitHub checks passed. The next credential-free checkpoint is
to make source boundaries and failure cases executable before connecting live
Telegram sessions or chain providers.

## Contract boundary

`libs/sources` defines the first normalized observations: collection catalog,
gift identity/visual attributes, and NFT transfers. `TelegramSource` and
`ChainSource` accept contexts. These are Lochin contracts, not upstream TL or
provider HTTP wire formats. Additional listings, auctions, values and name
observations are still future work.

Telegram owner, host, original-details and bidder fields are absent. Unknown
fields, duplicate JSON keys, case aliases, missing required facts, and nulls
that would otherwise become zero/false are rejected before use. A missing cursor
cannot silently become an end-of-feed signal. Decoding is bounded to 1 MiB and
16 nesting levels; validation also checks timestamps, IDs and entity relations.
Errors never echo raw bodies, credentials or untrusted values.

JSON Schema describes the closed structural contract. Go additionally enforces
numeric-string upper bounds, source/provider compatibility, supply relations,
slug/number consistency and observation-time rules. Large gift IDs and chain
logical times remain decimal strings. Exact and tier rarity are distinct, and
an observed slug supplies its prefix independently of the display title.

Source observations do not have a global event sequence. The normalizer and
durable log are still required. TON observation identity uses source `ton` plus
transaction hash, logical time, message index and finality; provider names are
provenance, so failover does not produce duplicate logical events. Pending and
final identities differ. The derived predecessor ID is only a candidate: the
normalizer must confirm a committed pending event before emitting `supersedes`.

Standard raw TON addresses are accepted at this boundary. User-friendly address
conversion and provider-specific decoding belong to reviewed live adapters.
The positive native-ID ranges follow the current database baseline; real
recorded fixtures and the source spikes must validate these assumptions.

## Synthetic transport

`tests/fakes` embeds three fictional gifts and three chain observations, including
a pending/final pair and a burned gift. The clock and payloads are fixed. The
dataset is always marked `lochin-synthetic-v1`. The HTTP fixture client checks
that marker, refuses arbitrary upstream hosts and redirects, and propagates
cancellation. It classifies flood waits, revoked sessions, provider failures
and malformed data without automatically retrying. A future scheduler owns the
rate budget, parking, quarantine and retry policy.

The `fixtures` Compose profile adds `fake-telegram` and `fake-ton`; it is off by
default. These servers expose a small test-only HTTP protocol rather than
pretending to implement MTProto, TonAPI or Toncenter. They are not connected to
the public gateway. No synthetic coverage or prices enter a public read model.
Their observations are not published to the event log or raw lake.

No live credentials, account access, API budgets, contract ABIs, chain coverage,
media rights or production latency targets are validated by this checkpoint.
Source-specific live parsing, a pinned upstream schema and nightly drift checks
remain open. Unknown optional upstream fields should be handled by a reviewed
allow-listing adapter; the normalized contract itself is deliberately closed.

## Documentation reviewed

On 2026-12-03 the current Telegram documentation showed layer **225**, while the
original plan recorded layer 224. The plan is preserved. This reinforces the
need to pin and test the eventual live parser instead of treating synthetic
fixtures as evidence of compatibility.

- [Telegram catalog method and conditional hash](https://core.telegram.org/method/payments.getStarGifts)
- [Telegram collectible object and visual attributes](https://core.telegram.org/constructor/starGiftUnique)
- [TON standard internal addresses](https://docs.ton.org/foundations/addresses/overview)

The fixture protocol uses its own opaque catalog hash and normalized fields;
its schema version is not a Telegram API layer number.
