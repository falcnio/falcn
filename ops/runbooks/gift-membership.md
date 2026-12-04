# Gift membership through contract getters

This bounded Phase 0 Spike B check follows plan §6.3.2 and §6.3.4. It compares
contract getter results with an existing public discovery bundle, then asks the
saved collection for the NFT address at the exact item index. See
[ADR 0009](../../docs/decisions/0009-gift-membership-getters.md).

The check strengthens the earlier indexed address relationship with a contract
getter comparison. Toncenter remains trusted to report the head and execute
the getters; a matching result is not an independently verified chain proof.

## Start from saved discovery evidence

Use the already validated public discovery file described in
[gift discovery](gift-discovery.md). It links an exact observed Telegram slug
to a normalized NFT address and a provider-reported parent. This command does
not guess slugs or addresses, scan a collection, log in to Telegram or fetch
fresh Telegram data.

From `D:\repos\lochin`, choose a new output file for a separate live sample.

```powershell
go run ./services/ton-ingest/cmd/ton-sample -verify-membership tests/recorded/gift-discovery/2026-12-03-ChillFlame-337.json -output tests/recorded/gift-membership/follow-up.json
```

The source file is preserved. Existing output files are refused; a later
authorized capture needs a different name rather than replacing evidence.
The saved December 4 result is available for offline replay below.

The live command uses the existing protected external Toncenter configuration
from [source checks](source-checks.md), normally
`%LOCALAPPDATA%\Lochin\secrets\dev-credentials.json` on this workstation.
Keep its contents outside source control, source archives, containers and
reports. The key goes only in the `X-API-Key` header to the fixed HTTPS host
`toncenter.com`; do not put its value in arguments or chat.

## Bounded request sequence

The complete verification makes at most three application reads:

1. Read `/api/v3/masterchainInfo` to obtain the provider's masterchain head
   anchor.
2. POST `/api/v2/runGetMethod` for `get_nft_data` on the exact saved NFT, with
   the head's `seqno` as the requested execution height.
3. Only after direct item evidence agrees with the saved indexed evidence,
   POST the same endpoint for `get_nft_address_by_index` on the exact saved
   parent. Pass the exact direct item index and the same requested `seqno`.

Each HTTP request uses the shared 20-second timeout and 1 MiB response ceiling.
Redirects and application retries are disabled. Stop on missing prerequisites,
unsupported responses, contract failure or inconsistent item evidence rather
than querying substitutes. Respect a returned rate-limit wait; do not rerun
automatically to force a successful outcome.

A valid source without a complete indexed parent/index anchor produces an
unavailable observation with zero new requests. A direct item failure or
disagreement stops after the head and item getter, before the parent getter.
The new request count excludes historical discovery calls embedded in the input.

Both getter requests name the same masterchain height. The retained anchor
identifies the provider-requested comparison point; it does not prove that the
provider faithfully executed against authenticated state there. The discovery
input may be older than the getter requests. Passing this comparison does not
make all fields in that older input fresh.

## Exact comparisons and outcomes

Before the parent getter, compare the direct item's initialization, index and
normalized parent address with the saved discovery item. If the prerequisites
are unavailable, they remain unavailable. If they contradict the saved facts,
stop without asking a different parent or replacing the source snapshot.

Item index is an unsigned uint256 value kept as a decimal string. It is not the
Telegram gift number, a JavaScript number or a machine-sized integer. The
saved collection's `next_item_index="-1"` means non-sequential enumeration; it
is neither this item's index nor a zero/default count. The parent getter takes
the exact direct item index.

The final comparison is between the NFT address returned by the saved parent
and the saved NFT address, after strict TON address normalization. Interpret
the typed outcome as follows:

| Outcome | Meaning |
|---|---|
| `matched` | Required item comparisons and the parent getter's returned NFT address agree for the provider-requested height. |
| `mismatch` | Valid observed getter facts contradict the saved item evidence or the expected NFT address. Stop and review the evidence. |
| `unavailable` | Required facts or supported successful getter results are missing; no match or mismatch is inferred. |

A mismatch is a consistency finding, not a determination about authenticity,
fraud or an owner. A non-successful exit code or malformed/unsupported stack
cannot count as a successful match. A successfully decoded explicit
`addr_none` is different from missing evidence: it contradicts the saved bound
parent or NFT address and yields a mismatch. A direct item that is not
initialized yields unavailable. Do not repair a mismatch by changing the saved
reference, coercing an index or treating missing data as zero.

The result is contract-getter consistency through one provider. Independent
proof validation, validator signatures, independently reproduced execution and
TonAPI comparison remain separate work. No ownership event, pending/final
transition, production collection mapping or coverage claim is published.

## Retained data and replay

The bundle retains the prior public discovery evidence and its linkage, the
head anchor, selected initialization/index/address facts, numeric exit codes
and bounded call metadata. Owner-address and content slots are discarded
before serialization. No raw TVM stack, BoC payload, arbitrary response body,
account identity, original gift sender/recipient/message, bidder identity,
exception text or credential is persisted. No content URI, metadata link,
image, animation or other media is fetched.

The terminal distinguishes file processing from the result: `status=captured`
or `status=replayed` describes the operation, while `membership` contains
`matched`, `mismatch` or `unavailable`. It also returns the reason, new request
count, nullable `masterchain_seqno` and fixed
`scope=provider_getter_membership_sample_only`. A captured file can contain an
unavailable result; successful serialization does not establish membership.
HTTP or decoding failures return a safe error instead of a fabricated result.
Keep source fixtures and evidence files unchanged; replay a saved result offline:

```powershell
go run ./services/ton-ingest/cmd/ton-sample -replay-membership tests/recorded/gift-membership/2026-12-04-ChillFlame-337.json
```

This requires the previously captured file, makes no provider requests and
reads no credentials. Closed replay checks input linkage, digests, expected
call sequence and recomputed outcomes. It verifies internal consistency, not
the truth of an externally rewritten bundle or the provider's execution.
Membership capture and replay are separate CLI modes; do not combine them
with discovery, filtered transfer capture or another replay selector.

Run the repository Go and real HTTP/source contracts from the README, including
Linux race checks. Public fixtures can be replayed on the isolated test server
without transferring credentials or Telegram sessions. Record actual live
outcomes, timestamps, counts and limitations in the progress/evidence files;
this runbook asserts no live success or timing.

One gift does not establish all collection members, on-chain share, general
name-to-slug compatibility, provider latency distributions or rate budgets.
Sale/auction/P2P ABIs and the remaining Spike B and Phase 0 gates stay open.

Primary references: [TON NFT verification](https://docs.ton.org/contracts/standard/tokens/nft/verify),
[TEP-62 getter contracts](https://github.com/ton-blockchain/TEPs/blob/master/text/0062-nft-standard.md),
and [direct runGetMethod with masterchain seqno](https://docs.ton.org/api/v2/run-method/run-get-method).
