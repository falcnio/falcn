# Phase 0 measurement register

Source: plan §20.2. The owner accepted Spike A's single-account baseline for
current Phase 0 planning on 2026-12-05 ([ADR 0025](decisions/0025-single-account-telegram-budget.md))
and Spike A was closed for Phase 0 planning on 2026-12-11; see the
[planning closure](verification/2026-12-11-spike-a-planning-closure.md).
Spikes B–F remain open. Production capacity and secure session custody remain
separate work; foundation smoke tests do not replace upstream measurements.

The first normalized source contracts and synthetic Telegram/TON fixture servers
are implemented. They support credential-free contract/failure tests, not live
budget or protocol measurements. Current Telegram docs were observed at layer
225; see [ADR 0003](decisions/0003-source-contracts-and-fixtures.md). The schema
watch pins official metadata. The adapter slice captures a sanitized catalog,
one resale gift and exact-slug detail for Python/Go replay. Remaining methods,
larger compatibility samples and sale/auction TON decoding are still required.
Release-auction public aggregates now have an independent schema watch and
synthetic SDK/Python/Go replay; no live auction response has been captured. The pin
does not invent a layer number absent from the JSON source.
Fragment purchase facts for usernames/+888 now have constructor-checked
Python/Go/JSON contracts and three synthetic offline fixtures using the existing
schema pin. No live capture, ownership, assignment or chain-sale evidence is
provided by that method slice; crypto scales remain explicitly unavailable.
Indexed Getgems fixed-price contract facts now have a closed projection,
one-request opt-in capture and four synthetic offline variants. Completion is
not a sold outcome; price units, approved ABI/code hashes, lifecycle/finality and
live source compatibility remain unverified. See
[ADR 0014](decisions/0014-indexed-sale-facts.md).
Indexed Getgems auctions now have a separate closed projection and six synthetic
variants with bidder identities excluded. End/cancel flags remain provider facts;
no winner, settlement, ABI approval or live compatibility is claimed. See
[ADR 0015](decisions/0015-indexed-auction-facts.md).
Indexed telemint public asset facts now have separate NFT/name/type binding and
six synthetic variants. The first-party README/TL-B and compatible-provider
reference were read; deployed ABI/code-hash approval, collection authority,
currency/lifecycle evidence and live compatibility remain open. See
[ADR 0016](decisions/0016-indexed-telemint-facts.md).
The official TON catalog is now pinned at an immutable revision for two item
families/three hashes, with offline layout/integrity checks and numeric getter
replay excluding the bidder slot. This is not anchored deployed-code verification
or completion of ABI/event decoding. See [ADR 0017](decisions/0017-ton-abi-reference-and-getter.md).
One two-request public NFT sample now agrees on a requested masterchain block
and a catalog code representation hash. Bounded BOC hashing has 32 independent
oracle vectors; six synthetic account states and the normalized recorded sample
replay offline. No library resolution or state/consensus proof is claimed. See
[ADR 0018](decisions/0018-provider-block-code-evidence.md).
A subsequent three-read sample binds the numeric auction getter to code at block
109769577 and records exit 219 with null numeric fields. Nine synthetic states
cover successful numeric output and unavailable/skip branches. Successful live
numeric output and full auction lifecycle remain unmeasured. See
[ADR 0019](decisions/0019-block-bound-auction-getter.md).
TonAPI credentials are now available in a separate external owner-only file.
One bounded three-read comparison agreed with Toncenter on masterchain block
109772527. The initial decode failure and separate shard-format diagnostic are
accounted for; no general latency, indexing-lag, rate-tier or consensus claim is
made. Representative sustained provider measurements remain open. See
[ADR 0020](decisions/0020-bounded-provider-block-comparison.md).
An alternating head baseline now has 12 rounds/24 successful requests over
106.614 seconds. Each provider has 12 observations and no observed source errors
or 429s. Small-sample timing statistics do not establish representative source
budgets, production tails or a primary-provider decision. See
[ADR 0021](decisions/0021-bounded-provider-head-series.md).
One bounded NFT sample now agrees on public NFT/parent/code/data hashes across
providers. The gift's Toncenter uint256 index and TonAPI negative int64 value are
retained exactly; index comparison stays unavailable and the result partial.
Full NFT/event equivalence, coverage and collection proof remain open. See
[ADR 0022](decisions/0022-cross-provider-nft-facts.md).
One additional TonAPI `get_nft_data` sample returned the full uint256 index and
matching parent for that gift. Private owner/content slots are discarded. This
does not rewrite the indexed negative value or establish a general fallback,
common-block proof or complete NFT/event equivalence. See
[ADR 0023](decisions/0023-tonapi-public-nft-getter.md).

| Spike | Evidence required for completion | Current state / prerequisite |
|---|---|---|
| A — Telegram budget | Owner-approved single-account planning baseline, fixed available session count, explicit configured budget and limitations | **Closed for Phase 0 planning (2026-12-11)** under ADR 0025; see [closure](verification/2026-12-11-spike-a-planning-closure.md). The ten-minute campaign completed 538 reads (532 measured successes), five collections/ten items and actual 100-item resale pages, with zero observed errors/flood waits and confirmed logout. Target 1 rps achieved 0.886528 overall; minimum spacing 1.000006 s. Available account/session count is fixed at one, with one in-flight request and a shared configured cap of 1 rps; a demand model at that cap fits the Phase 1 MVP scope with stretched cadences, and full-universe freshness is not claimed. [Evidence](verification/2026-12-05-telegram-campaign.md). Additional accounts are not required. Safe production capacity remains unmeasured and custody is required before session persistence; both are separate gates before production claims, not blockers of this planning closure |
| B — TON | Provider latency/limits, collection addresses, transfer and sale fixtures, contract code hashes/ABIs, slug mapping, on-chain share, currency units | One observed Telegram gift binds to its indexed NFT/parent. Contract getters agree at requested masterchain height 109537395, and a separate gift-specific transfer has provider-reported final inclusion. One public catalog NFT's code hash matches at height 109766643; deployment verification remains false. A block-bound auction getter reports exit 219. TonAPI credentials are now external/protected, and one common block comparison at 109772527 matched root/file hashes. Indexed fixed-price/Getgems-auction/telemint facts have synthetic replay only. Getgems fixprice-sale (7) and auction (5) code hashes are pinned from the official catalog at the telemint revision with an offline verifier and Go lookup ([ADR 0027](decisions/0027-ton-getgems-catalog-pin.md)); live block-bound captures on catalog known FixpriceSaleV3R3/AuctionV3R3 addresses then matched the pinned hashes at blocks 111158811/111158824 after a wire-format fix (the same catalog has no Telegram P2P contracts at that revision). Fragment username/number collection+item hashes are pinned likewise, confirming the +888 collection address ([ADR 0028](decisions/0028-account-code-wire-fix-fragment-pin.md)). One live `get_telemint_token_name` sample returned `chillflame-337` for slug `ChillFlame-337`: number exact, prefix case-insensitive, exact case only from Telegram observation. Proof, full storage-layout/P2P ABI decoding, currency units, sustained budgets/provider comparison and on-chain share remain open |
| C — Media | What official renders contain, one full render, renderer decision, CPU/storage cost and licensing position | **Evidence complete (bounded)**: upstream per-slug files are composed renders (1500×1500 static WebP poster; composed 512²/60fps/180-frame Lottie with Background+Pattern+Gift layers, lowercase-slug URLs); one gift rendered end to end with native rlottie (4.24 ms/frame at 256 px, load 5 ms) + WebP/WebM encodes measured; python-lottie rejected (crashes on upstream gradients). Decision: native rlottie workers, hotlink upstream renders until licensing clears; no artwork retained/committed. See [evidence](verification/2026-12-11-spike-c-media.md) and [ADR 0035](decisions/0035-media-renderer-upstream-renders.md). MediaSource API + component fetching remain Phase 3 work |
| D — Filters | Typesense/bitmap/ClickHouse results on 12 M realistic and 50 M synthetic items, load mix and facet-floor cost | Bounded 1M run + 12M bitmap run complete ([evidence](verification/2026-12-11-spike-d-benchmark.md), [ADR 0030](decisions/0030-filter-engine-gate.md)): Typesense sequential facet p50 39 ms / floors p99 148 ms / cross-attribute p99 276 ms and ~2.6 rps at 20 workers on the 2-CPU test box already breach the §5.5 gate direction; bitmap prototype at 12M: facet p99 49 ms, floors p50 3 ms, cross-attribute p50 6.4 ms. Typesense 12M import stalled on this box (1.5 GiB container limit, raft lag) and was aborted — honestly recorded, not completed. Decision: Typesense MVP stopgap only, Hot Index required. 50M and load certification remain open |
| E — Compliance | Current terms review, data inventory, media rights, brand checks and privacy decisions | Typed owner encryption/redaction boundary and synthetic custody/rotation/deletion tests added; durable key custody, authenticated broker, live privacy integration, legal/media and external name checks remain open |
| F — Competitive teardown | Review actual public Swagger docs, record depth, filters, freshness, history and media evidence | **Evidence complete**: actual OpenAPI spec (41 gift-only ops, X-API-Key, zero component schemas) + DOCS.md inspected 2026-12-11; no generic faceted search, coverage, as_of/snapshots, changefeed/streaming, usernames/+888, or cursors in spec; strengths are batch floor resolve, price/sales reconciliation, deals, analytics indexes, component media files. Lochin positioning narrowed to completeness/Memory/search/exact-money/partner plane ([evidence](verification/2026-12-11-spike-f-teardown.md), [ADR 0036](decisions/0036-competitive-positioning.md)) |

Every result should record UTC time, source URL or fixture hash, API/schema
version, method and dataset, machine resources, commands, measured percentiles,
errors, limitations and the specific plan estimate it replaces. Keep credentials,
sessions, personal identifiers and account-specific responses out of reports.

Before implementing snapshots, resolve the plan's sequence/time ambiguity:
ingestion order is not event-time order, and late events can arrive after a UTC
cut. Define a consistent commit watermark, an event-time cutoff, late-arrival
policy and catalog-wide events before promising snapshot replay equivalence.

Next development sequence: extend source contracts with sanitized wire fixtures;
measure A/B with authorized credentials; establish normalization, transactional
sequence allocation and idempotent projectors; connect catalog/item coverage;
then proceed to the Phase 1 search/API/web slice. Reread the relevant plan
sections at each checkpoint and update the implementation progress log.
