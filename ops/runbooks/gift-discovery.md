# Observed gift NFT and parent discovery

This bounded Phase 0 Spike B tool follows plan §6.3.2 and §6.3.4. It starts with
a gift slug and NFT address already captured from Telegram, then checks that
exact NFT and its reported parent through Toncenter. It does not enumerate
slugs, infer a prefix from a title, or implement a general NFT-name-to-slug
parser. See [ADR 0008](../../docs/decisions/0008-observed-gift-chain-binding.md).

## Export the existing public reference offline

From `D:\repos\lochin`, export once to a **new** file:

```powershell
.\.venv\Scripts\python.exe ops/export_gift_reference.py --source tests/recorded/telegram/2026-12-03-value-sample.json --slug ChillFlame-337 --output tests/recorded/gift-discovery/2026-12-03-telegram-reference.json
```

If that reference is already present in the checkout, reuse it. Export refuses
existing files; it does not overwrite the source capture or replace evidence.
For a separate authorized export, choose a new output filename.

The exporter makes no network calls and requires no credentials, Telegram
session, phone, login code or 2FA input. It replays the existing public capture
against the pinned adapters and checks agreement between its resale and
exact-slug detail records: item ID, gift ID, case-sensitive slug, gift number
and normalized NFT address. An address mismatch is rejected even when each
record independently replays. A missing address remains null.

The reference retains only those public gift facts plus the detail title,
observation time, client layer, schema selection hash, validated record digest
and SHA-256 of the complete source file bytes. These hashes identify the local
input; they are not Telegram signatures. Go consumes the closed reference before
any provider lookup.

## Capture at most two provider lookups

Use the protected external development configuration described in
[source checks](source-checks.md). Its default workstation location is
`%LOCALAPPDATA%\Lochin\secrets\dev-credentials.json`. Keep its contents outside
Git, source archives, containers and reports. Do not put the key in arguments.

```powershell
go run ./services/ton-ingest/cmd/ton-sample -gift-reference tests/recorded/gift-discovery/2026-12-03-telegram-reference.json -output tests/recorded/gift-discovery/2026-12-03-ChillFlame-337.json
```

The output must be new. The client sends the configured Toncenter key only as
the `X-API-Key` header to the fixed HTTPS host `toncenter.com`. It performs at
most two application GET calls, each with a 20-second HTTP timeout and 1 MiB
response limit, without application retries or redirects:

1. `/api/v3/nft/items`, filtered by the exact normalized NFT address, with
   `limit=1` and `offset=0`.
2. `/api/v3/nft/collections`, filtered by the item's reported parent address,
   with `limit=1` and `offset=0`. This happens only if an item was returned,
   `init=true` was explicit, and a parent address was present.

A null Telegram NFT address produces a bundle with zero provider calls. An empty
item result or missing/uninitialized item evidence stops after the item lookup.
An empty collection result retains an unavailable parent binding. Wrong returned
addresses, ambiguous/duplicate fields, invalid numeric strings or unsupported
response shapes fail closed; they do not become a successful binding. HTTP errors
return only a safe code/status and an optional valid integer `Retry-After` hint.
Respect a returned wait rather than retrying to force a result.

Neither command logs in to Telegram or fetches metadata links, content URIs,
images, animation or other media. Toncenter's already supplied `content.name`
is compared in memory and discarded. Raw provider bodies, owners, wallets,
address books, descriptions and arbitrary metadata are not saved.

## Interpret the retained facts

NFT and parent addresses are compared after normalization to raw TON address
form. A valid initialized NFT lookup yields `nft_binding=provider_reported`.
The parent binding becomes `provider_reported` only when its separate lookup
returns the same normalized parent address. Missing evidence stays `unavailable`
with an explicit reason; it does not become a negative ownership claim.

`name_matches` is a diagnostic boolean for exact equality of the provider's
`content.name` and the observed Telegram `title + " #" + num`. Missing content
or name produces null, and an observed different name produces false. This
comparison neither creates a slug nor proves an NFT's authenticity. A false or
null value does not manufacture a replacement name or invalidate an otherwise
matching address relationship.

NFT `index` is an unsigned uint256 value retained as an exact decimal string,
independent of Telegram's gift `num`. Collection `next_item_index` preserves
either an unsigned uint256 decimal string or the exact TEP-62 sentinel `"-1"`
for a non-sequential collection. Missing values remain null. Never convert the
sentinel to unsigned zero or infer supply, item counts or coverage from it;
this discovery tool uses neither index field as a coverage denominator.
Optional code/data hashes and uint64 transaction logical times are retained as
typed source evidence when present; missing fields remain null. No code hash
is treated as an approved ABI.

This is an indexed-provider relationship check. Independent collection-member
verification requires reading the item index and comparing the address returned
by the collection's `get_nft_address_by_index(index)`; this tool does not run
those getters or verify chain proofs. Both bindings remain explicitly
`provider_reported`. No owner event, pending/final transition or production
`collections.ton_collection` update is published.

The terminal prints only aggregate binding status, reason, name-match boolean
and call count. The saved public bundle also retains the reference, allow-listed
asset fields, call timestamps/durations and snapshot digest. No live result or
timing is asserted by this runbook.

## Sample a transfer for the same observed NFT

The existing transfer decoder can now target the NFT address in the saved
public reference. Read that exact value rather than copying or deriving an
address from a slug:

```powershell
$giftReference = Get-Content tests/recorded/gift-discovery/2026-12-03-telegram-reference.json | ConvertFrom-Json
go run ./services/ton-ingest/cmd/ton-sample -nft-address $giftReference.nft_address -output tests/recorded/toncenter/2026-12-03-ChillFlame-337-transfer.json
```

This command requires a non-null canonical raw address and a new output file.
It uses the same protected external Toncenter key and makes three application
reads: `/api/v3/nft/transfers` with the exact `item_address` query filter and
`limit=1`, the selected transfer's exact transaction, then masterchain head.
The provider's response field is named `nft_address`; it must equal the requested
address before transaction enrichment proceeds. No transfer from a different
NFT substitutes for an absent result. The terminal summary contains no address
and uses `scope=filtered_nft_sample_only`.

This preserves the [existing transfer evidence rules](toncenter-samples.md):
typed public fields only, bound transaction hash/logical time/NFT/time,
explicit non-emulation and message checks before assigning an inbound coordinate,
and provider-reported masterchain inclusion before reporting finality. It does
not persist owners or publish an ownership event. A filtered sample alone does
not prove independent parent membership or chain proof validity. The source
reference and saved transfer bundle retain the public address linking the two
samples; this CLI mode does not embed the full reference or recheck its digest.

Without `-nft-address`, default capture still samples a generic latest transfer
with the original three-call behavior and `scope=generic_nft_sample_only`.

## Replay and verify offline

```powershell
go run ./services/ton-ingest/cmd/ton-sample -replay-discovery tests/fixtures/gift-discovery/synthetic.json
go run ./services/ton-ingest/cmd/ton-sample -replay-discovery tests/recorded/gift-discovery/2026-12-03-ChillFlame-337.json
go run ./services/ton-ingest/cmd/ton-sample -replay tests/recorded/toncenter/2026-12-03-ChillFlame-337-transfer.json
```

The recorded commands require their previously captured bundles. Replay makes
no provider requests and reads no credentials. Discovery replay validates the closed bundle,
snapshot digest, address relationships, derived facts and expected call sequence.
It checks internal consistency, not the truth of an externally edited snapshot.
`-replay-discovery`, transfer `-replay`, live `-gift-reference` and filtered live
`-nft-address` modes are mutually exclusive. Default generic capture remains
available without those selectors.

Run the repository Go and real HTTP/source contract checks described in the
README; Linux also runs the race detector. Public replay fixtures may be checked
on the isolated test server without copying external credentials or sessions.

One observed gift does not establish collection coverage, exported-item counts,
on-chain share, production freshness, provider limits or agreement between
Toncenter and TonAPI. General name-to-slug parsing, independent parent
verification, sale/auction/P2P ABIs and the remaining Spike B gates stay open.

Primary references: [Telegram gift NFT address](https://core.telegram.org/constructor/starGiftUnique),
[Toncenter item lookup](https://docs.ton.org/api/v3/nfts/get-nft-items),
[collection lookup](https://docs.ton.org/api/v3/nfts/get-nft-collections),
[Toncenter Swagger version 1.2.6](https://toncenter.com/api/v3/doc.json), and
[independent NFT membership verification](https://docs.ton.org/contracts/standard/tokens/nft/verify).
The collection index sentinel is specified by [TEP-62](https://github.com/ton-blockchain/TEPs/blob/master/text/0062-nft-standard.md).
