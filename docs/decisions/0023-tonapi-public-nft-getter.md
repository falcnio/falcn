# ADR 0023: TonAPI NFT getter with full index and public parent

Status: accepted for bounded Phase 0 compatibility evidence.
Date: 2026-12-05. Plan: §6.3, §7.2/§7.7, §16, §18, §20.2/§20.4.

The indexed TonAPI NFT endpoint reports int64 indexes, while the observed gift
uses uint256. Preserve that indexed observation unchanged and check the official
read-only `get_nft_data` method as a separate source of full-width public facts.
Do not reinterpret the indexed sign or low bits, or silently substitute its value.

Add a Go TonAPI adapter and separate opt-in CLI. Require canonical public NFT,
independent expected uint256 index and parent address before credentials/network
use. Make exactly one fixed-origin GET with no arguments or user-selected method.
Use verified TLS 1.3, owned transport/default Go exchange policy, bounded response/
timeout and no redirects/retries. Credentials are loaded from a provider-bound
external file; summaries expose neither credentials nor asset/index/hash values.

Validate success flag/TVM exit consistency and the five-slot TEP-62 result. Read
only initialized flag, exact unsigned 256-bit index and public parent in slots
0–2. Require the TVM boolean to be 0 or -1. Integer strings are parsed exactly,
including decimal/hex representations. Failed getters retain null public fields.
Never decode, hash or copy owner slot 3, content slot 4 or free-form `decoded`
enrichment into output. No code/storage, metadata/media or library is fetched.

Reuse the existing bounded ordinary one-cell MsgAddress BOC decoder for the parent,
now shared in `libs/sources`; retain its header/index/CRC/bit-layout validation.
Accept hex/base64 containers only within that narrow protocol shape. Shared
transport and external credential loading also retain previous Toncenter behavior,
covered by its existing tests. This avoids a second independent address parser.

The closed bundle records request binding, typed state and one scrubbed method
call. Recompute exact expected index/parent agreement, UTC timing and normalized
digest on replay. Missing parent/uninitialized/failure remain unavailable. A source
disagreement is an observation, never an ownership/removal/sale event. All chain
verification remains false. This endpoint supplies current provider execution
without a requested/returned common block or cryptographic account/code proof;
account/method identity remains request context. The unsigned digest is integrity,
not source authentication.

One additional live request returned the full gift index and parent matching the
independent Toncenter facts. It establishes a narrow getter path for this sample,
not general fallback selection, authoritative collection membership, full NFT/event
equivalence, source budgets or completed Spike B. The indexed negative value remains
in its original record with unavailable index comparison.

Sources: [TonAPI blockchain methods](https://docs.tonapi.io/tonapi/rest-api/blockchain),
[first-party OpenAPI method/TVM stack schema](https://github.com/tonkeeper/opentonapi/blob/master/api/openapi.yml),
[TEP-62](https://github.com/ton-blockchain/TEPs/blob/master/text/0062-nft-standard.md),
[BOC layout](https://github.com/ton-blockchain/ton/blob/master/crypto/tl/boc.tlb).
See [runbook](../../ops/runbooks/tonapi-nft-getter.md) and
[verification](../verification/2026-12-05-tonapi-nft-getter.md).
