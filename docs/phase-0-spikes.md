# Phase 0 measurement register

Source: plan §20.2. The owner accepted Spike A's single-account baseline for
current Phase 0 planning on 2026-12-05 ([ADR 0025](decisions/0025-single-account-telegram-budget.md))
and Spike A was closed for Phase 0 planning on 2026-12-11; see the
[planning closure](verification/2026-12-11-spike-a-planning-closure.md).
Spike F evidence is complete; Spike C evidence is complete with the hotlink
MediaSource API shipped (2026-12-12, pending main-agent integration
verification); Spike D is bounded (ADR 0030) with 12M certification and load
certification still open on sized hardware; Spike B is partial (see addendum);
Spike E engineering is advanced with counsel/owner gates open. Production
capacity remains separate work, and foundation smoke tests do not replace
upstream measurements. Secure session custody is implemented via the durable
broker ([ADR 0038](decisions/0038-durable-custody-broker.md)); Lane 1's
fail-closed/session-hardening finish (2026-12-12, parallel lanes) is pending
integration verification, and KMS-backed custody plus a restore drill remain
open.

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
| B — TON | Provider latency/limits, collection addresses, transfer and sale fixtures, contract code hashes/ABIs, slug mapping, on-chain share, currency units | One observed Telegram gift binds to its indexed NFT/parent. Contract getters agree at requested masterchain height 109537395, and a separate gift-specific transfer has provider-reported final inclusion. One public catalog NFT's code hash matches at height 109766643; deployment verification remains false. A block-bound auction getter reports exit 219. TonAPI credentials are now external/protected, and one common block comparison at 109772527 matched root/file hashes. Indexed fixed-price/Getgems-auction/telemint facts have synthetic replay only. Getgems fixprice-sale (7) and auction (5) code hashes are pinned from the official catalog at the telemint revision with an offline verifier and Go lookup ([ADR 0027](decisions/0027-ton-getgems-catalog-pin.md)); live block-bound captures on catalog known FixpriceSaleV3R3/AuctionV3R3 addresses then matched the pinned hashes at blocks 111158811/111158824 after a wire-format fix (the same catalog has no Telegram P2P contracts at that revision). Fragment username/number collection+item hashes are pinned likewise, confirming the +888 collection address ([ADR 0028](decisions/0028-account-code-wire-fix-fragment-pin.md)). One live `get_telemint_token_name` sample returned `chillflame-337` for slug `ChillFlame-337`: number exact, prefix case-insensitive, exact case only from Telegram observation. Proof, full storage-layout/P2P ABI decoding, currency units, sustained budgets/provider comparison and multi-collection on-chain share remain open (single-collection Chill Flame share measured — see addendum below) |
| C — Media | What official renders contain, one full render, renderer decision, CPU/storage cost and licensing position | **Evidence complete; hotlink MediaSource API implemented (2026-12-12)**: upstream per-slug files are composed renders (1500×1500 static WebP poster; composed 512²/60fps/180-frame Lottie with Background+Pattern+Gift layers, lowercase-slug URLs); one gift rendered end to end with native rlottie (4.24 ms/frame at 256 px, load 5 ms) + WebP/WebM encodes measured; python-lottie rejected (crashes on upstream gradients). Completion pass: full-180-frame synthetic encode costs at 128/256/512 measured locally (Pillow; synthetic frames only, no artwork retained — `ops/media_bench/`), hotlink URL construction verified offline against recorded facts, and the §10.11 hotlink surface shipped in the gateway (`GET /v1/items/{slug}/media`, `POST /v1/media:resolve`). Decision unchanged: native rlottie workers in Phase 3, hotlink upstream renders until licensing clears. Component fetching via MTProto, mirror mode, content-hash versioning and render scheduling remain Phase 3 work after rights (Spike E). See [evidence](verification/2026-12-11-spike-c-media.md) (completion addendum) and [ADR 0035](decisions/0035-media-renderer-upstream-renders.md) |
| D — Filters | Typesense/bitmap/ClickHouse results on 12 M realistic and 50 M synthetic items, load mix and facet-floor cost | 1M all-contenders + bitmap 12M/50M server runs complete ([evidence](verification/2026-12-11-spike-d-benchmark.md), [local completion](verification/2026-12-11-spike-d-local-completion.md), [ADR 0030](decisions/0030-filter-engine-gate.md)): at 12M on the 2-CPU test server the rebuilt compact prototype builds in 18.4 s / 1,139 MB heap with facet p99 86.4 ms, floors p50 3.1 ms, cross-attribute p50 6.7 ms; at 50M (slug index skipped) facet p50 112.7 / p99 254.3 ms, floors p50 12.8 ms, cross-attribute p50 26.4 ms; 100k mutation batch applies at 16–22M/s before price-order rebuild (111,793/s inclusive at 12M, 19,133/s at 50M — batch prototype, not sustained-stream evidence); 4-worker concurrency saturates the 2-CPU box (55.8 rps at 12M). Typesense at 1M already breaches the §5.5 gate direction (cross-attribute p99 276 ms, ~2.6 rps at 20 workers); **12M Typesense completed 2026-12-12** (second session): import 1,594 s / 12M docs exact / 0 failures with chunked imports + raised fd limit + 6 GiB cap, sequential p95s 571.8 ms (browse) / 1977.1 ms (floors) / 2197.9 ms (cross-attribute) vs 60 ms NFR-01 — gate breached decisively at scale; 20-worker probe OOM-killed the bench container (0/1000 completions, recorded); ClickHouse 12M reference also completed (12M verified, p50s 738–1839 ms incl. docker-exec overhead) ([typesense](verification/2026-12-12-typesense-12m.md), [clickhouse](verification/2026-12-12-clickhouse-12m.md), [external](verification/2026-12-11-spike-d-external-completion.md)). Decision unchanged: Typesense MVP stopgap only, Hot Index required. Remaining: 500/2,000/5,000 rps load certification on sized hardware with a separate load generator, production Hot Index mechanisms (Roaring, delta/epochs, persistence) |
| E — Compliance | Current terms review, data inventory, media rights, brand checks and privacy decisions | **Partial — engineering advanced, external gates open**: typed owner encryption/redaction boundary, durable custody broker ([ADR 0038](decisions/0038-durable-custody-broker.md)) and synthetic custody/rotation/deletion tests implemented; privacy policy/ToS/impact-assessment drafts exist in `docs/legal/` (counsel review pending, placeholders inventoried in [legal checklist](legal-checklist.md)); brand collisions found, clearance **NOT** obtained; media hotlink-only until rights clear ([ADR 0035](decisions/0035-media-renderer-upstream-renders.md)). Lane 1 broker fail-closed/session-hardening finish integration-verified 2026-12-12 (full `go vet`/`go test ./...` pass; ADR 0038 addendum). Remaining owner/counsel gates: Telegram terms review, venue agreements, trademark clearance search, media-rights confirmation, KMS-backed custody + restore drill |
| F — Competitive teardown | Review actual public Swagger docs, record depth, filters, freshness, history and media evidence | **Evidence complete**: actual OpenAPI spec (41 gift-only ops, X-API-Key, zero component schemas) + DOCS.md inspected 2026-12-11; no generic faceted search, coverage, as_of/snapshots, changefeed/streaming, usernames/+888, or cursors in spec; strengths are batch floor resolve, price/sales reconciliation, deals, analytics indexes, component media files. Lochin positioning narrowed to completeness/Memory/search/exact-money/partner plane ([evidence](verification/2026-12-11-spike-f-teardown.md), [ADR 0036](decisions/0036-competitive-positioning.md)) |

**Completion addendum 2026-12-12 (Spike B/E engineering evidence):**
Spike B — Getgems auction getter layouts V3R3 (`get_auction_data`, 22 slots)
and V4R1 (`get_auction_data_v4`, 26 slots) are now pinned field-by-field in
the Getgems verifier and decoded (numeric slots only); the official catalog
HEAD is still the pinned revision and contains no Telegram P2P contracts
([ADR 0040](decisions/0040-getgems-auction-getter.md)). One live block-bound
V3R3 capture replays offline (`tests/recorded/ton-getgems-auction/`).
Fixprice V4R1 storage-cell decoding (Tolk inline optional addresses +
HashmapE dict bit) was verified live against the recorded getter facts
field-for-field (2026-12-11). On-chain share is now measured for Chill
Flame: 58,188 on-chain items of 450,477 issued = 12.92% (exhaustive
pagination, denominator 2026-12-03; see
[evidence](verification/2026-12-11-onchain-share.md)) — superseding the
earlier bounded-probe deferral. Sustained provider heads: 60 rounds/120
requests, zero errors/rate-limits/regressions
([addendum](verification/2026-12-05-ton-provider-series.md)). Slug mapping
rule is implemented in Go (`MatchGiftTokenName`) with the one live sample
as a test case. Still open in B: multi-collection live slug samples,
Telegram P2P authoritative ABI source, deployment proof, production
budget certification. Spike E — typed Telegram-session custody is
implemented end-to-end (privacy broker scope `telegram-session`, sidecar
endpoints, Python envelope-only session file, live smoke test) and
privacy policy/ToS/impact-assessment drafts exist in `docs/legal/`
(counsel review pending; placeholder inventory in
[legal checklist](legal-checklist.md));
counsel sign-off, trademark clearance and media-rights confirmation remain
owner/counsel gates (Phase 4), not engineering evidence. Lane 1's broker
fail-closed/session-hardening finish was integration-verified on
2026-12-12 (`go test ./...` pass; [ADR 0038](decisions/0038-durable-custody-broker.md)
addendum); KMS-backed custody and the restore drill remain open
(operator actions).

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
