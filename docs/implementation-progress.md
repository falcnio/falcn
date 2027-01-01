# Implementation progress

Updated: 2026-12-29 (Asia/Tashkent). Requirements source:
[`lochin-project-plan.md`](../lochin-project-plan.md), v0.2 with the approved single-account amendment.

## Current checkpoint

**2026-12-29 — Web redesign + full API coverage in the UI (plan §11.1
API-first, §19.1 web app), branch `feat/web-redesign-all-apis`.** The web
tier now consumes every implemented OpenAPI operation: new `/search`
(POST `/v1/items:search` with disjunctive facets, floors, currency and
price sorts, num range, URL filter state), `/lookup` + `/compare`
(POST `/v1/items:batchGet`, compare capped at 4 per §19.1, exact-decimal
per-currency floors), `/status` (status/liveness/readiness/coverage/FX
with disabled features shown, fx_ticks honestly empty when absent),
`/developers` (live `/v1/schema` rendering + try-it links), username
and +888 detail pages, single-item media endpoint as item-page
fallback, paginated item history, §13.5 freshness/`is_stale` badges on
item/listings (fields the gateway already returns), market values via
search facets, and an FX chip in the header. The bounded browser proxy
allowlist grew by exactly those read endpoints (metrics still 404,
64 KiB POST cap and 10 s timeout unchanged; a colon-segment bug there
was caught by the extended smoke). Design system: dark-first themed
CSS variables with light/system + persisted toggle, glass sticky
header, CSS-only motion (staggered fade-up, hover lifts, shimmer
skeletons on every route via loading.tsx, reduced-motion respected),
auto-loading cursor grid with explicit button retained, `/` keyboard
search, WCAG focus rings. Speed: no new runtime dependencies, system
fonts, `poweredByHeader: false`, security headers, content-visibility
grids, preconnect to the Fragment poster CDN. CI gained a `web` job
(node 22: typecheck + build + smoke) — the web tier previously had no
CI gate; the extended smoke fixture covers the new pages/proxies
locally. No Go/API/plan behaviour changes; missing data stays
unavailable (coverage nulls, empty FX, disabled features rendered as
such). Verified locally: `npm run typecheck`, `npm run build`,
`npm run smoke` PASS. Live backfill on the test server was not touched
by this slice (web container deploy is tracked separately).
Same-day follow-up (owner screenshots: skeleton-blocked home, unavailable
search): the home hero/search form now stream instantly behind Suspense
with the catalog grid behind its own boundary, home page size dropped
200→50 (cursor paging already existed), search facets are limit 25 with
the collection select streamed independently, and the gateway DB budgets
split — Search snapshot 20s / Collections+Items lists 15s via
`dbSearchCtx`/`dbListCtx`, detail/names/coverage/FX stay at 5s (locked by
`query_timeout_test.go`). On the saturated test server (backfill bundle
sinks + projector sharing Postgres with the gateway) heavy reads now
complete in seconds behind skeletons instead of failing at 5s; small
reads were already ~1s. Verified: gofmt/vet/test (api-gateway), web
typecheck/build/smoke PASS.
DB read-path optimization (owner-chosen after live EXPLAIN diagnosis):
collections counts/floors and search facet queries seq-scanned all
~893k listings rows (~10s each under backfill load; one facet measured
46s) because planner hash-joins read the whole listings heap (258 MB,
128 MB shared_buffers) and index-only scans were defeated by 137k dead
tuples. Query-shape rewrites (single-pass GROUP BY/min, LATERAL) measured
no better under saturation, so migration `009_db_read_indexes` adds a
covering floors index `listings(item_id, currency, market, price_native)
WHERE status=1 AND NOT is_stale`, per-gift attribute indexes
`items(gift_id, model|pattern|backdrop_id)`, and sensitive autovacuum
(2% scale) on items/listings. Live apply procedure: build indexes
CONCURRENTLY outside the runner first, VACUUM ANALYZE, then the migrate
runner records 009 (IF NOT EXISTS no-ops live; fresh DBs create normally).
Verified locally: gofmt/vet, migrate package tests PASS; disposable-DB
application is covered by the CI postgres-integration job. Post-index
live measurements (load ~3-5): collections?limit=50 went 503@15s →
200@15.4s, empty search 200@4.9s; facet scans still exhaust the 20s
search budget under saturation (results-only search measured 200@16s),
so the web tier now degrades gracefully: home retries limit=10 on
failure, search retries once without facets (with an explanatory note),
and the search collection dropdown hydrates client-side via the bounded
proxy instead of competing with SSR for DB/CPU.
Production deployment moved to GitHub Actions (`.github/workflows/deploy.yml`,
manual dispatch): the runner packages tracked sources, and committed
candidate/switch scripts (`ops/deploy/switch_gateway.py`,
`switch_web.py`, driven by `remote-deploy.sh`) build and switch gateway/web
on the server with health checks and rollback — no manual SSH deploys.
Requires `DEPLOY_SSH_KEY` secret + `DEPLOY_HOST` variable (see
`ops/deploy/README.md`).
Same-day follow-up while deploying that fix: live candidate testing showed
the gateway HTTP server's `WriteTimeout: 10s` closed sockets under those
now-legitimate >10s search/list handlers ("other side closed" at 12–16s),
and the web client's 10s fetch abort would have cut them anyway. Gateway
`WriteTimeout` raised to 30s (must exceed the 20s search budget; Go applies
it header-read→response-complete) and the web fetch timeout to 25s.
Verified: go vet/test, web typecheck/build/smoke PASS.

**2026-12-13 — Full-universe backfill wiring (ADR 0042), owner-directed
Phase 0/1 completion pass.** Fixed the three audit defects that blocked
the plan's "every issued gift 1..end" requirement: (1) supply
denominators now flow end-to-end (adapter `issued/total` on every gift
object → `catalog.supply_changed` → projected `collections.issued/total`
→ real `/v1/coverage` denominators and planner input; previously dropped
in `normalize_gift`); (2) custody is presence-derived without identity
values (`burned/hosted/on_chain/in_telegram` from burned flag,
`gift_address`, host presence) through `sources.Gift` →
`item.minted` payload → projector `items.state` (legacy fallback
documented; `market_escrow` never Telegram-derived); (3) discovery
order enforced by construction — new `ops/run_backfill.py` (catalog →
resale sweep to exhaustion retaining gift objects → gap probing
1..issued with observed slug prefixes, shared 1 rps bucket,
slug-invalid recorded as absent facts) emits one closed bundle, and
`scheduler -mode bundle` converts it in
collection/supply → minted → listing-diff order, failing closed on any
listing without its gift (the projector unknown-item loss path) and
never emitting removals from partial bundles (partial-dump defect).
Projector `listing.created` now updates price on newer seq instead of
freezing first-seen prices (337-mismatch defect). Gateway item/listing
details carry plan §13.5 `freshness` + `is_stale` (libs/freshness,
targets 60s/15s). Burned gifts project as known `state=burned` items.
Verified 2026-12-13: `go vet ./...`, `go test -count=1 ./...` (all
packages), pinned-venv Python contract suite 274 tests OK (1 skipped),
`govulncheck` clean, scheduler bundle-mode CLI smoke (4 events in
order). **Not claimed:** no live backfill has been run (needs the
operator's authorized session — see `ops/runbooks/backfill.md`), so
top-5 100% coverage, Phase 1 exit, and the Phase 0 external gates
(counsel/trademark/partners/sized-hardware load certification) remain
open exactly as the assessment addendum lists them. Existing projected
rows keep first-seen state/price until bundle re-emission/rebuild.

**Current delivery direction — owner-approved MVP scope, 2026-12-12:**
long-running backfill/load certification is deferred from the critical
path; build the gift-browsing user flow with existing data and APIs.
[Scope](mvp-scope.md). First slice now implemented: searchable catalog,
hotlinked poster grid, explicit cursor loading/retry, keyed browser
proxy, attribute floors, exact decimal prices and recorded item activity.
Build/typecheck + synthetic HTTP/browser flow pass; evidence in
[web MVP verification](verification/2026-12-12-web-mvp-browse.md).
The [test site](https://lochin.trqsh.uz/) now runs the web tree from
[PR #33](https://github.com/falcnio/falcn/pull/33) at `355bcd4`.
Earlier audit defects remain tracked. Listings are saved observations.

**Latest independent server audit — 2026-12-12 23:21–23:29 Asia/Tashkent:**
25,018 events / checkpoint 25,018, 11,067 items, 10,763 active Telegram
STARS listings; 50 collections populated (49 × 200 plus Chill Flame
1,267), 101 without items. These bounded live captures supersede the
older 20-item recorded-sample server count below. Continuous ingest is
not running and all issued denominators remain null. Reconciliation
found 304 known-item listings missing from projection, 757 latest
listing observations with unknown items, and 337 projected prices
different from the latest retained observation; tail checkpoint and
zero quarantine do not establish complete projection. All listings were
older than five minutes with no stale flags exposed. Linux vet/race and
rollback-only DB integrity pass; server Python contracts run 264 tests
with one existing StarsAmount failure. Partial dump → replay falsely
claims completeness in a synthetic probe. See the complete evidence and
next steps in [the live-state audit](verification/2026-12-12-phase1-live-state-audit.md).

**Phase 0 engineering-complete, exit pending owner/counsel + sized-hardware
certification (2026-12-12 Lane 5 closeout; see
[assessment addendum](verification/2026-12-11-phase0-assessment.md));
Phase 1 platform v0 merged (PRs #19–#21); completeness planner + resale-sweep
cores added 2026-12-11. Phase 1 continuation (2026-12-12, stacked on the
Phase 0 branch): projector runner + offline replay chain, projector
quarantine/pending-owner correctness, gateway search fixes (cursor,
currency-coherent price sort, market filter, SQL coverage, batching,
fail-closed auth), migration 005 + migration runner + typed-payload
enforcement + CI Postgres job, and a scheduler service wiring the pure
cores to replay/fixture adapters. Round 2 (2026-12-12, stacked on the
PR #24 branch): scheduler DB sink + Postgres snapshot loader, TonAPI
paged collection reader, Telegram resale adapter (offline-tested,
broker/memory sessions), guarded projection rebuild tool, and FX
groundwork (migration 006, exact USD conversion, 5-min TTL per §6.7,
USD price-sort basis). Web framework research recorded in
[ADR 0041](decisions/0041-web-app-framework.md) (Next.js App Router
direction, spike pending; no web code changed). Round 3 (2026-12-12,
stacked on the PR #24 branch): `workers` Compose deployment profile,
scheduler continuous loop + TON live enumeration (prices unavailable),
Telegram live-trial runner (dry-run default, aggregates only), FX
ingest service (median-of-feeds writer), and Typesense search adapter
(stopgap, unsupported constructs rejected). Round 4 (2026-12-12):
broker cross-container bind (opt-in, token-gated), TON sale-price
client + scheduler enrichment (slug binding still missing), `/v1/fx`
endpoint, Typesense indexer, and server workers smoke script. Web
app v0 slice built on branch `web-app-v0` (Next.js per ADR 0041:
home/collection/item/coverage SSR, facets in URL, virtualized grid;
embedded gateway shell retained until page parity). Live
ingestion, production pollers/backfill and full Phase 0 exit remain
open.**
Current scope amendment (2026-12-05): the owner accepts the recorded single-account
Spike A baseline for current planning. Use one dedicated account/session and a
shared configured 1-rps development cap; additional accounts are not a blocker.
Production capacity and secure persistent session custody remain open. See
[ADR 0025](decisions/0025-single-account-telegram-budget.md). Older checkpoint
requirements below are historical where superseded by this explicit amendment.

Current state (2026-12-11): Phase 0 exit is assessed partially met, not
exited ([assessment](verification/2026-12-11-phase0-assessment.md)): the
measurable-by-code spike gates have evidence, while counsel sign-off,
partner agreements, sustained/production-scale measurements, a Telegram P2P
contract source and deployment proof remain owner/operator work.
2026-12-12 Lane 5 addendum: legal drafts exist in `docs/legal/` (counsel
review pending — see [legal checklist](legal-checklist.md)), Chill Flame
on-chain share is measured (12.92%), and parallel-lane finishes (Lane 1
custody/session hardening, Lane 2 Spike B evidence, Lane 3 hotlink API,
Lane 4 filterbench race fix) are integration-verified 2026-12-12:
`go vet ./...` + `go test -count=1 ./...` pass and the pinned-venv
Python contract suite runs 227 tests OK (1 skipped). On top of
that foundation the Phase 1 platform v0 is merged: durable event log
(migration 003), catalog/items/listings/names projector, Postgres-backed
collections/items/search/batchGet/history/attributes and username/+888 read
APIs (18 OpenAPI paths), coverage from projected state, env-gated API-key
auth with in-memory rate limiting, daily snapshot statistics CLI and the
embedded web shell. `live_ingestion` and `media_mirroring` remain false.
The newest slices are the pure completeness planner (§6.9) and resale-sweep
orchestration (§6.2.3) in [ADR 0039](decisions/0039-completeness-planner-resale-sweep.md);
the persistent scheduler that enqueues their work and the live adapters
behind them are the next build steps. Spike C (media) and the bitmap side
of Spike D were completed 2026-12-12 (see the final checkpoint below):
hotlink MediaSource API shipped, compact prototype verified at 12M/50M on
the dedicated server; Typesense 12M certification remains open (harness
retry-ready, host contention documented in the external-completion doc). The narrative below is the historical
checkpoint record in order; present-tense claims there are superseded by
this paragraph and the final sections where they conflict.

The first executable foundation was published and merged through
[PR #1](https://github.com/falcnio/falcn/pull/1), with successful Windows,
Ubuntu and platform GitHub checks. [PR #2](https://github.com/falcnio/falcn/pull/2)
merged the typed catalog/gift/transfer observations and isolated synthetic source
servers as `d286d87`. PR #3 merged schema pinning, drift review and source probes
as `8aa6b57`. PR #4 merged the public-fact Telegram parser and sanitized replay
as `a1de16d`. Subsequent slices added localized values, one bounded Telegram
budget baseline, NFT transfer/inclusion evidence, observed gift discovery and
provider-run membership getters. Release-auction public aggregate contracts and
Fragment username/+888 purchase contracts have synthetic replay; live compatibility
for those methods is unmeasured.
An offline broker-side owner encryption/redaction boundary is now implemented;
durable key custody (file store + loopback broker, ADR 0038) is implemented,
and live privacy integration remains open.
The subsequent crypto-news review raised Go to 1.26.11, added a known-vulnerability
CI check and verified a TLS 1.3 source transport with local hybrid negotiation.
Indexed fixed-price contract facts now have typed source projection and four
synthetic offline variants; approved ABI/lifecycle decoding and live compatibility
remain open.
Indexed Getgems auctions now have a separate privacy projection and six synthetic
offline variants, also without live compatibility or ABI approval.
Indexed telemint facts now have an explicit username/+888 request binding and six
synthetic variants; deployed ABI approval and live compatibility remain open.
An immutable TON catalog reference now covers two families/three code hashes;
numeric getter replay drops the bidder slot and still requires false deployment
verification. A separate two-request public NFT sample now agrees on the requested
masterchain block and pinned code hash; code bytes and account storage are dropped.
One bounded auction getter now agrees with code at the requested block and reports
exit 219 with null numeric facts. Cryptographic account/code proof and successful
live numeric auction getter compatibility stay open.
TonAPI credentials are now stored separately outside the checkout. One bounded
provider comparison matched masterchain block 109772527; sustained budgets,
latency rankings, NFT/event equivalence and chain proof remain unmeasured.
A subsequent alternating head baseline completed 12 rounds/24 requests without
observed errors or rate limits. Its small per-method sample statistics do not
establish production tails, safe ceilings or primary-provider choice.
An indexed NFT comparison now agrees on one gift's NFT/parent/code/data hashes.
TonAPI's negative int64 index remains distinct from Toncenter's full uint256
index; index comparison is unavailable and the result partial. No owner or
metadata is retained and no NFT/event equivalence or collection proof is claimed.
A separate TonAPI read-only getter now returns that gift's full uint256 index
and expected parent. Owner/content slots are discarded; the indexed signed value
remains unchanged, with no common-block, chain proof or production fallback claim.
The Phase 0 exit criteria are not met: sustained representative source budgets,
the 12 M-document benchmark, renderer decision, legal sign-off and partner route
validation remain open. No production data or public MVP is claimed.

The entire plan, sections 0–22 and appendices A–F, was read before implementation.
The plan is preserved apart from the approved single-account amendment. Relevant sections were reread after each piece:
identity/money/freshness (§7, §13), API (§11), storage/privacy (§7, §8, §16), and
operations/testing/roadmap (§15, §17, §18, §20). Continue this checkpoint workflow.

## Built in this checkpoint

| Work | Evidence / boundaries | Plan |
|---|---|---|
| Git repository and Go module | Private `lochin-app/lochin` created; foundation merged through PR #1 as `6f67aa4`; source checkpoint merged through PR #2 as `d286d87`; deployment pipeline not configured | §20.2, Appendix D |
| Exact money | Decimal strings, 38 minor-unit digits, TON alias, precision rejection, property/fuzz seed tests; nine-decimal GRAM convention remains provisional | §7.3 |
| Identifier shape | Observed gift prefixes and case, username/number normalization; upstream issuance policy is not guessed | §7.2 |
| Event identity and metadata | Unambiguous SHA-256 identity, distinct finality transitions, sequence metadata, internal-event visibility; no generic raw payload or durable log yet | §7.7, §12.2 |
| Freshness and coverage math | Explicit unknown state; threshold tests; distinct in-supply items; null ratio for empty universe; no live completeness scheduler | §6.9, §13.5 |
| HTTP gateway and OpenAPI | 18 implemented paths (health/status/coverage/schema/metrics, collections/items/search/batchGet/history/attributes, usernames/numbers, embedded web shell) with standard problems, request IDs, conditional schema GET, graceful shutdown; data routes remain 503 without a database source; env-gated API-key auth v0 | §11 |
| Storage baseline | Collections, attributes, items, listings, names, media metadata, encrypted-subject boundary and projection checkpoints; exact USD units and integrity constraints | §7.5, §8.8, §16 |
| Local/test platform | Gateway, PostgreSQL 16, Redis, Typesense, ClickHouse, Redpanda; loopback ports and resource caps | §15.1 |
| Tests and CI configuration | Go unit/concurrency checks, real HTTP/OpenAPI contract tests, rollback-only SQL checks; Windows/Linux CI and full-platform job prepared | §18 |
| Operations and continuation | Runbook, metrics, dashboard/alert templates, ADRs, spike register and repository instructions | §17, §20.4 |
| First source contracts | Closed normalized catalog, gift and transfer DTOs; required/nullable facts, private-field rejection, decimal-string IDs, provider-independent chain identity | §5.1, §6, §7.2, §16 |
| Synthetic Telegram/TON harness | Three fictional gifts and three chain observations; hash checks, case-sensitive lookup, pagination, pending/final pair and fault injection; opt-in `fixtures` profile | §15.1, §18 |
| Telegram schema watch | 38 selected TL definitions pinned from official JSON; offline integrity/field contracts, nightly drift artifacts and draft-PR path; no runtime parser yet | §18.2, Appendix C |
| Source connection probes | One Toncenter read returned HTTP 200; user-run memory-only Telegram probe returned 151 catalog entries and confirmed logout; aggregates only | §20.2 A/B prerequisites |
| Bounded Telegram adapter | Constructor-ID checks, public-field selection, sanitized catalog/resale/detail sample, Python replay and Go consumer checks; nullable unavailable catalog facts | §6.2, §16, §18 |
| Toncenter NFT fact decoder | Bounded transfer/transaction/head capture; private-field omission; exact coordinates, non-emulation and provider-reported inclusion gates; no ownership event publication | §6.3, §7.7, §16 |
| Telegram localized values | Public value-info DTO, pinned currency units, exact minor-unit strings, v2 capture/replay and explicit unknowns; actual sample is UZS; no FX assumption | §6.2.1, §7.3 |
| Observed gift membership | One Telegram gift bound to its NFT/parent and provider-run TEP-62 getters at a requested height; no cryptographic proof or coverage denominator | §6.3.2–6.3.4 |
| Release-auction aggregates | Separate constructor pin/watch, bounded opt-in capture, closed Python/Go/JSON contracts and three synthetic replay variants; no live auction sample | §6.2.1, §6.5, §16 |
| Fragment purchase facts | Constructor-checked request/response selection, closed Python/Go/JSON contracts, exact fiat/source crypto units and three offline synthetic fixtures; no live capture or profile linkage | §6.2.1, §6.6, §7.2–7.3, §16 |
| Private owner boundary | Typed owner-only identity, AES-GCM/AAD storage envelope, external custody/lease/quota contract, default redaction and synthetic rotation/deletion tests; durable file store + loopback broker sidecar added later (ADR 0038); no live source | §8.8, §15.6, §16 |
| Indexed fixed-price facts | Bound contract/NFT lookup, exact source integer price, nullable state, privacy projection and four synthetic capture/replay cases; no ABI approval, sold outcome, currency conversion, finality or event writes | §6.3, §7.3, §7.7, §16, §18 |
| Indexed auction facts | Bound Getgems lookup, exact bid strings, independent nullable end/cancel flags, private-field rejection and six synthetic replay variants; no bidder identities, winners, settlements, ABI approval or live compatibility | §6.3, §6.5, §7.3, §7.7, §16, §18 |
| Indexed telemint facts | NFT-as-auction/name/type binding, canonical public identifiers, exact bid/timestamp strings, privacy projection and six synthetic replays; no bidder/profile links, lifecycle outcome, collection authority, deployed ABI approval or live compatibility | §6.3, §6.6, §7.2–7.3, §16, §18 |
| Pinned TON ABI/getter reference | Immutable official metadata/interfaces for two families/three hashes, offline integrity/layout checks and numeric-only getter replay; no deployed-code proof or live capture | §6.3, §16, §18.2, §20.2 |
| Provider block-bound code evidence | Bounded TON cell hashes with 32 independent oracle vectors, six synthetic states and one two-request public code match; no library resolution, deployment proof or live auction getter | §6.3, §16, §18, §20.2 |
| Block-bound auction getter capture | Two/three fixed reads, exact code/getter block binding, nine synthetic states and one recorded exit-219 replay; no bidder slots, lifecycle inference or deployment proof | §6.3, §16, §18, §20.2 |
| Bounded provider comparison | Separate protected TonAPI key, fixed three-read common-height comparison, seven synthetic states and one root/file-hash match; no rate-tier, lag, consensus or sustained availability claim | §6.3.1, §16, §18, §20.2 |
| Alternating provider head baseline | Fixed 2–12 rounds/24-request maximum, first-error stop, exact observed statistics, five synthetic cases and one 12-round replay; no production tails, safe ceiling or provider selection | §6.3.1/§6.3.5, §16, §18, §20.2 |
| Cross-provider NFT facts | At most two bound indexed reads, exact labelled uint256/int64 domains, nine synthetic cases and one partial gift match; no owner/metadata, shared block, coverage or chain proof | §6.3.1–6.3.4, §7.2/§7.7, §16, §18 |
| TonAPI full NFT getter | One fixed read-only call, exact uint256/index-parent agreement, seven synthetic states and one recorded match; owner/content/enrichment excluded, no common block, proof or general fallback | §6.3, §7.2/§7.7, §16, §18 |

Remaining future work at this header's date: production pollers/backfill and the
persistent scheduler, durable auction/sale/offer state and partner tables,
full upstream method coverage, Typesense/Hot Index search engines, Memory
snapshots with `as_of`, media processing/mirroring and live privacy
integration. (Typed payloads, the durable log, projections, search v0, auth
v0, web v0, snapshot statistics and durable custody listed as future work in
earlier checkpoints are now built; see the sections below.)

## Server testing

The user supplied and authorized an existing Ubuntu server for Docker and
testing. See [`ops/server-testing.md`](../ops/server-testing.md).

- Host: `ubuntu@63.185.87.94`; working directory `/home/ubuntu/lochin-testing`.
- Isolated Compose project: `lochin-testing`. No existing workloads were present.
- Docker Engine 29.10.1 and Compose 5.8.1 installed from Docker's official apt repo.
- Six services started successfully. Available container health checks and the
  Typesense `/health` probe passed. Ports were verified to bind to server loopback.
- The PEM stayed outside the repository, archive and containers. OpenSSH host
  verification remained enabled. No AWS resources or firewall rules were changed.
- Final source synchronized and rebuilt; the final verification script exited 0.
  All six services remain running on loopback for continued testing.

## Verification record

- Passed on Windows: `gofmt`, `go vet ./...`, `go test -count=1 -cover ./...`.
  Tested library statement coverage was 82–97%; gateway package was about 90%.
  The executable is exercised through real HTTP and Docker checks.
- Passed: 4 Python contract tests against a temporary real gateway; the OpenAPI
  document and actual success/problem responses validate.
- Passed on Ubuntu: final-source Docker image build (including all Go unit
  tests), full Compose startup, both PostgreSQL migrations, rollback-only
  integrity checks on the existing database and a separate fresh database,
  HTTP probes and metrics. No test volume was reset. The temporary database
  was removed by the check's cleanup trap.
- Passed: YAML configuration parsing and a scan for PEM/private-key and AWS
  access-key patterns in project source (excluding tool environments).
- Passed on Linux: `go vet ./...`, `go test -race -count=1 ./...`, and the
  liveness benchmark. The SDK runner's Docker exit event confirmed code 0
  (container `cc4cc3d06d7f`). Its long SSH output stream was not retained, so no
  benchmark latency value is claimed. Final source refinements also passed
  targeted local checks and all unit tests in the final container build.
- Passed: money fuzzing, 163,913 executions in the recorded short fuzz run.
- Final server verification log: `docs/verification/2026-12-03-foundation-server.txt`.
  The server-side `verify-final.exit` was 0. This records foundation checks,
  not the Phase 0 upstream measurements or production acceptance criteria.

Foundation CI passed on [the PR run](https://github.com/falcnio/falcn/actions/runs/47046425781)
and the branch-push run. Source checkpoint `ff24d77` also passed its
[branch workflow](https://github.com/falcnio/falcn/actions/runs/47051152002),
including Linux race checks and the 8-service platform. Each subsequent change
still requires its own checks; current PR status is available on
[PR #2](https://github.com/falcnio/falcn/pull/2).
Prometheus/Grafana templates are supplied; monitoring servers are not deployed.
No full-universe latency, production availability, coverage or live freshness
target is inferred from these foundation checks.

## Source-contract checkpoint verification

- Passed locally: Go vet/unit checks, including HTTP fixture round trips, provider
  failover identity, finality, pagination, faults, cancellation and privacy guards.
- Passed: all 8 Python tests, covering the actual gateway and the new source
  JSON Schema/fixtures. Go adds semantic/time checks beyond structural schemas.
- Passed: a short source-boundary fuzz smoke run (20 executions); this is not a
  long fuzz campaign or a throughput measurement. Initial statement coverage was
  79.4% for `libs/sources` and 82.2% for `tests/fakes`.
- Passed on `lochin-testing`: packaging, all 8 services, synthetic HTTP/schema
  checks, and the existing/fresh-database integrity checks. The source-fixture
  verifier exited 0. Both fake sources bind to loopback and the gateway remains
  disconnected from synthetic observations.
  No source credentials, raw personal fields or synthetic public projections
  are introduced. No database migration was changed in this slice.
- JSON decode benchmark smoke check on the local Windows/i5-12400 host:
  107,669 ns/op, 45,603 B/op and 1,228 allocs/op for one fixture gift. This is
  not an upstream, full-universe or production-throughput benchmark.
- Evidence: `docs/verification/2026-12-03-source-fixtures-server.txt` and
  [the checkpoint record](verification/2026-12-03-source-fixtures.md).
- Reread checkpoints: §5.1, §6.2–6.3, §7.2/§7.7, §16 and §18 after the contract
  and fixture pieces. Current Telegram docs were observed at layer 225; the
  original plan remains unchanged. See [ADR 0003](decisions/0003-source-contracts-and-fixtures.md).

## Next work, in plan order

1. Extend the recorded sanitized Telegram catalog/gift slice to the remaining
   method families and TON wire decoders. The bounded first parser and replay
   sample are built; production polling, broader compatibility fixtures and
   runtime quarantine/privacy integration remain open.
2. Complete the evidence register in [`phase-0-spikes.md`](phase-0-spikes.md).
   Authorized dedicated sessions/provider credentials are prerequisites for live
   budget measurements; do not embed credentials in this repository.
3. Extend typed event-family payloads; finish durable custody, authenticated broker
   and live privacy integration around the offline owner-encryption boundary.
   Implement transactional global sequence assignment and idempotent projections.
4. Connect observed catalog/item state to coverage, then build the Phase 1
   Typesense query/API slice behind the planned index interface.
5. Proceed to the web client after its public API/data slice exists. Keep media
   hotlink-only until rights are established. Do not promote an unmeasured custom
   index or mark Phase 0 complete before its exit criteria pass.

Plan ambiguities resolved or recorded: USD cents versus micro-dollars, null FX,
attribute ownership/kind integrity, encrypted identity references, finality event
identity, and the event-time versus ingestion-watermark snapshot question.
See the [decision records](decisions/0001-foundation.md).

## Schema-watch checkpoint verification

- Reread §16, §18.2, §20.2 and Appendix C after completing this slice. The original
  plan is unchanged. See [ADR 0004](decisions/0004-source-schema-watch.md) and
  [the runbook](../ops/runbooks/source-checks.md).
- Passed locally: Go vet and all Go tests; 21 Python tests, including real HTTP
  OpenAPI checks, synthetic sources, schema drift/error cases, protected pin paths,
  credential routing and memory-only Telegram login/logout control flow with mocks.
- Passed: actionlint v1.7.12 and offline pin verification. The live schema check
  was unchanged at `2026-12-03T07:15:10Z` with 38 selected symbols. Evidence:
  [schema report](verification/2026-12-03-telegram-schema-check.json).
- One Toncenter request from the Windows workstation returned HTTP 200 and one
  row in 465.77 ms at `2026-12-03T07:15:09Z`. Evidence:
  [connection report](verification/2026-12-03-toncenter-connection.json).
  No raw transfer/account data was saved; this is not a latency distribution,
  gift decoder, rate-tier check, provider comparison or Spike B completion.
- API credentials are in an owner-only external development file at the user's
  request. No secret values, session files or live data were copied into source,
  containers or the test server. The existing AWS secret was not overwritten;
  no cross-account IAM resources were changed.
- Telethon 1.46.0 imports and exposes the catalog request; its reported client
  layer is 233. The public schema pin has no layer field. Neither fact proves
  live client/parser compatibility. The user's terminal result at
  `2026-12-03T07:23:38Z` was `unavailable`, with zero catalog requests and
  `logout=not_needed`. The cause was not exposed by the first helper version;
  allow-listed error codes and operation stages were added, with a mock regression
  check that exception text and private values cannot enter reports. Interactive
  authorization then succeeded in the user's terminal at
  `2026-12-03T07:27:05Z`: one catalog request, 151 returned entries, 558.53 ms,
  confirmed logout. See [the user-run aggregate result](verification/2026-12-03-telegram-connection.json).
  This is one list response, not a measured full universe or sustained budget;
  the plan's 125-collection estimate is preserved pending a catalog inventory.
  Four encrypted persistent sessions are still not provisioned.
- Nightly scheduling and automatic drift-PR publication require this workflow
  on `main`. At the user's explicit request, GitHub's combined Actions PR
  creation/approval setting was enabled for `lochin-app` and this repository;
  default token permissions remain read-only. `LOCHIN_SCHEMA_AUTOPR=true` is set.
  The workflow only creates draft PRs; live drift publication is not yet verified.
- Implementation `94688ef` passed [PR #3 CI](https://github.com/falcnio/falcn/actions/runs/47057262529)
  on Windows, Ubuntu (including race detector) and the full 8-service platform.
  The diagnostic implementation `7455bdb` also passed
  [all three PR jobs](https://github.com/falcnio/falcn/actions/runs/47058171134),
  including all 21 Python contracts. Later evidence-only commits change no code;
  their current-head status is available on [PR #3](https://github.com/falcnio/falcn/pull/3).
- Server verification of `94688ef` exited 0 at `2026-12-03T07:24:08Z`: 16 Python
  source/schema tests, Go vet and Linux race tests in an isolated SDK container,
  deployed HTTP/fixture checks, existing/fresh database integrity checks and all
  eight service port bindings. See [the server log](verification/2026-12-03-schema-watch-server.txt).
  SDK mounts contained only allow-listed Go sources; no credential file was
  uploaded. No storage migration or public route changed, and no volume was reset.
- The diagnostic implementation `7455bdb` also passed all 17 source/schema Python
  checks and pin verification on the server. See [the follow-up log](verification/2026-12-03-schema-watch-update-server.txt).
  Its Go sources, public HTTP behavior and database migrations are unchanged.

## Telegram adapter checkpoint

- Reread §6.2, §7.2/§7.7, §16 and §18 for this slice. PR #3 was merged as
  `8aa6b57`; this slice targets `main`. Its schema-watch workflow was manually
  dispatched successfully after merge in [run 47061351240](https://github.com/falcnio/falcn/actions/runs/47061351240).
  The live check was unchanged; automatic publication on real drift remains untested.
- Added a constructor-ID-gated MTProto boundary for catalog and unique gifts,
  including gifts returned by a one-item resale sample. It selects fields before
  serialization, discards complete original-details attributes and never walks
  users/chats, owner/host fields, messages or document access references.
- Added a bounded three-method capture and offline replay path: catalog, one
  observed collection's resale item, then that exact item's detail. No slug
  guessing, pagination sweep, background poller, raw dump or durable event write.
- Corrected the normalized collection contract: title, issued and total remain
  required keys but may be explicitly null. `getStarGifts` stock remaining is
  not collectible issued supply; it must never become fabricated coverage.
  Existing synthetic fixtures keep their observed integer counts. No applied
  migration or gateway/public API contract is changed.
- Initial verification passed: 32 Python contracts, including real HTTP checks,
  actual SDK object shapes with synthetic private fields, CRC-checked addresses,
  malformed/unknown constructors, closed replay, hash integrity and bounded call
  flow. Go source/fake tests also passed, including nullable-fact and Python-to-Go
  replay checks. A subsequent user-run capture saved the three-method public
  sample at `2026-12-03T07:48:58Z`–`07:48:59Z`, with logout confirmed.
  Python replay and Go validation passed for that recorded sample. It contains
  151 catalog rows (all collectible issued counts unavailable) and one observed
  gift sampled through resale and exact-slug detail; it is not 151 measured
  collectible universes. The 64,026-byte bundle's record digest is
  `4950adec9829b14178b113402c7248a53444a61fd2c25f8b2efd0b0c55106c01`.
  Per-call workstation timings were 542.43 / 839.38 / 137.89 ms; these single
  samples are not a latency distribution or sustained budget.
- Remaining method families, broader recorded compatibility, sustained budgets,
  encrypted persistent sessions, runtime quarantine/event publication and the
  Phase 0 exit criteria remain open. No production ingest is claimed.
- Implementation `8c48df1` passed [PR #4 CI](https://github.com/falcnio/falcn/actions/runs/47061912243):
  Windows, Ubuntu/race and the 8-service platform. The server verifier exited 0
  at `2026-12-03T07:56:19Z`, including 28 source/schema Python tests, recorded replay,
  Go vet/race, image builds, existing/fresh database integrity and loopback checks.
  See [the server log](verification/2026-12-03-telegram-adapter-server.txt).
  No volume was reset and both applied migrations remain unchanged.
- A final privacy guard converts unexpected SDK/decoder errors into a fixed safe
  code, since their exception text can contain raw response bytes. Mock regression
  checks pass. Revision `b3a67f2` passed all 28 source/schema Python tests and the
  recorded replay on Ubuntu; see [the follow-up log](verification/2026-12-03-telegram-adapter-update-server.txt).
  Go sources, migrations and gateway behavior are unchanged by this refinement.
  [Its CI run](https://github.com/falcnio/falcn/actions/runs/47062422733) and
  [PR #4](https://github.com/falcnio/falcn/pull/4) retain implementation and
  current-head results respectively.

## Toncenter decoder checkpoint

- Reread §6.3, §7.7, §16 and §18 after the decoding slice. Original plan and
  applied migrations are preserved. See [ADR 0006](decisions/0006-toncenter-transfer-evidence.md)
  and [the runbook](../ops/runbooks/toncenter-samples.md).
- Added Go decoding and a three-request sample tool for NFT transfers, the exact
  NFT transaction and masterchain head. Only typed public asset facts are retained;
  owner/source wallets, arbitrary destinations, bodies/comments, payloads,
  metadata, address books and account state never enter fixtures.
- Inbound-message coordinate v1 uses index 0 only after binding transaction hash,
  uint64 logical time, NFT account, event time, message hash, destination match,
  TEP-62 opcode, non-bounced/non-aborted flags and explicit non-emulation.
  Finality additionally requires provider-reported masterchain inclusion. This
  is not cryptographic proof verification. Missing evidence stays null, not pending.
- Added the shared TON coordinate-ID helper without changing legacy identity.
  Tests confirm TonAPI/Toncenter identity agreement and distinct pending/final IDs.
  No canonical ownership event, global sequence or supersedes link is published;
  the encrypted ownership payload and real failover adapters remain required.
- Two recorded generic NFT samples replay. The first projection omitted the
  emulation flag, so that uncaptured field is explicitly null and coordinates /
  finality remain unavailable. No false value was guessed. The checked sample at
  `2026-12-03T12:07:04Z` contains explicit `emulated=false` and qualifies for the
  provider-reported final coordinate. Its snapshot digest is
  `7892d614950a7821f4d6909ab076ed7f5421ef6534328173a84853f6ae7b4a4a`.
  Per-call workstation times were 414.23 / 203.71 / 182.89 ms. These single samples
  do not establish latency distributions, provider budgets or gift coverage.
- Passed locally: Go vet and all Go tests; all 36 Python contracts; synthetic and
  both recorded replay fixtures. Tests cover exact uint64 strings, private-field
  omission, duplicate/case aliases, invalid JSON/ranges, missing/mismatched evidence,
  emulation, snapshot integrity, fixed credential routing, redirects, rate limits
  and cancellation. External credential loading also checks cross-volume Windows
  paths and rejects wrong-provider or ambiguous credential configurations.
- Generic NFT-to-gift mapping, sale/auction/P2P ABIs, pending streaming, TonAPI
  integration, sustained budgets, on-chain share, encrypted ownership persistence
  and all complete Phase 0 spikes remain open. No new public route is introduced.
  Implementation `ed64ba9` passed [Windows, Ubuntu/race and platform CI](https://github.com/falcnio/falcn/actions/runs/47103000038).
  Dedicated-server verification exited 0 at `2026-12-03T12:12:16Z`: 32 Python
  source/schema checks, Go vet/race, both recorded replays in a network-disabled
  SDK container, full image builds, existing/fresh database integrity and all
  eight loopback-bound services. See [the server log](verification/2026-12-03-toncenter-decoder-server.txt).
  No live credentials, wallets or message bodies were uploaded. Later evidence-only
  commits change no code; [PR #5](https://github.com/falcnio/falcn/pull/5)
  retains current-head results.

## Telegram value-info checkpoint

- PR #5 merged as `e4bf598`. Continued Phase 0 method coverage with
  `payments.getUniqueStarGiftValueInfo`; reread §6.2.1, §7.3, §16 and §18.
  Original plan is preserved. See [ADR 0007](decisions/0007-telegram-localized-value-units.md).
- Added an exact source-fiat type and a pinned, integrity-checked official table
  of 94 currency exponents. Unknown units retain integer minor-unit strings and
  null formatting. Explicit source USD can convert cents to microdollars exactly;
  other currencies receive no fabricated USD or FX value. Initial-sale Stars are
  distinct, and absent prices/counts/dates remain null rather than zero.
- Added a constructor-checked public value adapter, closed JSON Schema/Go DTO and
  opt-in four-method v2 capture/replay. Existing v1 fixtures/default three-call
  behavior remain compatible. URLs, identities and whole SDK serialization are
  excluded; login remains memory-only with logout attempted.
- The user-run capture succeeded with logout confirmed. Its value response at
  `2026-12-03T12:27:09Z` returned **UZS**, exponent 2, with floor and average
  available. The value call took 101.71 ms; this is a single workstation sample,
  not a latency distribution or polling budget. All 151 catalog entries retain
  unknown collectible issued counts. Record digest:
  `fa589031fb8082e6d0d49617a9eeab71d4c7e0da014bb3148aaa4c56a9d3c61d`.
  Python replay and Go consumer validation passed for the recorded v2 sample.
- Passed locally: Go vet and all Go tests; 43 Python HTTP/source/privacy/replay
  contracts; offline schema pin verification. Unit cases cover values beyond JS
  integer precision, 0/2/3-decimal currencies, unknown units, source USD conversion,
  mixed-case/duplicate fields, missing facts, private fields and v1/v2 compatibility.
- No new public route, applied migration, pricing model, FX feed or durable data
  publication is introduced. Auction/name families, richer resale observations,
  encrypted persistent sessions and full Phase 0 budget/coverage/ABI gates remain
  open. Implementation `4585502` passed [Windows, Ubuntu/race and full-platform CI](https://github.com/falcnio/falcn/actions/runs/47106222224).
  Dedicated-server verification exited 0 at `2026-12-03T12:31:49Z`: 39 Python
  source/schema checks, v2 recorded replay, Go vet/race in a network-disabled
  SDK container, full image builds, existing/fresh database integrity and all
  eight loopback service bindings. See [the server log](verification/2026-12-03-telegram-values-server.txt).
  No credentials or sessions were uploaded and no volume was reset. Later
  evidence-only commits change no code; [PR #6](https://github.com/falcnio/falcn/pull/6)
  retains current-head results.

## Telegram budget measurement checkpoint

- PR #6 merged as `83a51c0`. Reread plan §6.2.1–6.2.4, §16, §17.1
  and §20.2 before this Spike A slice and after implementing its bounded tool.
  The original plan and applied migrations are unchanged.
- Added a single-session, aggregate-only experiment for catalog, resale, detail
  and value info. One monotonic pacing gate spans methods and rate stages;
  default targets are 1 then 3 requests/s, 20 calls per method/rate, with a
  162-read cap including catalog/resale discovery. The callback window is 180 s;
  initial catalog discovery and interactive login/logout are outside that window.
- Every response passes the existing constructor/public-fact validators before
  counting as a success. Only counts, timings, safe errors and pin/machine metadata
  are retained. There are no gift slugs, item facts, owner/account identifiers,
  raw errors or persisted sessions in the closed report contract. Known wait
  variants preserve seconds; any wait, auth failure, timeout, schema error or
  deadline stops subsequent reads. Successful RPC percentiles use nearest rank;
  zero samples remain null. No safe rate or session count is inferred.
- Subagents independently reviewed the plan and measurement behavior and added
  offline tests. Local Go vet/tests, offline schema verification and all 60
  Python HTTP/source/privacy contracts passed, including global pacing, partial
  failures, wait variants, timeout cancellation and report consistency.
- The user-run experiment completed at `2026-12-03T12:49:47Z`: 162 reads,
  160 measured successes, no observed errors/flood waits, logout confirmed.
  The callback took 119.750 s on Windows/AMD64 with 12 logical CPUs, client layer
  233. [The closed aggregate report](verification/2026-12-03-telegram-budget.json)
  passed offline validation; SHA-256:
  `7c7b1de603e9e50cf8183598efe41944a089de9b6c0d1102f2c4ee7648a7ed28`.

  | Method | Achieved start rps at target 1 / 3 | Successful RPC p95 ms at target 1 / 3 |
  |---|---|---|
  | Catalog (conditional) | 0.992 / 2.951 | 578 / 203 |
  | Resale (first page, limit 1) | 0.872 / 1.390 | 1562 / 828 |
  | Unique gift | 0.994 / 2.828 | 391 / 375 |
  | Value info | 0.998 / 2.909 | 266 / 313 |

- Each cell summarizes only 20 calls at that rate. Sequential resale RPC latency
  prevented its target rate from being reached. No-flood observations do not
  establish Telegram's ceiling or replace the plan's sustained capacity estimates.
  One collection, one detail/value item, conditional catalog and resale pages of
  one do not model production traffic. Four dedicated encrypted sessions,
  sustained representative trials, per-account/IP limits and session-count
  decisions remain open; Spike A and Phase 0 are not complete. See
  [the runbook](../ops/runbooks/telegram-measurements.md).
- The recorded baseline used `ba03f08` and Windows' coarse `monotonic` clock
  (reported resolution 15.625 ms). A final offline subagent review observed an
  early timer wake, so that baseline is not evidence of strict inter-request
  spacing and its RPC timings are quantized. Preserved the original report.
  The tool now uses the monotonic high-resolution `perf_counter` clock and
  rechecks spacing after every wake. Deterministic early-wake tests pass;
  an eight-start Windows offline check observed a 334.175 ms minimum gap at a
  333.333 ms target, with no provider calls. No additional login or upstream
  experiment was performed to replace the baseline.
- Implementation `ba03f08` passed dedicated-server verification at
  `2026-12-03T12:49:24Z`: 56 Python source/schema contracts, v2 replay, Go vet/race
  in a network-disabled SDK container, full Docker builds, existing/fresh database
  integrity and all eight services with loopback publication. See
  [the server log](verification/2026-12-03-telegram-budget-server.txt).
  Credentials and sessions stayed on the workstation; no volume was reset.
  [Implementation CI](https://github.com/falcnio/falcn/actions/runs/47109390975)
  passed Windows, Ubuntu/race and full-platform checks. The later pacing
  correction's verification is recorded separately below.
- The pacing correction and recorded-report privacy checks passed all 62 local
  Python contracts, including the real HTTP/OpenAPI suite. Go, Docker application
  code and migrations are unchanged by this follow-up.
- Corrected implementation `c575db4` passed 58 Ubuntu source/schema contracts,
  offline report validation and an eight-start pacing check at
  `2026-12-03T12:54:43Z` (minimum gap 334.326 ms at a 333.333 ms target, no provider
  calls). See [the follow-up log](verification/2026-12-03-telegram-budget-update-server.txt)
  and [its CI results](https://github.com/falcnio/falcn/actions/runs/47110165675).
  Later evidence-only commits change no runtime code. Current-head workflow
  results remain available on the branch/PR; no complete Phase 0 claim is made.


## Observed gift chain-discovery checkpoint

- PR #7 merged as `df01112`. Reread §6.3.2–6.3.4, §7.7, §16, §18 and
  §20.2 before and after this Spike B slice. Original plan and applied migrations
  are unchanged. See [ADR 0008](decisions/0008-observed-gift-chain-binding.md)
  and [the runbook](../ops/runbooks/gift-discovery.md).
- Added offline export of one exact observed gift reference after full Telegram
  replay and resale/detail identity/address agreement. It preserves source-file,
  record and schema hashes; no new Telegram login or slug guessing is involved.
  Missing NFT addresses remain null. The Go consumer validates the closed reference.
- Added at most two fixed-provider reads for the NFT and its reported parent,
  strict returned-address binding, typed public asset/code/data hashes and exact
  indexes/logical times. Owners, arbitrary metadata, URLs and raw bodies never
  enter persisted bundles. A supplied content name is compared then discarded;
  absent name evidence remains null. No media or linked metadata is fetched.
- Live `ChillFlame-337` discovery completed at `2026-12-03T13:13:43.8829349Z`:
  both address relationships are provider-reported; calls took 409.54 / 181.37 ms.
  Name evidence is unavailable. The NFT index differs from Telegram serial 337;
  its collection reports the exact non-sequential `next_item_index="-1"` sentinel.
  Neither index is used as a supply or coverage denominator. Snapshot digest:
  `c5664b6876b7f292e9dab94858e0dc53c1ff5098e976a7b89ec235e980c0eb83`.
- The first two-call attempt stopped at the unsupported collection sentinel and
  wrote no output. Verified TEP-62, corrected the contract, added negative/sentinel
  tests, then made a separate two-call capture. No automatic retry or raw-data
  dump was used. This slice made seven live reads including the transfer below.
- Added an exact `item_address` transfer filter, checked before transaction/head
  enrichment. A three-call gift-specific sample completed at
  `2026-12-03T13:17:20.8714484Z` (421.97 / 202.32 / 160.75 ms). Explicit
  non-emulation, verified inbound coordinate 0 and provider-reported masterchain
  inclusion qualify for candidate final identity; this publishes no ownership
  event. Snapshot digest:
  `9bd8205fbdcb76ddfb1720886960af1d9ad03db36430c7d3a8ca77bae9d0f7f8`.
  Fixture checks link reference, discovery and transfer to the same NFT/parent.
- Three focused subagents implemented/reviewed the bridge/CLI, schema and Go
  tests. Checks cover uint256 precision, -1 semantics, source provenance,
  duplicate/case aliases, nullable evidence, dropped identities/metadata,
  mismatch stopping, zero/one/two-call bounds, 429s and cancellation. The latter
  caught a context boundary issue; the shared HTTP client now checks cancellation
  before transport and before consuming a successful response.
- Local Go vet/tests, the real HTTP/source contracts and offline schema checks
  passed; the completed Ubuntu/Docker verification is recorded below.
  Single-call timings are not distributions or rate budgets. No database write,
  new public route, approved ABI, general name-to-slug parser, independent
  collection-member proof, on-chain share or production freshness is claimed.
  Provider comparison, sale/auction/P2P decoding and remaining Spike B/Phase 0
  gates remain open. Credentials stay outside the source and containers.
- Final evidence-integrity review added same-buffer source hashing/parsing, so
  replacing a path between reads cannot split provenance from facts. Go and JSON
  Schema replay also enforce matching recorded/synthetic labels in the bundle
  and its reference. Deterministic file-replacement and relabeling regressions
  pass. All 80 local Python contracts and final Go vet/tests pass; the recorded
  provider fixtures are unchanged and no extra live requests were made.
- Corrected implementation `580fc3c` passed dedicated-server verification at
  `2026-12-03T13:25:36Z`: 76 Python source/schema contracts, Go vet/race, both
  recorded replays in a network-disabled SDK container, full Docker image builds,
  existing/fresh database integrity and all eight loopback-bound services.
  See [the server log](verification/2026-12-03-gift-discovery-server.txt) and
  [implementation CI](https://github.com/falcnio/falcn/actions/runs/47115364396).
  No credentials/sessions were uploaded, no data volume was reset and the applied
  migrations remain unchanged. Later evidence-only commits change no runtime code;
  branch/PR checks retain the final-head results.


## Gift membership getter checkpoint

- PR #8 merged as `66fd8dd`. Reread plan §6.3.2, §6.3.4, §16, §18 and §20.2
  before and after adding the bounded contract check. The CLI validates an
  existing discovery bundle, fetches the Toncenter masterchain head and requests
  both TEP-62 getters at the selected height. The collection call requires the
  direct item's initialization, exact uint256 index and parent address to agree
  with the saved evidence. Mismatch and unavailable states remain distinct.
- The [recorded validation](../tests/recorded/gift-membership/2026-12-04-ChillFlame-337.json)
  completed at `2026-12-04T01:45:24.1817674Z`. Both getters returned exit code 0
  and agreed on `ChillFlame-337` at requested masterchain height `109537395`.
  Three HTTP calls took 417.07 / 175.00 / 166.16 ms. Snapshot SHA-256:
  `1a0a687e4c07701c4d97cb1a3cc9bbb7b2e25f32a1bcc0e99cbdbd71cf9d29ad`.
  This single workstation sample supplies a replay fixture and no rate estimate.
- The provider executes getters. Independent execution and cryptographic proof
  verification remain open. A closed projection keeps only the prior public
  discovery bundle, head, exact index and asset addresses, exit codes and call
  timings. Raw TVM stacks, owners and content stay in memory and are discarded.
  No media fetch, database write or new public route is involved. See
  [ADR 0009](decisions/0009-gift-membership-getters.md) and
  [the runbook](../ops/runbooks/gift-membership.md).
- Spike B remains open for broader name mapping, provider comparison and limits,
  sale/auction/P2P ABIs and measured on-chain share. The original plan and applied
  migrations remain unchanged.
- Revision `dc2d16e` passed local Go vet/tests and all 82 Python contracts.
  Subagent checks cover exact address cell decoding, matching request heights,
  malformed or failing getter results, early stops and recorded replay.
  The dedicated Ubuntu stack passed 78 source/schema contracts, Go vet/race,
  discovery and membership replay, Docker builds, database integrity and all
  eight loopback service bindings at `2026-12-04T01:49:45Z`. The runner used only
  public fixtures. See [the server log](verification/2026-12-04-gift-membership-server.txt).

## Telegram release-auction aggregate checkpoint

- Read the complete plan, sections 0–22 and appendices A–F, inspected the clean
  checkout at `0dbf2ba`, and ran the existing baseline before continuing Phase 0.
  Reread §6.2.1, §6.5, §7.7, §16, §18 and §20.2/§20.4 after the implementation.
  The original plan and applied migrations are unchanged. Corrected the outdated
  summary above: a bounded budget baseline exists, but sustained capacity and
  all complete Phase 0 gates remain open.
- Added constructor-checked release-auction aggregate selection, a closed
  JSON Schema/Go consumer and three synthetic SDK-shaped replay fixtures.
  Bidder identities, personal bid/recipient state, users/chats, per-bid dates,
  URLs and artwork are never traversed or retained. Whole Stars remain exact
  decimal strings, including values above JavaScript's integer precision.
  Absent finished counts remain null, distinct from observed zero.
- Preserved active/pending, finished and conditional-response semantics.
  `not_modified` provides no replacement facts or freshness assertion; older
  active responses remain evidence, without applying a cache transition.
  Round records preserve segments and extensions, and bid levels preserve
  sparse positions. Auction counts do not become supply/coverage or mint facts.
  See [ADR 0010](decisions/0010-telegram-auction-aggregates.md).
- Added a separate ten-symbol official schema pin/watch and opt-in capture.
  Existing gift/value pins and fixtures are preserved. A capture makes one
  catalog read and at most one auction request; unknown candidates make no
  auction call. It has a finite deadline, no automatic retry, external
  credentials and memory-only sessions with logout attempted. No live auction
  sample or new login was performed. See [the runbook](../ops/runbooks/telegram-auctions.md).
- Final local Go vet/unit checks and all 95 Python contracts passed, including
  the real HTTP/OpenAPI suite. Both schema pins verify offline. Actionlint
  v1.7.12, YAML parsing and whitespace checks passed. A short auction JSON fuzz
  smoke run completed 324,952 executions without failure; it is not a sustained
  fuzz campaign. Offline active-fixture replay averaged 0.073–0.079 ms per replay
  across five batches of 1,000 on Python 3.12.10 / Windows AMD64 / 12 logical
  CPUs. This measures one synthetic in-memory replay, not source/API latency.
- No public route, storage write, event publication, persistent encryption,
  subscription/poller, production telemetry or MVP readiness is introduced.
  Live auction compatibility, Fragment/name methods, broader TON contracts,
  encryption/privacy lifecycle and the remaining Phase 0 spikes are still open.
- Dedicated Ubuntu verification exited 0 at `2026-12-04T02:11:39Z` for the
  allow-listed archive recorded in [the evidence](verification/2026-12-04-telegram-auctions.md).
  All 95 contracts, including real HTTP/OpenAPI, passed on the host with a
  temporary public Go SDK. A network-disabled SDK container passed Go vet and
  Linux race checks using source-only read-only mounts. Docker builds, existing
  and fresh-database integrity, deployed fixtures and all eight loopback-bound
  services passed. See [the server log](verification/2026-12-04-telegram-auctions-server.txt).
  No credentials/sessions were uploaded, no volumes were reset and temporary
  SSH-key/SDK copies were removed. Later documentation changes add evidence only.

## Fragment purchase boundary checkpoint

- Read the complete requirements plan and the current progress/spike registers
  before continuing from the dirty `0dbf2ba` checkout. Preserved the pre-existing
  release-auction work. The baseline passed Go vet/unit checks and all 95 Python
  contracts before the next method-family slice.
- Reread §6.2.1, §6.6, §7.2–7.3, §16, §18 and §20.2/§20.4 after implementation.
  Added constructor-checked `fragment.getCollectibleInfo` request/response
  selection, a closed normalized JSON Schema/Go consumer, three synthetic
  SDK-shaped fixtures and an offline-only replay CLI. The existing schema pin
  already covers all four used symbols and remains unchanged. See
  [ADR 0011](decisions/0011-fragment-purchase-facts.md) and
  [the runbook](../ops/runbooks/telegram-collectibles.md).
- Fiat and crypto amounts preserve exact nonnegative signed-64 integer strings.
  Fiat uses the existing integrity-checked exponent registry. Crypto names stay
  as supplied; scale and formatted value are null even for TON. No GRAM alias,
  FX conversion, current listing or ownership is inferred. Historical purchase
  time stays distinct from observation time. Missing/unsupported facts fail
  closed rather than becoming observed zero.
- SDK URLs, owners, profile/account data and whole-object serialization are
  never traversed. Replay accepts only explicitly synthetic bundles; there is
  no live capture/login path. Request context supplies the identifier because
  the response does not echo it. This is parser consistency evidence, not an
  independently verified chain sale or visibility/coverage proof.
- Local final Go vet/unit checks and all **105 Python contracts** passed,
  including real HTTP/OpenAPI. Both protocol pins verify offline; formatting,
  whitespace, unchanged-plan and unchanged-migration checks passed. A short
  two-worker JSON fuzz smoke test completed 2,179 executions without failure.
  Synthetic in-memory replay averaged 0.0486–0.0695 ms across five batches of
  1,000 on Windows AMD64 / Python 3.12.10 / 12 logical CPUs. This measures one
  offline fixture and supplies no upstream latency, polling budget or SLO.
- No public route, storage write, event publication, production poller or
  live personal data is introduced. Encryption/key lifecycle, public-visibility
  policy, live Fragment/auction compatibility, broader TON contracts and all
  remaining Phase 0 exit gates remain open. Original plan and applied migrations
  are unchanged. Dedicated-server results are recorded in
  [the verification evidence](verification/2026-12-04-telegram-collectibles.md).
- Dedicated Ubuntu verification exited 0 at `2026-12-04T12:00:52Z`: all 105
  contracts including real HTTP/OpenAPI, three offline replays, Go vet/race in a
  network-disabled SDK container, Docker builds, existing/fresh database checks
  and all eight loopback-bound services passed. Source archive/file hashes were
  verified. No keys, sessions or live personal data were uploaded; no volume was
  reset. The temporary SDK/key copies were removed. See
  [the server log](verification/2026-12-04-telegram-collectibles-server.txt).

## Private owner encryption boundary checkpoint

- Continued from the verified auction/Fragment worktree without discarding its
  changes. Reread plan §6.2.2, §7.5/§7.7, §8.8, §15.6, §16, §18 and
  §20.2/§20.4 before/after this bounded Phase 0 privacy slice. Original plan,
  recorded source fixtures, protocol pins and applied migrations are unchanged.
- Added `libs/privacy`: a typed owner/host identity, standard-library AES-256-GCM
  with generated nonces, authenticated environment/subject/key/schema binding,
  bounded closed storage envelope and explicit owner view. Plain identity/key
  objects refuse JSON and redact fmt/slog output. Original gift details, bidders,
  phones, sessions and arbitrary payloads have no accepted fields.
- Added the external broker-only custody contract: independent subject keys,
  durable atomic seal permits, retained read generations, key leases and
  irreversible subject tombstones. The only backend is random and ephemeral in
  Go test files. No durable KMS integration, sidecar endpoint, key provisioning,
  database writer or live source is enabled. Go memory clearing is best effort;
  durable deletion/backup erasure and prior plaintext disclosures are not proven.
- Default history/export projection returns redacted/null personal fields
  without consulting custody. Explicit approved disclosure requires caller
  visibility/entitlement checks. Missing/deleted keys, custody failure or invalid
  authenticated payload returns unavailable/null; no fallback uses cached
  plaintext or silently creates a replacement key. These are tested library
  behaviors, not connected public history/snapshot endpoints.
- Added the internal JSON Schema, three structural/redacted fixtures and six
  Python contracts. The zero-filled ciphertext fixture deliberately cannot be
  decrypted. Actual crypto tests create disposable synthetic keys in memory.
  Tests cover nonce randomization, ciphertext/AAD tampering, retained rotations,
  multi-generation deletion, subject isolation, concurrent seal quotas, deletion
  leases, cancellation, provider failures and private/duplicate/alias JSON.
- Local Go vet/unit checks and all **111 Python contracts**, including real
  HTTP/OpenAPI, passed. Both source pins verify offline. Privacy statement
  coverage is 91.6%. A short two-worker fuzz smoke test completed 151,952
  executions without failure. The 200-iteration synthetic in-process protect/
  approved-project benchmark measured 27,016 ns/op, 8,253 B/op and 128 allocs/op
  on Windows AMD64 / Intel i5-12400 / 12 logical CPUs. Remote custody, disk,
  production concurrency and SLOs are unmeasured.
- See [ADR 0012](decisions/0012-private-owner-encryption-boundary.md),
  [the runbook](../ops/runbooks/private-identities.md) and
  [verification evidence](verification/2026-12-04-private-owner.md).
  Durable custody/KMS, authenticated broker deployment, consent/public visibility,
  session encryption, revocation through caches/exports and legal/restore drills
  remain required before live personal data. Phase 0 is still open.
- Dedicated Ubuntu verification exited 0 at `2026-12-04T12:20:29Z`: all 111
  contracts with real HTTP/OpenAPI, Go vet/race in a network-disabled SDK
  container, full Docker builds, existing/fresh database checks and all eight
  loopback-bound services passed. Archive/file hashes were verified, live keys
  and sessions were not uploaded and no volume was reset. Temporary SDK/key
  copies were removed. See
  [the retained server output](verification/2026-12-04-private-owner-server.txt).

## Crypto-news, patch and transport checkpoint

- The user requested current encryption-news research while continuing Phase 0.
  Reviewed accessible primary NSA/vendor/NIST/Go/OpenSSH sources dated or current
  on 2026-12-04. The separate theoretical lattice research and migration/privately
  disclosed-discovery announcements are distinguished in
  [the news review](security/2026-12-04-crypto-review.md). Inaccessible linked PDFs
  are explicitly not counted as fully read. The original plan is unchanged.
- Reread plan §5.1, §6.3.1, §15.6, §16.2–16.4, §18 and §20.2/§20.4.
  Raised the module minimum, Docker builder and CI from Go 1.26.5 to **1.26.11**,
  the maintained 1.26 patch observed in official release/download metadata.
  Added pinned `govulncheck` v1.10.0 to CI/developer checks. Old verification
  records retain their actual compiler versions. No global workstation Go/SSH
  configuration was changed; Go's toolchain selection fetched the project SDK.
- The Go Toncenter client now owns verified TLS 1.3 transport and keeps standard
  Go key-exchange defaults. Loopback tests observe actual X25519MLKEM768 and
  verified chains, reject TLS 1.2/untrusted roots/wrong hostnames, distinguish
  classical TLS 1.3, and prevent mutable global transport from weakening a new
  client. CLI factory injection keeps missing-prerequisite capture offline.
- All local Go vet/unit and **111 Python contracts**, including real HTTP/OpenAPI,
  passed on Go 1.26.11. Both protocol pins, actionlint v1.7.12, formatting and
  whitespace checks passed. The Windows `govulncheck` run reported no known
  vulnerabilities with database metadata dated `2026-11-24T15:56:00Z`; it does
  not replace current cryptographic research or an independent audit. See
  [the retained Windows commands/results](verification/2026-12-04-crypto-update-windows.txt).
- The existing Git OpenSSH 10.2p1 negotiated
  `sntrup761x25519-sha512@openssh.com` with the authorized test server using a
  hybrid-only KEX option and strict known-host verification. Host authentication
  was `ssh-ed25519` and remains classical. No daemon/authentication key was
  changed. [Only safe negotiation metadata](verification/2026-12-04-crypto-update-ssh.json)
  is retained; the full debug log and private key stay outside source/containers.
- Added [ADR 0013](decisions/0013-crypto-patch-and-transport.md) and
  [the crypto inventory](security/cryptography-inventory.md). AES-GCM payloads,
  source observation formats, recorded fixtures and applied migrations are
  unchanged. Actual provider/origin negotiation, Python/Telegram cryptography,
  PQ authentication, durable KMS/broker/session integration and Phase 0 exit
  gates remain open. See [current verification evidence](verification/2026-12-04-crypto-update.md).
- Dedicated Ubuntu verification exited 0 at `2026-12-04T12:44:49Z` on Go
  1.26.11: Linux govulncheck found no known vulnerabilities in its recorded
  database, all 111 HTTP/source/privacy contracts and network-disabled Go
  vet/race checks passed, and patched Docker builds, existing/fresh database
  checks and all eight loopback services passed. Archive/file hashes were
  verified. Hybrid-only SSH/SCP retained host verification; credentials and full
  SSH debug output were not uploaded. Temporary SDK/key/debug/package copies
  were removed. See [the server log](verification/2026-12-04-crypto-update-server.txt).

## Indexed fixed-price contract facts checkpoint

- Reread plan §6.3, §7.3/§7.7, §16, §18 and §20.2/§20.4. Continued Spike B
  with a bounded source-contract foundation; the original plan and applied
  migrations are unchanged. Official endpoint documentation supplies the request
  shape/response example. A compatible provider documents the kind/completion
  semantics; upstream schema retrieval and live compatibility remain unavailable.
- Added an explicit contract/NFT binding, strict privacy projection, closed JSON
  Schema, four synthetic fixtures and offline replay. An opt-in capture makes
  one fixed-origin request, with existing TLS/timeout/size limits, no redirect
  or retry, and no raw response persistence. Sellers, owners, bidders, fee
  recipients, nested metadata and media never enter the retained projection.
- Prices remain exact source integer strings; unit/scale, currency and FX are
  unverified. Source zero/false/null stay distinct. Complete contracts expose
  `complete_outcome_unavailable`, and empty results remain unavailable without
  removing listings. No approved ABI, active listing, sale, ownership event,
  transaction/message identity, finality or freshness is inferred.
- Windows Go vet/unit checks and all **116 Python contracts**, including real
  HTTP/OpenAPI, passed. Both schema pins and formatting/whitespace checks passed.
  Toncenter package coverage is 90.7%. Govulncheck v1.10.0 found no known
  vulnerabilities in its database dated `2026-11-24T15:56:00Z`.
- The 200-iteration Windows synthetic decoder benchmark measured 78,502 ns/op,
  33,944 B/op and 874 allocs/op. It measures no provider/network/storage latency.
  The short two-worker bundle fuzz smoke test passed with only 4 executions;
  substantive fuzz coverage and production concurrency are unmeasured.
- See [ADR 0014](decisions/0014-indexed-sale-facts.md),
  [the runbook](../ops/runbooks/toncenter-sales.md) and
  [verification evidence](verification/2026-12-04-toncenter-sales.md).
  Dedicated Linux/Docker verification exited 0 at `2026-12-04T13:16:59Z`:
  180 source-file hashes, all 116 contracts, four offline CLI replays, Go
  vet/race in a network-disabled SDK container, Docker builds, existing/fresh
  database integrity checks and all eight loopback services passed. The remote
  SDK/package copies and local temporary key/package were removed; no volume
  was reset. Live fixtures, approved
  code hashes/ABIs, lifecycle/currency evidence, auctions/telemint/P2P and all
  remaining Spike B/Phase 0 exit gates remain open.

## Indexed Getgems auction facts checkpoint

- Reread plan §6.3/§6.5, §7.3/§7.7, §16, §18 and §20.2/§20.4 before and
  after this source-contract slice. Original requirements and applied migrations
  are unchanged. The official endpoint request and compatible-provider auction
  shape were reviewed; upstream schema pinning, approved ABI/code hashes and
  live Toncenter compatibility remain unverified.
- Added a separate closed indexed-auction model/schema and six explicitly
  synthetic fixtures: not-ended, ended, raw-cancelled, observed-zero, unknown
  and empty. Optional flags, source timestamps and exact integer bid strings
  preserve false/zero/null. Bidder, owner/seller and fee-recipient identities,
  arbitrary NFT metadata, address books and media are excluded before persistence.
- Provider end/cancel flags and deadlines remain independent observations;
  winners, bid counts, settlements, refunds, cancellation events, active status,
  transaction/message identity, finality and freshness are not inferred. An
  empty lookup cannot remove an existing listing/auction. Units/scale, fees,
  next-bid arithmetic and FX remain unverified. No canonical event is published.
- Paired opt-in CLI flags allow one fixed-origin bounded read. Offline replay
  runs before credentials/client construction and reports zero source requests.
  Existing TLS, byte/time bounds and safe failures remain in force; no retry,
  redirect, bidder lookup or polling is added.
- Local Go vet/unit checks and all **122 Python contracts**, including real
  HTTP/OpenAPI, passed. Both source pins, formatting and whitespace checks passed.
  Toncenter package coverage is 91.3%. Govulncheck v1.10.0 found no known
  vulnerabilities in its recorded `2026-11-24T15:56:00Z` database.
- The Windows 200-iteration synthetic decoder benchmark measured 124,134 ns/op,
  44,079 B/op and 1,184 allocs/op. The bounded two-worker fuzz smoke test passed
  with 60,787 executions. Network/storage/production latency is unmeasured.
- See [ADR 0015](decisions/0015-indexed-auction-facts.md),
  [the runbook](../ops/runbooks/toncenter-auctions.md) and
  [verification evidence](verification/2026-12-04-toncenter-auctions.md).
  Dedicated Linux/Docker verification exited 0 at `2026-12-04T13:35:06Z`:
  194 source-file hashes, all 122 contracts, six offline CLI replays, Go
  vet/race in a network-disabled SDK container, Docker builds, existing/fresh
  database checks and all eight loopback services passed. Temporary local key,
  packages and public SDK copies were removed; no volume was reset. Live
  fixtures, ABI/lifecycle evidence, telemint/P2P and remaining Spike B/Phase 0
  exit gates stay open.

## Indexed telemint asset facts checkpoint

- Reread plan §6.3/§6.6, §7.2–7.3/§7.7, §16, §18 and §20.2/§20.4 before
  and after this slice. Requirements/applied migrations are unchanged. Reviewed
  the official endpoint, compatible-provider fields and first-party telemint
  README/TL-B. Public API revision lookup was unavailable; no immutable source
  pin, approved deployed ABI/code hash or live compatibility is claimed.
- Added separate NFT-as-auction/type/name binding, closed typed/JSON contracts
  and six synthetic replay variants. Returned contract and NFT must both match;
  canonical source names must match explicit request context. Numeric username
  text cannot infer number-collection membership. Missing names remain null.
- Exact bid/min/max/initial-min strings and string-valued uint32 bid timestamps
  preserve source precision and observed zero. Raw deadlines use the provider's
  nonnegative int32 range. Unavailable facts, elapsed deadlines and bids cannot
  establish ownership/assignment, active/sold state, winner, bid count, finality
  or freshness. Currency/scale, fees/FX and collection/Fragment authority are
  unverified. No canonical event is written or existing state removed.
- Bidder, beneficiary, royalty-recipient, owner and profile identities, nested
  NFT metadata, address books and bodies are excluded before persistence. No
  account linking, metadata/media fetch, redirect, retry or polling is added.
  Three opt-in flags gate one fixed-origin read; offline replay constructs no
  client and reports zero source requests. Live source calls were not made.
- Go vet/unit and all **128 Python contracts**, including real HTTP/OpenAPI,
  passed locally. Both protocol pins, formatting and whitespace checks passed.
  Toncenter package coverage is 91.8%. Govulncheck v1.10.0 found no known
  vulnerabilities in its database dated `2026-11-24T15:56:00Z`.
- The 200-iteration Windows synthetic benchmark measured 115,480 ns/op,
  42,727 B/op and 1,143 allocs/op. The two-worker fuzz smoke run passed with
  only 600 executions; sustained fuzz coverage and production/provider/network/
  storage latency remain unmeasured.
- See [ADR 0016](decisions/0016-indexed-telemint-facts.md),
  [the runbook](../ops/runbooks/toncenter-telemint.md) and
  [verification evidence](verification/2026-12-04-toncenter-telemint.md).
  Dedicated Linux/Docker verification exited 0 at `2026-12-04T13:54:17Z`:
  208 source-file hashes, all 128 contracts, six offline CLI replays, Go
  vet/race in a network-disabled SDK container, Docker builds, existing/fresh
  database checks and all eight loopback services passed. Temporary local key,
  packages and public SDK copies were removed; no volume was reset. Live
  fixtures, deployed ABI/lifecycle evidence, P2P and remaining Spike B/Phase 0
  exit gates stay open.

## Pinned TON ABI reference and numeric getter checkpoint

- Reread plan §6.3, §7.3/§7.7, §16, §18.2 and §20.2/§20.4 before/after the
  slice. Requirements and applied migrations are unchanged. Public Git resolved
  official TON catalog revision `7dc57067d85c95dc25c09ccaaf108eaba62f6303`;
  metadata, two interfaces and MIT license were fetched at that immutable revision.
  Their exact byte hashes are pinned. Earlier retrieval limitations remain in
  historical evidence; this successful reference retrieval does not prove deployment.
- Added an offline integrity/metadata/layout verifier to CI and immutable
  embedded Go catalog lookup for two families/three hashes. Go requires the
  compiled pin digest and source-file hashes. Rehashed private-slot/numeric/
  error-code drift fails selected-layout checks. Unknown hashes fail closed.
- Added numeric `get_telemint_auction_state` projection and six synthetic replay
  variants. Bidder slot zero is never decoded/retained. Bids/minimums remain
  exact unsigned 120-bit strings; zero and raw uint32 sentinels stay distinct
  from missing fields. Failures keep null numeric facts. No-auction exit 219
  is not a removal event. No winner, settlement, active status or finality is inferred.
- Inputs can be synthetic or unattributed, never labelled recorded/live by this
  boundary. Deployment verification must be false and outcome unavailable.
  No account/height/code proof, live RPC, event write, public route, owner/profile
  link, metadata/media request or source credential is introduced.
- Go vet/unit and all **135 Python contracts**, including real HTTP/OpenAPI,
  passed locally. TON/Telegram offline verifiers, formatting, whitespace and
  actionlint v1.7.12 passed. Toncenter package coverage is 91.7%. Govulncheck
  v1.10.0 found no known vulnerabilities in its `2026-12-04T21:12:45Z` database.
- The 200-iteration Windows synthetic benchmark measured 39,940 ns/op,
  16,040 B/op and 433 allocs/op. A two-worker fuzz smoke run passed with 69,672
  executions. Production/provider/network/storage latency remains unmeasured.
- See [ADR 0017](decisions/0017-ton-abi-reference-and-getter.md),
  [the runbook](../ops/runbooks/ton-abi-getters.md) and
  [verification](verification/2026-12-05-ton-abi-getter.md).
  Dedicated Linux/Docker verification exited 0 at `2026-12-05T02:58:10Z`:
  230 source-file hashes, TON/Telegram offline verifiers, all 135 contracts,
  six offline getter replays, Go vet/race in a network-disabled SDK container,
  Docker builds, existing/fresh database checks and all eight loopback services
  passed. Temporary key/package/public SDK copies were removed; no volume was
  reset. Deployed code/proof, live compatibility, full ABI/event decoding, P2P
  and Phase 0 exit gates remain open.

## Provider block-bound account-code checkpoint

- Reread plan §6.3, §7.2–7.3/§7.7, §16, §18 and §20.2/§20.4 before/after
  this slice. Requirements and applied migrations are unchanged. Reviewed the
  official Toncenter v2 account-info, TON cells/BOC/library documentation and
  canonical BOC TL-B. See [ADR 0018](decisions/0018-provider-block-code-evidence.md)
  and [the runbook](../ops/runbooks/ton-account-code.md).
- Added bounded representation hashing for ordinary level-zero and exact type-2
  library cells, with 32 independent `@ton/core` 0.63.1 vectors. Byte/cell/depth
  limits, verified optional index/CRC, forward-only reachable graphs and rejection
  of unsupported exotic/cache/level forms fail closed. The public code-only
  fixture's root hash is distinct from its contained library target; libraries
  are never fetched or resolved. No runtime dependency was added.
- Capture makes two fixed-origin reads, binds account/seqno request context to
  exact returned masterchain block coordinates and retains only typed code facts.
  Raw code, storage/data, balances, transactions and owner/bidder identities are
  dropped. Missing flags/code stay unavailable; unrecognized hashes stay explicit.
  No weaker fallback, polling, public route or canonical event is introduced.
- One public NFT listed in the pinned catalog matched block **109766643** and a
  catalog code hash at `2026-12-05T03:23:33.6484846Z`. Six synthetic states and
  this normalized recorded sample replay offline. Provider agreement does not
  prove account identity, state, consensus, library execution or deployment;
  `deployment_verified=false` and `outcome=unavailable` remain mandatory. Replay
  validates normalized integrity, not authenticity or the discarded BOC bytes.
- Windows Go vet/unit and all **142 Python contracts**, including real HTTP/
  OpenAPI and recorded-sample schema checks, passed. Toncenter package coverage
  is 91.8%. The 200-iteration shared-DAG hash benchmark measured 943.5 ns/op,
  752 B/op and 11 allocs/op. A five-second two-worker fuzz smoke run passed with
  102,671 executions; provider/storage latency and production throughput remain
  unmeasured. Dedicated Linux/Docker verification is recorded in
  [the evidence report](verification/2026-12-05-ton-code.md).
- Dedicated verification exited 0 at `2026-12-05T03:31:59Z`: 251 source-file
  hashes, offline TON/Telegram pins, all 142 contracts, seven offline code replays,
  Go vet/race in a network-disabled SDK container, Docker builds, existing/fresh
  database checks and all eight loopback services passed. Govulncheck v1.10.0
  found no known vulnerabilities in its `2026-12-04T21:12:45Z` database.
  Temporary local key/package/oracle and remote package/SDK copies were removed;
  no data volume was reset. Cryptographic proof, live auction getters, full
  ABI/lifecycle/P2P decoding and remaining Spike B/Phase 0 exit gates stay open.

## Block-bound numeric auction getter capture checkpoint

- Reread plan §6.3, §7.3/§7.7, §16, §18 and §20.2/§20.4 before/after
  this slice. Original requirements and applied migrations are unchanged.
  Reviewed the official `runGetMethod` request/response contract. See
  [ADR 0019](decisions/0019-block-bound-auction-getter.md) and
  [runbook](../ops/runbooks/ton-auction-capture.md).
- Added opt-in capture that reuses the two-read code boundary, skips the getter
  for missing/inactive/suspended/unrecognized code, and otherwise makes exactly
  one read-only fixed-method call at the same account/masterchain sequence.
  The getter must return the same workchain/shard/sequence/root; present file
  hashes must not contradict. Mismatch or malformed output fails without a
  fallback, retry, polling or extra enrichment. No library is fetched.
- Only numeric stack slots 1–4 enter typed output; bidder slot zero is never
  decoded/hashed/persisted. Exact uint120 strings and raw uint32 sentinels remain.
  Failed getters keep null numeric fields. Exit 219 cannot establish a sale,
  winner, cancellation, active state or listing removal. No event or route is added.
- Added closed Go/JSON bundle contracts, nested code/dataset/digest checks and
  nine synthetic two/three-call variants. Offline replay creates no client or
  credential read. Public addresses/hashes are omitted from CLI summaries;
  raw code/stack/storage, transactions and all bidder/original personal fields
  are excluded from saved records. Digests provide integrity, not authenticity.
- One bounded public catalog NFT sample at block **109769577**, completed
  `2026-12-05T03:43:17.3420059Z`, returned exact code/getter block agreement and
  exit **219**. The normalized record replays with zero source requests. Numeric
  values stay null, `deployment_verified=false` and `outcome=unavailable`.
  Successful live numeric output, other families and cryptographic proof remain open.
- Go vet/unit and all **149 Python contracts**, including actual HTTP/OpenAPI,
  passed locally. Toncenter package coverage is 92.0%. TON/Telegram pins and
  whitespace checks passed. Govulncheck v1.10.0 found no known vulnerabilities
  using database `2026-12-04T21:12:45Z`. The 200-iteration synthetic Windows
  benchmark measured 129,866 ns/op, 43,051 B/op and 1,269 allocs/op. A bounded
  two-worker fuzz smoke run passed with 20,814 executions. Sustained fuzz coverage,
  source/storage latency and production throughput remain unmeasured. Dedicated
  Linux/Docker results are in [verification](verification/2026-12-05-ton-auction-capture.md).
- Dedicated verification exited 0 at `2026-12-05T03:49:38Z`: all 270 source-file
  hashes, offline verifiers, 149 contracts, ten CLI replays, Go vet/race in a
  network-disabled SDK container, Docker builds, existing/fresh database checks
  and all eight loopback services passed. Temporary local key/package and remote
  package/SDK copies were removed; no volume was reset. Successful live numeric
  output and all remaining Spike B/Phase 0 gates stay open.

## Bounded Toncenter/TonAPI comparison checkpoint

- Reread plan §6.3.1, §16, §18 and §20.2/§20.4 before/after this slice;
  original requirements/applied migrations are unchanged. The user-supplied
  TonAPI key is in a separate external owner-only file. The existing Telegram/
  Toncenter configuration was not modified. No key was placed in shell arguments,
  repository source, reports, archives or containers. See
  [ADR 0020](decisions/0020-bounded-provider-block-comparison.md) and
  [runbook](../ops/runbooks/ton-provider-comparison.md).
- Added a closed Python/JSON comparison boundary: two sequential provider heads
  and one lookup at the lower head's height, maximum three requests, 4.2-second
  pacing, verified TLS 1.3, fixed origin/operation/auth routing, byte/timeout limits
  and no retries/redirects. First error stops capture; partial failure records
  preserve actual counts. No account/NFT/event data or production failover is added.
- The first live v3 read returned HTTP 200 but failed strict projection because
  v3 uses a hex shard and v2 uses signed decimal. The unavailable record is
  retained. One additional public-header format diagnostic confirmed the exact
  forms; the corrected decoder has operation-specific regression tests. The new
  successful capture was separate, not an automatic retry or overwritten record.
- The corrected three-read sample completed `2026-12-05T04:03:18.420041Z`:
  Toncenter/TonAPI agreed on root/file hashes at **109772527**. TonAPI requests
  carrying the supplied Bearer header returned 200; public methods do not prove
  account tier or key scope. Head observations were 4.74 seconds apart, so their
  +12 sequence delta cannot establish lag/freshness or rank providers. Five total
  live reads include the initial failed request and diagnostic.
- Seven synthetic cases plus two normalized recorded runs replay without source
  requests or credential reads. Original bodies, creator/owner/bidder identities,
  balances, code/BOC and keys are excluded. Replay checks closed shape, exact call
  flow, common/requested height, times, hashes, derived facts and snapshot digest.
  `chain_verified=false` is mandatory; unsigned integrity is not authentication.
- Go vet/unit and all **160 Python contracts**, including real HTTP/OpenAPI,
  passed locally. TON/Telegram pins, formatting and whitespace checks passed.
  Govulncheck v1.10.0 found no known vulnerabilities using database
  `2026-12-04T21:12:45Z`. Single request timings are observations only, not
  percentiles, safe limits or sustained provider measurements. Dedicated
  Linux/Docker results are in [verification](verification/2026-12-05-ton-provider-comparison.md).
- Dedicated verification exited 0 at `2026-12-05T04:10:39Z`: 286 source-file
  hashes, offline TON/Telegram pins, 160 contracts, nine offline CLI replays,
  Go vet/race in a network-disabled SDK container, Docker builds, existing/fresh
  database checks and all eight loopback services passed. Temporary SSH key,
  package and SDK copies were removed; provider keys remain only in protected
  external files. No data volume was reset. Sustained provider budgets, full
  source/contract coverage and remaining Spike B/Phase 0 gates remain open.

## Alternating provider head measurement checkpoint

- Reread plan §6.3.1/§6.3.5, §16, §18 and §20.2/§20.4 before/after this
  slice. Requirements and applied migrations remain unchanged. Reviewed TonAPI's
  current rate/authentication documentation. See
  [ADR 0021](decisions/0021-bounded-provider-head-series.md) and
  [runbook](../ops/runbooks/ton-provider-series.md).
- Added an opt-in 2–12-round measurement with a hard 24-request maximum.
  Each round reads both fixed public head endpoints and alternates first provider.
  Existing TLS 1.3, byte/timeout limits and credential routing are reused. All
  requests wait 4.2 seconds after the prior response, including between rounds.
  First source error/429 stops the run; no retry, redirect, concurrency, rate
  increase, scheduler, production failover, account lookup, event or route is added.
- Closed Python/JSON contracts retain planned budget, exact calls/window and
  derived per-method counts/nearest-rank statistics. Failed calls are excluded
  from successful timing samples; absent samples stay null. Head regressions
  remain observations without freshness/fork inference. Replay checks schema,
  alternating order, budget, first-error stop, UTC window/pacing, summaries and
  digest, with zero source requests and no credential reads. The inherited call
  contract is checked against its source schema to detect drift.
- Five synthetic cases and one recorded series replay. The live run completed
  12 rounds/24 valid HTTP 200 requests, from `2026-12-05T05:30:31.422339Z` to
  `2026-12-05T05:32:18.036200Z` (106,613.86 ms), with no observed source errors,
  429s or head regressions. Each provider was first in six rounds. Twelve samples
  per method measured Toncenter min/p50/max 323.64/354.29/415.88 ms and TonAPI
  271.96/297.84/335.51 ms. p95/p99 equal each sample maximum; no production tail,
  primary-provider selection, safe ceiling, indexing lag or sustained availability
  is established. NFT/transfer/getter endpoints remain outside this baseline.
- Keys stayed in protected external files, never source/arguments/reports/uploads.
  Raw bodies, creator/owner/bidder/account data, balances and BOC are excluded.
  `chain_verified=false` is mandatory; unsigned normalized integrity is not
  provider authentication or chain proof.
- Go vet/unit and all **169 Python contracts**, including actual HTTP/OpenAPI,
  passed locally. TON/Telegram pins, formatting and whitespace checks passed.
  Govulncheck v1.10.0 found no known vulnerabilities using database
  `2026-12-04T21:12:45Z`. Dedicated Linux/Docker evidence is recorded in
  [verification](verification/2026-12-05-ton-provider-series.md).
- Dedicated verification exited 0 at `2026-12-05T05:37:27Z`: 299 source-file
  hashes, offline pins, 169 contracts, six offline CLI replays, Go vet/race in a
  network-disabled SDK container, Docker builds, existing/fresh database checks
  and eight loopback services passed. Temporary SSH/package/SDK copies were
  removed; provider keys remain outside source/containers. No volume was reset.
  Sustained representative budgets, production tails, provider selection and
  remaining Spike B/Phase 0 exit gates remain open.

## Cross-provider NFT asset-fact checkpoint

- Reread plan §6.3.1–6.3.4, §7.2/§7.7, §16, §18 and §20.2/§20.4
  before/after the slice. Requirements/applied migrations are unchanged. Reviewed
  TonAPI's first-party NFT service/OpenAPI, including its signed int64 index,
  collection flag and optional code/data hashes. See
  [ADR 0022](decisions/0022-cross-provider-nft-facts.md) and
  [runbook](../ops/runbooks/ton-nft-comparison.md).
- Added an opt-in one/two-read comparison for an independently observed canonical
  public NFT. Both responses must match the request; nested parent contradictions
  fail closed. Missing first item, explicit uninitialized state or source error
  stops after one read. Reads are fixed-origin, TLS 1.3, bounded and paced 4.2
  seconds apart. A shared projection transport retains old head/block behavior;
  no redirect, retry, pagination, owner/history or media request is added.
- Preserve Toncenter uint256 and TonAPI int64 source indexes exactly as labelled
  strings. Compare only within the nonnegative shared int64 domain; wide or
  negative values stay unavailable for comparison. No truncation, signed
  reinterpretation, gift-number mapping, canonical ID or coverage inference.
  Source collection verification and initialization remain separate nullable flags.
- Nine synthetic cases cover matched/partial/mismatch/unavailable facts and stop
  conditions. Closed Python/JSON contracts, exact bounds, request/domain/call/
  pacing/derived-fact/digest checks and credential-free offline replay were added.
  Owner, original personal/bidder/sale/profile fields, metadata/media URLs and raw
  bodies are excluded. CLI summaries omit asset addresses, hashes and indexes.
- Exactly two live reads for the previously observed ChillFlame NFT completed at
  `2026-12-05T05:47:56.123843Z` (430.70 ms) and
  `2026-12-05T05:48:00.776582Z` (306.44 ms). NFT/parent/code/data-hash claims agree.
  Toncenter retained the full uint256 index; TonAPI reported int64
  `-3824455680331982542`. The saved result is partial with index comparison
  unavailable, no conversion and `chain_verified=false`. Source `verified=true`
  does not prove membership. These current-index observations have no common
  requested block, finality, freshness, deployment or lifecycle authority.
- Go vet/unit and all **179 Python contracts**, including actual HTTP/OpenAPI,
  transport regression and the recorded sample, passed locally. TON/Telegram
  pins, formatting/whitespace passed. Govulncheck v1.10.0 found no known Go
  vulnerabilities using database `2026-12-04T21:12:45Z`. Single timings do not
  establish latency distributions or source budgets. Dedicated Linux/Docker
  evidence is in [verification](verification/2026-12-05-ton-nft-comparison.md).
- Dedicated verification exited 0 at `2026-12-05T05:55:24Z`: all 316 source-file
  hashes, offline pins, 179 contracts, ten offline NFT CLI replays, Go vet/race
  in a network-disabled SDK container, Docker builds, existing/fresh database
  checks and eight loopback services passed. Temporary SSH/package/SDK copies
  were removed; provider keys stay outside source/containers. No volume was reset.
  Exact index equivalence, authoritative membership, representative source
  budgets and remaining Spike B/Phase 0 gates remain open.

## TonAPI full-width public NFT getter checkpoint

- Reread plan §6.3, §7.2/§7.7, §16, §18 and §20.2/§20.4 before/after
  this slice. Requirements/applied migrations are unchanged. Reviewed the official
  TonAPI get-method/TVM-stack schema. See [ADR 0023](decisions/0023-tonapi-public-nft-getter.md)
  and [runbook](../ops/runbooks/tonapi-nft-getter.md).
- Added a separate Go TonAPI adapter/CLI for exactly one fixed `get_nft_data`
  request using independent canonical NFT/uint256/parent context. Existing bounded
  MsgAddress BOC decoding, owned TLS 1.3 transport and external provider-key loading
  are now shared utilities, with existing Toncenter regression checks preserved.
  No redirect, retry, method argument, polling, failover or media/library request.
- Only initialized/index/parent slots 0–2 enter closed typed output. Owner/content
  slots 3–4 and enriched decoded data are never interpreted/retained. Decimal/hex
  integers preserve full uint256 precision; invalid flags/bounds/BOCs fail closed.
  Failed getters retain null facts. Replay checks bindings, exact derived facts,
  UTC timing and unsigned snapshot integrity without credentials or network.
- One additional live call completed `2026-12-05T07:49:37.6234883Z` (474.31 ms),
  exit 0 with full index/parent matching the independent Toncenter facts. The
  earlier negative indexed int64 record is unchanged. `chain_verified=false`
  remains mandatory: current provider execution has no requested/common block,
  account/code/state proof, finality, freshness or collection authority.
- Seven synthetic cases and the recorded sample replay. Go vet/unit and all
  **184 Python contracts**, including real HTTP/OpenAPI and cross-fixture index
  agreement, passed locally. TON/Telegram pins and formatting/whitespace passed.
  TonAPI package coverage is 90.9%; the shared sources percentage is 66.4%, with
  migrated protocol/transport/credential behavior also tested from consumer packages.
  Govulncheck v1.10.0 found no known Go vulnerabilities in its
  `2026-12-04T21:12:45Z` database.
- The 200-iteration Windows synthetic decode benchmark measured 87,766 ns/op,
  97,135 B/op and 1,305 allocs/op. A bounded two-worker fuzz smoke run passed with
  79,892 executions. Production concurrency/tails and representative source budgets
  remain unmeasured. Dedicated Linux/Docker evidence is recorded in
  [verification](verification/2026-12-05-tonapi-nft-getter.md).
- Dedicated Linux verification exited 0 at `2026-12-05T08:00:56Z`: all 338
  packaged source hashes, reference pins, 184 contracts, eight offline getter
  replays, Go vet/race in a network-disabled SDK container, Docker builds,
  existing/fresh database checks and eight loopback services passed. Exact
  commands/resources/log integrity are in the linked verification report.
  Temporary local SSH/package and remote package/SDK copies were removed;
  external original credentials remain. No live source credentials were uploaded,
  volumes reset or migrations changed. Remaining Spike B/Phase 0 gates stay open.

## Plan-to-checkout review — 2026-12-05

- Compared the requirements plan, phase exits and functional requirements with
  this checkout, the source/spike register, gateway wiring, storage migrations,
  service inventory, CI configuration and retained verification evidence.
  Reread §4, §5, §6, §8–§12 and §20 for the final comparison. The original plan
  and all applied migrations remain unchanged.
- The checkpoint remains **Phase 0, partial**. Exact money/identity/freshness
  libraries, gateway/OpenAPI, storage/platform foundations, typed source
  observations/replay, schema watches and the offline privacy boundary exist.
  All six complete spikes remain open; C (media), D (filter benchmark) and
  F (competitive teardown) have not run. A/B measurements are bounded samples;
  E still needs durable privacy integration and legal/media/brand review.
- The gateway has six implemented GET/HEAD paths and no connected production
  projection. Readiness and coverage remain unavailable; collections/items,
  search/facets/floors, market/history APIs, authentication and quotas are not
  delivered. Normalization, durable events/global sequence assignment,
  projectors, production polling and observed coverage are the next data
  foundations. Phase 1 MVP and Phase 2–4 exit criteria are not achieved.
- Fresh local checks passed on Windows with Go 1.26.11: `go vet ./...`,
  `go test -count=1 ./...`, all **184 Python contract tests** (including a
  temporary real HTTP gateway/OpenAPI validation), both offline Telegram pins,
  the offline TON ABI reference verifier and `git diff --check`.
- Independently rehashed all **311 non-documentation files** in the latest
  [Ubuntu manifest](verification/2026-12-05-tonapi-nft-getter-manifest.json):
  none missing or changed. Its retained server-log hash matches the
  [verification report](verification/2026-12-05-tonapi-nft-getter.md), which
  records successful Linux vet/race, Docker, HTTP and rollback-only database
  checks. These are retained results, not a new remote run or current service
  health observation. No upstream requests, production benchmark or SLO was
  measured in this review.
- The review includes existing uncommitted work: baseline `0dbf2ba` on
  `codex/gift-membership-getters`, with 14 modified tracked files and 170
  untracked status entries at inspection. Presence and local test success do
  not imply these extensions have been committed, merged or deployed.
  Only this review record was added; existing implementation work is preserved.

## GitHub publication and Spike A campaign checkpoint — 2026-12-05

- Published the preserved source/privacy/verification work as `98834dd` on
  `codex/phase-0-validation-checkpoint`, based on current `main` after PR #9.
  [Draft PR #10](https://github.com/falcnio/falcn/pull/10) targets `main`.
  Both push/PR workflow runs passed Windows, Ubuntu/race and full-platform jobs.
  No PR was merged. Publication checked 410 candidate files against the three
  configured secret values with zero matches and no forbidden credential/session
  paths. Gitleaks' 31 findings were reviewed as source-file SHA-256 entries in
  historical manifests; no broad ignore was introduced.
- The user requested continuation from Phase 0 Spike A and confirmed **one
  dedicated Telegram account** is available. Continued on the separate
  `codex/spike-a-session-lifecycle` branch, retaining PR #10 as its prerequisite.
  Four-session provisioning/scaling is still an external unmet prerequisite;
  no account is created, replaced or rotated to bypass waits.
- Reread plan §6.2.1–6.2.4, §6.10, §15.6, §16, §18 and §20.2/§20.4.
  Added a separate bounded mixed campaign, closed aggregate report schema,
  offline planner/checker and runbook/ADR. Default: one ten-minute 1-rps stage,
  five observed collections, two selected items each, requested resale pages of
  100 and at most 606 profiled reads including discovery. Shared high-resolution
  pacing, first-error stop, safe failures, exact observed request context and
  memory-only login/logout reuse the existing tested boundaries. Conditional/full
  catalog reads and all four measured methods are interleaved. Actual returned
  page sizes and distinct successfully measured targets remain explicit.
- Final local verification passed: Go vet/unit checks, all **198 Python
  contracts** including real HTTP/OpenAPI and 14 new campaign checks, both
  Telegram pins, TON ABI reference verification and whitespace checks. The
  campaign tests use actual installed SDK objects with synthetic private fields,
  fake clocks, early/late wakes, cancellation, floods/auth errors, duplicate or
  insufficient cohorts, closed reports and rejected completion/rate claims.
  Original plan, baseline measurement/report, Go source and applied migrations
  remain unchanged. No new public route or data projection is introduced.
- The interactive workstation terminal is open for a single default trial;
  authentication and the live result are pending. The tool has made no claimed
  successful measured upstream reads yet. Login values stay at hidden terminal
  prompts, and no session is persisted. Any subsequent report must be validated
  and recorded separately; offline tests do not establish live compatibility.
- `safe_rate_rps`/`required_session_count` remain null and `spike_a_complete`
  remains false. Repeated representative trials, measured demand/headroom,
  KMS-backed session custody, stable-egress/account-versus-IP evidence and four
  dedicated sessions are still required. All complete Phase 0 spikes stay open.

## Spike A first multi-collection live campaign — 2026-12-05

- The operator signed in through hidden prompts using the single available
  dedicated account. The default ten-minute stage completed with **538 source
  reads**: one catalog/five resale discovery reads plus 133 successful reads
  for each of the four measured methods. There were zero observed source/schema
  errors or flood waits, and logout was confirmed. The separate terminal exit
  record was 0. No automatic retry or second campaign was started.
- All five selected collections and ten selected detail/value items were
  successfully exercised. Resale first pages actually returned 100 items;
  catalog measurements contained 67 full and 66 conditional requests. Shared
  start-rate target 1 rps achieved **0.886528 rps**, with minimum observed
  spacing **1.000006 s** over a **600.002691 s** stage. RPC durations and
  workload/limitations are recorded in
  [the verification report](verification/2026-12-05-telegram-campaign.md).
- Offline actual-report validation passed with zero source requests; independent
  call-accounting/start-rate calculations agree. Only closed aggregates are
  saved, with no gift/account identifiers, raw TL payloads, session strings or
  login input. The report SHA-256 is
  `c3a28221f6666dc9fe7935dddd74a357923af947d444e3eab61dfac925663721`.
- Implementation `3924faa` is in
  [draft PR #11](https://github.com/falcnio/falcn/pull/11), stacked on #10.
  Its push and PR CI runs passed Windows, Ubuntu/race and full-platform checks.
  The implementation had 198 passing local contracts; an evidence replay test
  was then added for the saved campaign. No production deployment, dedicated-
  server rerun, source failure ceiling or safe capacity is inferred from CI.
- Reread §6.2, §6.10, §16, §18 and §20.2 after the measurement. The original
  plan, existing baseline and applied migrations remain unchanged. No second
  login/source experiment was started. Representative repeats/higher-rate
  trials, measured demand/headroom, secure persistent custody and three more
  dedicated accounts are still required. Safe rate/session count remain null;
  **Spike A and Phase 0 remain open**.
- Evidence follow-up passed all **199 Python contracts**, including the saved
  campaign replay and actual gateway HTTP/OpenAPI checks. Independent file hash,
  source-call accounting and start-rate calculations passed. The executed tool
  and schema still match `3924faa`; only tests/evidence/progress were added.
- During the final GitHub check, PR #10 was observed merged into `main` as
  `89341b7` outside this work. Retargeted PR #11 from the prerequisite branch
  to `main`; GitHub reports it mergeable. Its existing ready-for-review state
  was preserved, and no PR was merged by this continuation.

## Approved single-account scope — 2026-12-05

- The owner confirmed that three more Telegram accounts are unavailable and
  the one-account result is sufficient for the current scope. Amended plan
  §6.2.2, §6.10, §20.2 and §22.2, recorded ADR 0025, and reconciled the active
  spike register/runbook. Additional accounts and multi-session comparisons
  no longer block acceptance of the current Spike A planning baseline.
- Available account/session count is one by resource decision. The configured
  development cap is one shared request start per second with one read in
  flight, using the existing trial's bounds. Observed throughput stays
  0.886528 rps; no upstream ceiling, full workload capacity or SLO is inferred.
  Higher-rate/repeated trials are follow-up work before corresponding claims.
- Preserved both historical JSON reports and their experimental conclusions.
  The latest report's SHA-256 remains
  `c3a28221f6666dc9fe7935dddd74a357923af947d444e3eab61dfac925663721`.
  No new login, live load test, account, runtime setting or source-code change
  was introduced. Encrypted custody/lifecycle controls still precede session
  persistence; the remaining Phase 0 gates stay open.
- Verification: Go vet/unit and all 199 Python contracts, including real HTTP/
  OpenAPI and recorded campaign replay, passed. Relative document links and
  whitespace checks passed; the original report hash and all runtime, schema,
  test and migration files are unchanged by this documentation-only amendment.

## Spike A planning closure checkpoint — 2026-12-11

- Scope chosen by the owner: **planning closure only**. No new live login,
  source request, session persistence or custody code was introduced. The
  historical reports keep `safe_rate_rps`/`required_session_count` null and
  `spike_a_complete=false`; this closure records the planning acceptance
  around them without rewriting experiment-time conclusions (ADR 0025).
- Offline replay on the local workstation: campaign `--plan` (600 s at 1 rps,
  606-read cap, zero source requests) and `--check` for both preserved reports
  passed (`validated/completed`; 538 and 162 source calls). Report SHA-256
  values match the recorded digests (`c3a28221…3721` campaign,
  `7c7b1de6…ed28` short baseline). Go vet/unit checks and all 199 Python
  contracts, including real HTTP/OpenAPI and the saved campaign replay, passed.
- Added a demand model at the configured 1-rps cap (86,400 starts/day;
  ≈76,600/day if the ten-minute 0.886528 starts/s were sustained, which is
  unproven) in the [closure record](verification/2026-12-11-spike-a-planning-closure.md).
  The Phase 1 MVP polling loops fit the cap with stretched cadences (example
  allocation ≈15,360 calls/day); per-item backfill alone would take ≈139 days
  for 12M items, so TON bulk and 100-item list endpoints must carry backfill;
  full-universe freshness SLOs are explicitly not claimed at 1 rps.
- Spike A is now **closed for Phase 0 planning** in the spike register.
  Encrypted persistent session custody (§6.2.2/§16) and repeated/higher-rate
  capacity trials remain separate gates before session persistence or any
  production SLO claim. Spikes B–F, the Phase 0 exit criteria, and all later
  phases remain open; no production data or public MVP is claimed.
- Plan, applied migrations, runtime code and preserved reports are unchanged.
  Next work returns to plan order: remaining Telegram/TON method families and
  Spike B evidence, then normalization, sequence allocation and projectors,
  coverage connection, and the Phase 1 Typesense query/API slice.

## Canonical event payloads, sequencer and normalizer checkpoint — 2026-12-11

- Continued in plan order with Next-work item 3. Reread §5.3, §6.2–6.3, §7.7,
  §8.6, §16, §18 and §20.2/§20.4. The plan is preserved; see
  [ADR 0026](decisions/0026-canonical-event-payloads-sequencer.md). No live
  source, credential, session or personal data is involved.
- Added typed payloads in `libs/events` for `catalog.collection_added`,
  `catalog.supply_changed`, `item.minted` (auction/upgrade/craft origins,
  attribute/rarity/backdrop-color rules, null NFT address distinct from an
  observed address) and `item.owner_changed` (slug null until a general
  NFT-to-slug mapping exists; public TON wallet fields only). Null supply
  stays distinct from observed zero, and an unchanged supply pair is rejected
  as a change payload. Payloads are bounded JSON objects, never raw frames.
- Added `libs/events.Sequencer`: atomic assignment under one lock, exact
  re-delivery deduplicated without consuming a sequence number, same id with
  different facts rejected as a conflict, final events superseding only a
  sequenced not-yet-superseded pending event, and rejected events consuming
  no sequence. Stored events are returned as copies. This is an in-memory
  reference for the §7.7 envelope semantics, not durable storage.
- Added `libs/normalize` (§5.3 normalizer core): validated `sources`
  observations become canonical events with deterministic keys — collection
  re-observation by gift id, supply change by old→new issued/total including
  null transitions (`ErrNoEvent` when unchanged), mint by slug (burned gifts
  rejected as `ErrUnsupported`), and chain transfers reusing the
  provider-independent observation id so failover deduplicates while
  pending/final stay distinct and supersede-linked.
- Verification (local Windows): `gofmt`, `go vet ./...`, `go test -count=1 ./...`
  and all 199 Python contracts passed. The race detector could not run on this
  workstation (no C compiler for cgo); it passed later the same day on the
  dedicated Ubuntu server, including in the full-platform Docker build — see
  [the server verification](verification/2026-12-11-app-server-verification.md).
  Tests cover concurrency (100 parallel assignments produce
  contiguous unique sequences), payload bound/validity edges, conflict and
  supersedes rejection without consuming sequence, and provider-failover
  deduplication through the full pending→final chain.
- Explicitly deferred: PostgreSQL event table with transactional sequence
  allocation (next migration), projectors into current state, listing/offer/
  sale payload families (no listing DTO exists yet — gift observations carry
  no price, so none was invented), auction/name/media payloads, durable
  custody/broker integration, production polling and live ingestion. No
  migration, public route or gateway behavior changes. Spikes B–F and the
  Phase 0 exit criteria remain open.
- Next in plan order: durable event storage and transactional allocation with
  the first projector (catalog/item state), connect observed state to
  coverage, then the Phase 1 Typesense query/API slice. Spike B live TON
  evidence (sustained budgets, P2P ABI, on-chain share) remains open in
  parallel and needs no code from this slice.

## Spike B Getgems catalog pin checkpoint — 2026-12-11

- Continued with Spike B in plan order (§6.3–6.4, §20.2). Reread the TON
  runbooks and ADRs 0014–0023. The official catalog clone at the already
  pinned revision `7dc5706…6303` carries `data/getgems/` (fixprice sale
  V1/legacy/V2/V3/V3R2/V3R3/V4R1, auction V1/V2/V3R2/V3R3/V4R1) and
  `data/fragment/`, but no Telegram P2P sale/offer directory. The plan is
  preserved; see [ADR 0027](decisions/0027-ton-getgems-catalog-pin.md).
- Pinned exact blob bytes of `data/getgems/info.toml` + repository
  `LICENSE` under `api/upstream/ton-getgems/` with a `pin.json` of the
  twelve contracts (seven `fixprice_sale`, five `auction`). Added
  `ops/verify_getgems_catalog.py` (every pinned hash/types path checked
  against the pinned TOML offline; deployment_verified stays false) and a
  Go catalog in `libs/toncenter/getgems_catalog.go` with compiled pin
  digest, closed JSON boundary and hash→family lookup. Telemint hashes are
  disjoint and fail closed in the Getgems catalog.
- Live evidence, honestly bounded: a Toncenter connection probe returned
  HTTP 200, but block-bound `-capture-code` attempts on the catalog known
  addresses for FixpriceSaleV3R3 (one retry after a likely head/account
  block mismatch) and AuctionV3R3 all returned the generic unavailable
  summary with no bundle retained. Live Getgems code compatibility remains
  unproven and the capture/decode root cause is undiagnosed; no retry loop
  was started. Total live reads: 1 probe + up to 2×3 capture attempts.
- Verification: Go vet/tests for the new catalog, the offline verifier
  (12 contracts/12 hashes verified), and new Python contracts (3 tests;
  suite total recorded with the commit evidence). No migration, public
  route, bundle schema or live-ingestion behavior changes. Spike B stays
  open: layout decoding, P2P contracts, currency/lifecycle units, slug
  mapping, on-chain share, sustained budgets and deployment proof remain.
- Next in plan order: diagnose the account-code capture path (it previously
  produced one recorded match), decode pinned Getgems storage layouts for
  the current sale/auction versions, or return to durable event storage —
  whichever the owner picks next; all remain Spike B/Phase 1 gates.

## Spike B capture fix, live Getgems matches, Fragment pin — 2026-12-11

- Owner direction: finish Spike B's finishable evidence rather than leaving
  it as a list. Reread §3.1, §6.3–6.4, §7.2, §18, §20.2. See
  [ADR 0028](decisions/0028-account-code-wire-fix-fragment-pin.md), which
  supersedes the undiagnosed-capture note in ADR 0027.
- Diagnosis (bounded probes, aggregate secrets never printed): Toncenter
  returns 403 to default-User-Agent clients (Go clients already send a
  custom UA), and v2 `getAddressInformation` rejects canonical raw
  `workchain:hex` in the request body (422) while accepting the friendly
  bounceable form (200, block-bound). The earlier ADR 0027 attempts also
  used mistranscribed raw addresses rejected locally before any request.
- Fix: `CaptureCode` converts canonical raw to friendly form (tag 0x11 +
  workchain + hash + CRC16-XMODEM) for the wire body only; bundles keep
  canonical raw. Independent conversion vectors include the catalog
  FixpriceSaleV3R3 raw↔EQ pair. `CaptureAuctionGetter` inherits the fix via
  `CaptureCode`.
- Live results: captures on catalog known FixpriceSaleV3R3 and AuctionV3R3
  addresses matched the pinned Getgems hashes at blocks 111158811 and
  111158824 (accounts active, two reads each); bundles in
  `tests/recorded/ton-getgems-code/` schema-validate, replay offline with
  zero source requests, and are contract-tested against `pin.json`. Bundle
  facts stay `unrecognized` (telemint-only reference lookup) and
  `deployment_verified=false`.
- Pinned Fragment collections/items from the same catalog revision
  (`api/upstream/ton-fragment/`, verifier + Go lookup): username collection
  `EQCA14o1…`, numbers collection `EQAOQdwd…` (now confirmed, previously
  presumed in §3.1), username item hash equal to the telemint item hash,
  distinct numbers-item hash.
- Slug mapping: one live `get_telemint_token_name` read on the observed
  ChillFlame NFT exited 0 and returned cell string `chillflame-337` versus
  Telegram slug `ChillFlame-337` — number exact, prefix case-insensitive,
  exact case only from Telegram observation; the uint256 item index is not
  the gift number.
- Verification: Go vet/all tests and the Python contract suite pass locally
  (new Fragment/Getgems tests included); server re-verification recorded
  with this checkpoint. Spike B remaining gaps are now specific: storage/
  message layout decoding, Telegram P2P contracts (no official catalog
  source at this revision), currency/lifecycle proof from decoded state,
  deployment proof, on-chain share (issued denominator unavailable), and
  sustained production budgets. No migration, route or schema changes.

## Durable event log checkpoint — 2026-12-11

- Owner asked for the next move; chosen slice: durable event storage
  (Next-work item 3 completion), the prerequisite for projectors, coverage
  and the Phase 1 API. Reread §5.3, §7.5, §7.7, §8.2/8.6, §12.2, §18. See
  [ADR 0029](decisions/0029-durable-event-log.md). Plan preserved.
- Migration `003_events`: `events` table + `event_sequence` counter +
  plpgsql `append_event` implementing the ADR 0026 sequencer semantics in
  one transaction (locked counter row; exact redelivery deduplicates;
  conflicting facts 23505; invalid supersedes 23503; gapless allocation;
  rejected appends consume no sequence).
- `libs/eventstore`: thin typed Go caller over database/sql via `lib/pq`
  (first external dependency; pgx could not be verified in this
  environment — inconsistent sumdb tile — recorded in ADR 0029). Append
  reads back the persisted row; integration test is gated on
  `LOCHIN_TEST_DATABASE_URL`.
- Verification: local `go vet`, all Go tests, 206 Python contracts passed.
  On the dedicated Ubuntu server: migration 003 applied to the existing
  database, disposable-database integration test passed (append/dedupe/
  conflict/supersedes/lookup), and `check-foundation.sh` passed on existing
  and fresh databases including new rollback-only event fixtures (after
  fixing fixture argument casts and the pq error-code mapping the
  integration test caught). Disposable test database dropped afterwards.
- Deferred: projectors (001 collections.issued/total are NOT NULL, so
  null-supply catalog facts need a schema decision first), ClickHouse/
  Redpanda projections, snapshot cutover, batched appends, live wiring.
- Next move: Spike D filter benchmark harness (Typesense on the dedicated
  server, synthetic scaled datasets) for the Phase 0 go/no-go, or the
  projector/schema-nullability slice — owner picks next.

## Spike D bounded filter benchmark checkpoint — 2026-12-11

- Owner picked the Spike D move. Reread §9 (esp. §9.6 gate, §9.10 mix) and
  §5.5/§20.2. Bounded scale: seeded synthetic 1M items (125 collections,
  ~8% listed) on the 2-CPU dedicated server — explicitly not the plan's
  12M/50M datasets or 500–5,000 rps load levels. See
  [evidence](verification/2026-12-11-spike-d-benchmark.md) and
  [ADR 0030](decisions/0030-filter-engine-gate.md).
- Built: deterministic generator `ops/benchdata/generate.py` (+ contract
  tests), Go bitmap prototype `libs/filterbench` with correctness tests
  (posting-list owners, price-order floors/top-K, slug-prefix ranges),
  bitmap CLI `services/filter-bench/cmd/bitmap-bench`, Typesense driver
  `ops/bench_typesense.py`, ClickHouse reference `ops/bench_clickhouse.sh`.
- Results at 1M: bitmap p50 1.36 ms facet browse / 0.14 floors / 0.28
  cross-attribute (build 9.9 s, 387 MB heap); Typesense sequential facet
  p50 39 ms, floors p99 148 ms, cross-attribute p99 276 ms, and Q2 collapsed
  to ~2.6 rps at 20 workers (co-located caveat recorded); ClickHouse
  reference means 256–935 ms. First Typesense import used multipart framing
  (6 boundary parse failures, documents still 1M); script fixed to raw
  NDJSON. Typesense slug text returns token hits (4), not prefix hits
  (bitmap: 25,979) — semantics differ.
- Gate decision (ADR 0030): Typesense is an MVP stopgap behind the Index
  Service interface only; the Lochin Hot Index is required target work.
  12M/50M and load-level certification remain open Spike D evidence.
- Verification: Go vet/tests (filterbench), Python contracts incl. new
  generator tests, full suites and server benchmark runs recorded in the
  evidence doc. Next move: projector + collections nullability decision
  (migration 004) to connect the durable log to current state/coverage, or
  Spike C media — owner picks next.

## Catalog projector checkpoint — 2026-12-11

- Prior batch (Spike A closure, event core, Spike B catalogs/live matches,
  durable log, Spike D gate) was committed in separate slices, merged via
  PR #11 after green Windows/Ubuntu/platform CI (including a fix commit for
  the Dockerfile go.sum copy, LF pin digests, and Go 1.26.12 for current
  govulncheck findings). Work continues on `codex/event-projector`.
- Migration `004_collections_nullable_facts` makes observed collection
  facts (id/slug_prefix/title/issued/total) nullable; shape/range checks
  remain for present values. See [ADR 0031](decisions/0031-catalog-projector.md).
- `libs/projector` applies events in one transaction with its checkpoint:
  collection added/supply changed upserts (nulls preserved, deterministic
  `gift-<id>`), minted items with attribute upserts and observed slug
  prefix, owner-changed only with slug+wallet (transfer-only skipped, never
  guessed); other families skipped but checkpoint-advanced.
- Verification: local vet/tests pass (integration env-gated); on the server
  the disposable-DB integration test passed (append via eventstore →
  project → assert rows → idempotent replay → slug-less owner event
  skipped) after fixing a Postgres parameter-type deduction issue, and
  `check-foundation.sh` passed on existing (001–004) and fresh databases.
- Deferred: remaining projections, shadow versions, streaming batches,
  live wiring, coverage projection from items state (next slice candidate
  together with the first coverage query over projected state).

## Coverage endpoint checkpoint — 2026-12-11

- Continued on `codex/coverage-endpoint` from merged main (545f556).
  Reread §6.9, §11 coverage schema, §13.5. See
  [ADR 0032](decisions/0032-coverage-from-projected-state.md).
- Coverage math now nullable end to end: `Issued *uint32`; null denominator
  → null issued/known/ratio/gap per collection and null totals unless every
  collection is complete; observed zero stays complete with null ratio.
  OpenAPI Coverage/CollectionCoverage schemas updated accordingly.
- `DBcoverageSource` in the gateway reads one repeatable-read snapshot at
  the catalog-items checkpoint (IndexSeq + lag from checkpoint time);
  `cmd/gateway` wires it only when `LOCHIN_DATABASE_URL` is set and the
  database pings, otherwise coverage/readiness stay honest 503/degraded.
- Verification: local vet/all Go tests + 208 Python contracts pass
  (including Go mixed-argument and fakes fixture fixes the compiler caught).
  On the dedicated server: disposable-DB integration test passed (seed via
  eventstore+projector, totals 11/1/10, then null-denominator totals), and
  the real gateway binary against that DB returned HTTP 200 at
  `Lochin-Index-Seq: 4` with honest null totals. Test DB dropped after.
- Deferred: completeness-engine gap enumeration/incidents (§6.9), listing
  payloads + projections, index/search API slice (Typesense stopgap per
  ADR 0030), Spike C media, and live ingestion wiring.

## Phase 1 items API v0 checkpoint — 2026-12-11

- Coverage slice merged via PR #13 (dfea163). Continued on
  `codex/phase1-items-api`: Postgres-first items/collections API behind a
  new `ItemSource` interface (Typesense adapter later, ADR 0030). Reread
  §9.3/§9.5 subset, §11 table, Appendix A. See
  [ADR 0033](decisions/0033-phase1-items-api-v0.md).
- Routes: `GET /v1/collections` (keyset by gift_id), `GET
  /v1/collections/{id}` (id/slug-prefix/gift_id resolution),
  `GET /v1/items/{slug}` (exact case-sensitive), `GET /v1/items`
  (collection/model/pattern/backdrop exact-or-in filters, keyset cursor
  over (gift_id,num), limit 1–200). Unknown params including listing
  filters return 400 (no listing projection yet); no DB configured returns
  honest 503; unknown collection/item returns 404. Responses expose only
  stored fields (no listings/media/value/derived fabrication); owner wallet
  only for wallet kind, encrypted subject refs never exposed.
  `features.search` now reflects item-source readiness.
- OpenAPI gained the three paths and v0 schemas (CollectionDetail,
  ItemDetail incl. rarity/owner/flags, ItemSummary/Page, CollectionPage);
  Python expectation for unauthenticated `/v1/items` updated 404→503.
- Verification: local vet/all Go tests + 208 Python contracts pass (handler
  fake-source tests, env-gated DB integration tests). On the server:
  integration tests passed on fresh disposable DBs, and the real gateway
  returned correct 200 JSON for collections/item/list with 400 for
  `listed=true`; test DBs dropped after. Compiler-caught issues fixed
  en route (generic func literal, multi-value call, NullInt64 arg).
- Deferred: search DSL/facets/floors, batchGet, history/prices/media,
  listing payloads+projection, Typesense adapter, as_of. Next move
  candidate: listing DTO + listing/floor projection, or Spike C media.

## Listing events/projection checkpoint — 2026-12-11

- Items API slice merged via PR #14 (e0ab2b6). Continued on
  `codex/listing-events`. Reread §6.2/6.3, §7.5 listings, §7.7, §11. See
  [ADR 0034](decisions/0034-listing-events-projection.md).
- Added `money.FromMinor`, `sources.Listing` DTO, listing payloads
  (created/price-changed/removed with deterministic normalizer keys, null
  previous/last prices preserved) and projector application into the
  existing listings table (active-unique partial index, last_seq guards,
  delisted→cancelled status mapping, USD stays null without FX).
- API: `ItemDetail.listings` (exact money), `CollectionDetail.listed_count`
  + per-currency `floors`, items list `listed=`/`market=` filters against
  the projection. No adapter emits Listing yet (resale extraction is
  follow-up); no migration change needed.
- Verification: local vet/all Go tests + 208 Python contracts pass. On the
  server: projector listing-flow and gateway DB integration tests passed on
  fresh disposable DBs; live gateway returned the seeded listing (140000
  STARS, telegram), collection floor, and correct listed/unlisted filter
  results — which caught and fixed the nested-collection floors bug
  (item detail now attaches collection listings too). Test DBs dropped.
- Deferred: resale/TON listing adapters, best_listing across currencies
  (needs FX), search DSL facets, history/prices/media, Spike C.

## Spike C media checkpoint — 2026-12-11

- Listing slice merged via PR #15 (5de4d83). Continued on
  `codex/spike-c-media`: sampled (single-gift, plan §16) verification of
  upstream Fragment renders for ChillFlame-337, one end-to-end render, and
  renderer/cost evidence. Reread §10.2–10.9, §16, §20.2. See
  [evidence](verification/2026-12-11-spike-c-media.md) and
  [ADR 0035](decisions/0035-media-renderer-upstream-renders.md).
- Findings: per-slug lowercase URLs serve a composed static WebP poster
  (1500×1500, 70,778 B) and composed Lottie JSON (512², 60 fps, 180 frames,
  317,416 B; Background/Pattern/Gift layers). Component TGS paths 404.
  Native rlottie rendered 30 sampled frames at 256 px in 0.127 s
  (4.24 ms/frame; visual match to upstream poster, minor color shift from
  the probe's quick premultiplied conversion); animated WebP 206,526 B /
  WebM 56,247 B encodes measured. Pure-Python lottie+cairosvg crashes on
  upstream gradients and is rejected as renderer.
- Decision: native rlottie workers + ffmpeg/libwebp encodes; hotlink
  upstream composed renders until licensing clears (Spike E). All artwork
  binaries deleted from workstation and server after measurement; none
  committed. No code, migration or route changes in this slice.
- Remaining Phase 0: Spike B remainders (layout decoding, P2P, on-chain
  share, sustained budgets), Spike E legal/durable custody, Spike F
  teardown. Next move candidate: Spike F competitive teardown (desk
  research, unblocks positioning) or resale listing adapter extraction.

## Spike F competitive teardown checkpoint — 2026-12-11

- Media slice merged via PR #16 (178e10f). Continued on
  `codex/spike-f-teardown`. Inspected Gift Asset's actual OpenAPI spec
  (`giftasset.gifts/openapi.json`, 100,163 B, SHA-256 recorded in evidence)
  and repo DOCS.md — 41 gift-only operations, X-API-Key auth, zero
  component schemas. See [evidence](verification/2026-12-11-spike-f-teardown.md)
  and [ADR 0036](decisions/0036-competitive-positioning.md). Spec/docs temp
  copies deleted after analysis; hashes retained in evidence.
- Findings: strengths are batch floor resolution, per-provider price/sales
  reconciliation, deals, analytics indexes, component media files, and
  username-based user inventories. Absent from spec: generic faceted
  search, usernames/+888, coverage endpoint, Memory/as_of/snapshots,
  changefeed/webhooks/streaming, cursor pagination, per-field freshness
  (only per-gift `last_updated_at`), exact-money strings (float examples).
- Positioning (ADR 0036): Lochin's core remains completeness, Memory,
  any-combination search, multi-asset scope, exact money,
  freshness/provenance, partner plane. Phase 1 keeps floors/prices first;
  analytics indexes are later product work; username owner lookup needs
  privacy review before any parity.
- No code changes. Remaining Phase 0: Spike B remainders (layout decoding,
  P2P source, on-chain share, sustained budgets), Spike E (legal
  sign-off, durable custody/broker, brand checks), Phase 0 exit gate.
  Next move candidate: resale listing adapter extraction (produces real
  Listing DTOs) or Spike E durable custody design.

## Resale listing adapter checkpoint — 2026-12-11

- Spike F merged via PR #17 (5345d36). Continued on
  `codex/resale-listing-adapter`. Reread pinned TL symbols for
  starGiftUnique/starsAmount/starsTonAmount and the official constructor
  docs. See [ADR 0037](decisions/0037-resale-listing-adapter.md).
- Findings: `resell_amount` is `Vector<StarsAmount>` where the result type
  has two constructors — `starsAmount{amount,nanos}` (decimal Stars) and
  `starsTonAmount{amount}` (nano-GRAM). Currency follows constructor type.
- Added `sanitize_listing`/`normalize_listing` to the tg-ingest adapter
  (identity via existing sanitize_gift; exactly one entry; fractional
  stars, zero/negative, multi-entry and unknown types fail closed; absent
  amount = not listed) plus `money.FromMinor` and a Go cross-language JSON
  contract test for `sources.Listing`. Listed/changed times are stamped at
  normalize time (first-seen semantics; TL carries no creation time).
- Verification: local vet/all Go tests + 208 Python contracts pass after
  freeing workstation disk (Go cache trim; temp clones removed — a disk-full
  linker failure was diagnosed and cleared, not a code failure). On the
  server: vet + sources/normalize/money tests + telegram adapter tests
  (11) pass. No live Telegram session was used; synthetic SDK objects only.
- Deferred: poller diffing to created/price-changed/removed events, live
  resale sample confirmation, Fragment/on-chain listing adapters,
  Spike E durable custody/legal.

## Phase 0 completion checkpoint — 2026-12-11

- Owner corrected scope: Phase 0 (not Phase 1) is the completion target.
  Phase 1 slices S1–S9 remain committed only on local branch
  `codex/phase1-completion` (unpushed, parked per owner choice). This
  branch `codex/phase0-completion` continues from merged main (e73c1d3).
- Spike B: V4R1 sale types pinned into the Getgems pin (layout verified by
  the offline verifier), `DecodeFixPriceGetter` + block-bound capture
  implemented and **live-verified** (known V4R1 sale contract: outcome
  `sold`, sold_at 1727449759, GRAM price 0 = Jetton sale; bundle replays
  offline and schema-validates). On-chain share probe recorded honestly:
  denominator exists in wire data, neither provider exposes a count, full
  enumeration is backfill work — not measured.
- Spike E: durable `FileKeyStore` (wrapped DEKs, permit reservation,
  tombstones) + loopback broker sidecar with handler tests; legal
  checklist written with brand collisions found (lochin.uz active store,
  Lochin drone brand, lochin.com resolves) — clearance NOT obtained.
- Spike D at scale: generator fixed to stream (was OOM at 12M); bitmap
  prototype completed 12M (facet p99 49 ms, floors p50 3 ms, cross p50
  6.4 ms, heap 4.4 GB prototype-inflated). Typesense 12M import **stalled**
  on this box (1.5 GiB container limit, raft lag 5336 entries, health
  not-ready) and was aborted; recorded in the benchmark addendum, gate
  decision unchanged.
- Phase 0 exit assessment written ([evidence](verification/2026-12-11-phase0-assessment.md)):
  measurable-by-code gates have evidence; counsel sign-off, partner
  agreements, sustained/production-scale measurements, P2P source, and
  deployment proof remain explicitly open owner/operator work. Phase 0 is
  assessed partially met, not declared exited.
- Verification: local vet/all Go tests + 210 Python contracts pass; server
  integration tests for projector/eventstore/gateway/snapshot passed on
  fresh disposable DBs (shared-DB test-isolation failures diagnosed as
  parallel-package DB sharing and fixed in tests). Workstation disk hit
  0 bytes free mid-session; cache trim/temp cleanup restored ~3 GB.

## Phase 1 platform checkpoint — 2026-12-11

- Phase 0 merged via PR #19 (98a6b04) after green CI; full re-verification
  on merged main passed locally and on the dedicated server (Go
  vet/test/race, 210 Python contracts, foundation checks; Typesense bench
  volume wiped and container restored healthy after the stalled 12M
  import). Phase 0 exit remains assessed partially met (see
  [assessment](verification/2026-12-11-phase0-assessment.md)); owner
  corrected scope back to Phase 0 first, then Phase 1.
- This branch (rebased onto merged main) carries the Phase 1 platform
  slices built earlier and parked locally: resale snapshot diffing,
  projector NFT-address transfer resolution, search DSL with disjunctive
  facets/floors, collection attributes + batchGet + item history, names
  projection + read API, hotlink media fields, API-key auth + rate
  limiting, daily snapshot CLI, embedded web client.
- Explicitly not Phase 1-complete: live backfill of top-20 collections,
  production pollers (Telegram/TON), Typesense adapter implementation,
  facet/floor read models at universe scale, and deployment operations.
  Those remain Phase 1/2 operational work; the platform code paths are
  exercised end-to-end (eventstore → projector → API) on disposable DBs.
- PR #21 (web auth fix, `7354c10`) merged after this checkpoint was written;
  `main` is at `343270b` with a clean tree. The header and README were
  reconciled to this merged reality in the next slice (earlier present-tense
  claims in historical sections remain as records, superseded where noted).

## Completeness planner and resale sweep checkpoint — 2026-12-11

- Continued in plan order (§6.2.3 polling loops, §6.9 completeness engine,
  §6.10 scheduler priorities; ADR 0025 single-account 1-rps basis unchanged).
  Reread those sections before and after the slice. Original plan and applied
  migrations are unchanged; no live source, credential, session or personal
  data is involved. See [ADR 0039](decisions/0039-completeness-planner-resale-sweep.md).
- Added `libs/completeness`: pure §6.9 planning over one snapshot. Newly
  issued numbers (above `PreviousIssued`) are P1_MINT, remaining gaps
  P2_BACKFILL, output bounded by the pass limit and ordered mint-first.
  Null denominators are skipped (`denominator_unavailable`), never counted
  as zero gaps; slugs are formed only from an observed prefix via
  `ids.GiftSlugFor`. `STARGIFT_SLUG_INVALID` attempts follow 1 min / 10 min /
  (3rd failure) 1 h delays and then become COVERAGE_GAP incidents (recorded
  interpretation in ADR 0039); observed items supersede absent records.
  Gap totals are computed from gap intervals, so they reconcile with
  `/v1/coverage` without iterating issued supply.
- Added `libs/resalepoll`: one §6.2.3 resale sweep over a paged `Source`
  (the production Python Telethon adapter remains the future implementer;
  this package owns no session or I/O). It accumulates the trailing
  consecutive-unchanged run across pages (early termination must not be
  anchored at the sweep head, where new items sit) and diffs via
  `listingdiff`: partial sweeps never emit removals, complete sweeps may.
  Wrong-gift/market scope, non-advancing offsets and page overruns fail
  closed. This is the first production caller of the listing-diff logic;
  `listingdiff.UnchangedRun` (page-leading semantics) is unchanged.
- Reconciled README and this file's header/table present-tense claims with
  merged PRs #19–#21 (18 OpenAPI paths, database wiring, API-key v0, durable
  custody). Historical checkpoint sections below the header are preserved.
- Verification (local Windows, Go 1.26.12): `gofmt -l` clean, `go vet ./...`,
  `go test -count=1 -cover ./...` all pass — new packages
  completeness 93.8% and resalepoll 96.6% statement coverage — and all 210
  Python contracts pass. The race detector still cannot run on this
  workstation (no C compiler); Linux CI/server race coverage is unchanged.
  No server/Docker re-verification was run for this slice; no migration,
  public route or gateway behavior changed.
- Explicitly deferred: the persistent scheduler (snapshot/attempt storage,
  enqueueing, leader election), a streaming DB snapshot loader for
  universe scale, the Python `ResalePage` adapter and catalog/delisting/
  item-refresh loops that call these cores, and any live probing. Phase 0
  exit and Spikes B/E remainders stay open as assessed.
- Next in plan order: wire the cores to their adapters — Python resale-page
  source behind the existing pacing/session boundaries, then a scheduler
  pass that plans gaps (P2) and drives mint probing (P1) within the
  single-account budget — before any live backfill claim.

## Spike C + D completion checkpoint — 2026-12-12

- Owner direction: finish Spike C (media) and Spike D (filters) completely,
  via four parallel subagents with disjoint file ownership; main agent
  integrated and verified. Owner correction applied mid-run: no high-load
  benchmarks on the local laptop — all 12M/50M/load work ran on the
  dedicated test server only (light unit tests and ≤1M sanity locally).
  Subagents made no commits. Reread §9.6/§9.10, §10 and §20.2 (Spikes C/D)
  before/after. Plan and applied migrations unchanged.
- **Spike C code**: hotlink-mode MediaSource surface shipped in the gateway —
  `GET /v1/items/{slug}/media` (bare MediaHotlink, existence via ItemSource,
  503 no-source / 404 unknown) and `POST /v1/media:resolve` (batchGet-aligned:
  1..500 slugs, aligned nulls for unknown/invalid-format entries, duplicates
  preserved, `Lochin-Index-Seq` header). URL construction only via the
  existing `hotlinkMedia` (lowercase slug, `.webp`/`.lottie.json`); no artwork
  fetched, mirrored or transformed. Auth inherited from `authorize` (no
  exemption added). OpenAPI paths and `MediaResolveEntry`/`MediaResolveResult`
  schemas added; ADR 0035 completion note appended.
- **Spike C evidence**: `ops/media_bench/` — synthetic-only (procedurally
  generated Pillow frames in §10.2 layer order; no Telegram artwork
  downloaded, retained or committed) full-180-frame measurements at
  128/256/512: animated WebP medians 0.32 s / 1.13 s / 5.20 s
  (139,092 B / 349,894 B / 786,986 B), poster WebP 1,100–7,720 B; offline
  hotlink-URL verifier 22/22 against `hotlinkMedia` and the recorded
  ChillFlame-337 facts. Completion addendum appended to the Spike C evidence
  (pure append): §20.2 checklist verdict, BGRA-unpremultiply production
  requirement, single-gift sufficiency assessment. WebM/rlottie figures
  remain the server probe's (no ffmpeg/rlottie on this workstation);
  licensing, mirror mode and MTProto component fetching remain Spike E /
  Phase 3 after rights.
- **Spike D bitmap code**: `libs/filterbench` rebuilt compact — interned
  strings, dictionary-coded columns (`Items == nil` in compact mode),
  skippable slug index, counting-sort owner postings, in-process
  `GenerateSynthetic` (distribution-equivalent to `generate.py`, different
  RNG stream), mutation API (`ApplyMutations`/`UpdatePrice`/`SetListed`/
  `RebuildPriceOrder`; single-writer between phases, documented against the
  §9.6 delta/epoch design), additive `LoadWithOptions`/`Builder` with all
  existing exports preserved. `bitmap-bench` gained additive
  `-synthetic-count/-seed/-skip-slug-index/-workers/-mutate` flags; the
  historical `-file` suite is unchanged when unused. Seeded brute-force
  property test added (400 items × 300 trials vs naive scan, plus
  mutation/distribution/concurrency tests).
- **Spike D bitmap server numbers** (dedicated server, 2 CPU / 7.6 GiB,
  seed 20261211, nearest-rank; full tables and caveats in the
  local-completion doc): 12M build 18.4 s, heap 1,139 MB; facet
  p50 27.5 / p99 86.4 ms, floors p50 3.1 ms, cross-attribute
  p50 6.7 / p99 24.4 ms, slug-prefix p50 6.8 ms; 4-worker concurrency
  55.8 aggregate rps (2-core saturation); 100k mutation batch 21.9M/s
  apply-only, 111,793/s inclusive of price-order rebuild. 50M (slug index
  skipped, Q4 not measured): build 27.6 s, heap 2,637 MB; facet
  p50 112.7 / p99 254.3 ms (above the NFR-01 p99 tail at 50M on this
  undersized box and plain-bitset prototype; within budget at today's 12M
  scale), floors p50 12.8 ms, cross-attribute p50 26.4 / p99 116.4 ms;
  mutation inclusive 19,133/s. Plain bitsets (no Roaring), shared 20-model
  vocabulary, no delta/epochs/persistence/replication — prototype evidence,
  not a production Hot Index, sustained-stream evidence, or load
  certification.
- **Spike D external**: `ops/bench_typesense.py` fixed (true nearest-rank
  percentiles, streamed raw-NDJSON import with expected-document
  verification and clean JSON failures, idempotent-only bounded retries,
  dual Q4 token-vs-true-prefix reporting, parameterized concurrency probe,
  `--collection` for fresh retry names); `ops/bench_clickhouse.sh` fixed
  (nearest-rank fields, timeouts/bounded SELECT retries, expected-count
  abort, FAILED-group reporting; a `read -ra` truncation bug was caught by
  stub tests and fixed with `mapfile`). Both verified offline against local
  stubs (no Docker on the workstation; no local heavy runs). Server
  attempts: attempt 1 stopped at SSH preflight (wrong key candidate
  rejected, no spraying); attempt 2 probe passes with the documented
  external key (`Downloads\lochin-test.pem`, existence-only checks; host
  `ip-172-26-2-78`, 6.5 GiB available) but aborted pre-start because a
  parallel session's `ts-bench-12m` Typesense container (5 GiB cap) was
  already stalled/spinning on the 2-CPU host (frozen I/O counters, health
  timeouts at 7/12/16 min uptime) — nothing created, synced, started or
  stopped by this attempt, no volume touched. Exact retry commands
  (fresh `--collection`, cleanup without `-v`) are recorded in the
  external-completion doc. ADR 0030's gate decision is unchanged.
- **Verification (main agent, workstation, light only)**: `gofmt -l` clean
  on touched Go packages; `go vet ./...` clean; `go test -count=1 ./...`
  all pass (including new media handler and filterbench property tests);
  Python contract suite 218 tests OK, including OpenAPI validation of the
  new media paths. Server-side `go test -race` for filterbench passed
  during the bitmap run (Go 1.26.11, temp dir deleted after). No production
  SLO, load certification, or Phase 0 exit is claimed from these numbers.
- **Deferred / remains open**: media licensing, mirror mode and MTProto
  component fetching (Phase 3 after Spike E rights); Typesense 12M
  certification (needs the host free of the parallel stalled bench
  container, then the recorded commands; sized hardware for certification);
  500/2,000/5,000 rps load certification with a separate load generator;
  sustained mutation-stream evidence (§9.10) and production Hot Index
  mechanisms (Roaring, delta/epochs/compaction, checkpoint/replication);
  ClickHouse 12M reference run.
- Unrelated concurrent dirty-tree work (toncenter/onchain-share/legal/
  session slices from parallel sessions) was preserved untouched;
  verification above ran over the whole tree. Nothing was committed by
  this checkpoint.
- Next in plan order: unchanged — wire completeness/resalepoll cores to
  adapters (Python resale-page source, persistent scheduler) before any
  live backfill claim; Spike D external certification when the test server
  is free and appropriately sized.

## Phase 1 continuation checkpoint — 2026-12-12

- Five parallel lanes with disjoint ownership on top of the Phase 0 branch
  (PR #22); main agent integrated. Reread plan §5/§6.2/§6.9/§9/§11/§20.1
  Phase 1. Applied migrations 001–004 unchanged; new additive 005 only.
- **Pipeline runner** (`services/projector`): checkpointed projector loop,
  `-once` drain, deterministic offline replay (recorded fixtures →
  normalize → eventstore → projector; dry-run plans 153 events). No live
  poller; `live_ingestion` still false. See
  [evidence](verification/2026-12-12-phase1-pipeline-runner.md).
- **Projector correctness** (`libs/projector`): typed-payload pre-validation
  + per-event savepoints quarantining poison events into
  `projection_quarantine` instead of wedging the checkpoint; pending owner
  changes write only `pending_owner_*` (migration 005), final clears them;
  slug-prefix mismatch quarantines; skipped/unprojected counted in
  `Result`. Verified on a real throwaway Postgres (001–005, all projector
  DB tests pass). DBs that already projected pending-as-current still need
  a §8.6 shadow rebuild — not claimed fixed.
- **Gateway read layer** (`services/api-gateway`): DESC cursor fixed;
  price sort is currency-coherent (`listing.price.stars`/`.gram` or
  `sort.currency`, ambiguous/USD → 400, never fabricated); `market=`
  filter applies standalone; coverage is one SQL aggregate preserving
  null-denominator semantics; BatchGet/collections/media batched;
  search reads snapshot-consistent; pool bounds + 5s query timeouts;
  checkpoint-based readiness; auth fails closed unless the explicit
  `LOCHIN_ALLOW_INSECURE_NO_AUTH=1` dev opt-out is set (Prometheus
  template must present a key — see gateway evidence doc).
- **Storage/CI** (`libs/eventstore`, `services/migrate`, migration 005,
  CI): strict per-family payload validation at `Append` (unknown fields
  rejected before insert); checksum-verifying idempotent migration runner
  (no reset capability); baseline-relative rollback-only constraints SQL;
  new CI `postgres-integration` job running DB-gated tests per package on
  disposable DBs (GitHub Actions itself not yet run).
- **Scheduler** (`services/scheduler`): completeness plan → bounded resale
  sweeps (1 rps limiter, backoff, page+item caps, partial sweeps never
  emit removals) → normalize → sink. Telegram adapter is **replay-only**
  (live MTProto gated on deployed session custody; no session persisted);
  TON live fails closed (`ErrLiveEndpointMissing` — paged resale endpoint
  absent from `libs/toncenter`, named in evidence). Scheduler→eventstore
  production sink wiring and DB snapshot loader remain follow-ups.
- **Verification (main agent, 2026-12-12)**: `gofmt` clean, `go vet ./...`
  clean, `go test -count=1 ./...` all packages pass, pinned-venv Python
  contracts 227 OK (1 skipped). Real-DB pass (throwaway PG 17 cluster,
  migrations via the new runner, idempotent second run, constraints SQL):
  eventstore/migrate/projector-service DB tests pass per-package on fresh
  DBs; gateway DB tests initially failed on two test-isolation/semantics
  issues, fixed at integration (explicit STARS basis; collection-scoped
  queries) — the confirming gateway DB rerun was interrupted twice by the
  owner, so gateway SQL paths are marked **pending CI disposable-DB run**
  (the new CI job executes them). Linux `-race` still pending CI/server.
- Next in plan order: merge PR #22 then this stacked PR; let CI DB job
  prove gateway/projector DB paths; wire scheduler sink to
  eventstore/projector runner in production; live backfill only after
  session custody deployment + owner/counsel gates. No live-ingestion,
  SLO, or Phase 1 exit claim is made.

## Phase 1 continuation round 2 checkpoint — 2026-12-12

- Five lanes, disjoint ownership, stacked on the PR #24 branch
  (`phase0-engineering-completion` head incl. merge `7b54594`); main
  agent integrated. Owner directive recorded: **no heavy local runs** —
  DB/load verification belongs on CI/server; local reruns of the DB
  suite were stopped at owner direction and are not claimed.
- **Scheduler DB wiring** (`services/scheduler`): Postgres snapshot
  loader (one RR tx, 4 queries, intervals + bounded expansion, null
  denominators preserved) and eventstore-backed sink with per-event
  rejection accounting; `-db-snapshot`/`-db-sink` modes compose with
  fixture sources. DB integration proof pending CI job (lane's own
  throwaway-DB run reported pass; main agent did not re-run locally).
  CI package list extended with `./services/projector` and
  `./services/scheduler` at integration.
- **TonAPI paged reader** (`libs/tonapi`): collection-items paging from
  in-repo live evidence (offset/limit ≤100, index string-or-null,
  owner never decoded, duplicates/foreign pages rejected). Resale
  prices remain unavailable — no evidenced endpoint, none invented.
- **Telegram resale adapter** (`services/tg-ingest`): paged source
  matching the Go scheduler shape exactly (cross-language checked),
  memory-only default or broker session (token ≥32 mandatory), shared
  1 rps bucket hard cap, flood-wait surfaced once, sanitization proven
  with poisoned sentinel fields. No live auth run.
- **Projection rebuild** (`services/projector`): guarded single-DB
  rebuild (env opt-in + exact dbname confirm + reason + dry-run),
  atomic clear of projected tables (never `events`/`private_subjects`)
  + replay. Lane-verified on a throwaway DB; in-place path only, not
  §8.6 shadow blue/green.
- **FX groundwork**: migration 006 `fx_ticks`; exact big-int USD micro
  conversion (round-half-even, per-major-unit rate, GRAM scale 9
  provisional); **TTL 5 min** per plan §6.7 freeze rule (supersedes an
  earlier 24h assumption); projector populates `price_usd_micro` as-of
  event time (pre-006 DBs degrade to NULL); gateway USD price-sort
  basis via `price_usd_micro`. No live feed: `FxSource` interface only,
  provider approval + 1s writer remain future work; `/v1/fx` not built.
- **Verification (main agent, light/local only)**: `gofmt` clean,
  `go vet ./...` clean, `go test -count=1 ./...` all pass, pinned-venv
  Python contracts **252 OK (1 skipped)**. DB-gated tests (FX projector
  population, gateway USD section, scheduler DB round-trip, migration
  006 replay) are **pending the CI `postgres-integration` job** on this
  PR — deliberately not re-run on the laptop. Disk note: local C: free
  space fell to ~0.2 GB during the round (Go cache cleaned to ~0.9 GB);
  heavy work must stay on CI/server.
- Next in plan order: merge stacked PRs #22 → #24 → this round; CI DB
  job proves the gated paths; then live-wiring follow-ups (deployed
  custody broker + authorized session trial, TON resale endpoint
  decision, FX provider + tick writer, scheduler→runner production
  sink in Compose). No live-ingestion or Phase 1 exit claim.

## Phase 0 server completions checkpoint — 2026-12-12 (second session)

- Owner directive applied throughout: no high-load work on the local
  laptop; all benchmarks ran on the dedicated server
  (`ubuntu@18.192.122.16`, key `Downloads\lochin-test.pem`, host-verified).
  Three subagents used with disjoint scopes (60-round provider series,
  fixprice storage decoding, 50M prep — the last stopped locally per
  directive and superseded by the parallel session's completed 50M run).
- **Typesense 12M completed**: import 12,000,000 docs in 1,594.2 s, 0
  failures (chunked upserts, `--ulimit nofile=65535`, iterated caps
  1.5 GiB stall → 5 GiB OOM at 88% → 6 GiB completion; a server reboot
  also interrupted one attempt). Sequential p95s: facet browse 571.8 ms,
  floors 1977.1 ms, cross-attribute 2197.9 ms vs 60 ms NFR-01; owner
  p95 5.8 ms; Q4 token hits 4 vs true prefix 489,543. The 20-worker probe
  OOM-killed the bench container (0/1000 completions, recorded). ADR 0030
  gate confirmed at scale. Evidence:
  [typesense](verification/2026-12-12-typesense-12m.md) + raw JSON.
- **ClickHouse 12M reference completed**: 12M docs verified, 50 reps/query
  0 errors, p50s 738–1839 ms incl. docker-exec overhead
  ([evidence](verification/2026-12-12-clickhouse-12m.md)).
- **Spike B**: Getgems auction V3R3/V4R1 getters decoded + V3R3 live
  capture ([ADR 0040](decisions/0040-getgems-auction-getter.md));
  fixprice V4R1 storage decoding live-verified field-for-field vs getter
  (Tolk inline optional addresses + HashmapE bit resolved empirically;
  raw account BOC not retained); on-chain share measured 58,188/450,477
  = 12.92% for Chill Flame ([evidence](verification/2026-12-11-onchain-share.md));
  catalog HEAD rechecked — still no Telegram P2P contracts; sustained
  provider series 60 rounds/120 requests, 0 errors (p50 364.6/333.2 ms).
- **Spike E engineering**: typed session custody end-to-end (broker
  `telegram-session` scope, sidecar endpoints, Python envelope-only
  store, live smoke + crypto-shredding on forget); privacy/ToS/impact
  drafts in `docs/legal/`. Counsel/trademark/media-rights remain
  owner/counsel gates (Phase 4 per plan §20.1 phase table).
- Assessment synthesis updated (§9.6 row + item 8 correction + second
  addendum) preserving the Lane 5 closeout; spike register B/D addenda
  appended. Phase 0 verdict structure unchanged: engineering-complete
  with evidence at every §20.1 measurable item; external gates listed,
  not papered over.
- Verification: local `go vet` + `go test -count=1 ./...` pass (one
  transient failure during parallel edits, stable on reruns), Python
  contracts 219 OK. Server: `go vet` + `go test -race -count=1 ./...`
  exit 0 on the synced tree (544→584 files; first archive filter bug
  excluded session/credentials sources — caught and re-synced, recorded
  in the log), and `ops/check-foundation.sh lochin-testing` exit 0
  (HTTP probes, existing-DB constraints after applying migration 005,
  fresh-DB 001–005 replay ×2 idempotent). Logs:
  [race](verification/2026-12-12-server-race.txt),
  [foundation](verification/2026-12-12-server-foundation.txt).
  Bench containers/volume removed; Redpanda/ClickHouse restarted;
  no shared-stack volume was reset.
- Still open (owner/counsel/operator, Phase 3/4 gates): counsel
  sign-off, trademark clearance, partner agreements, Telegram P2P
  authoritative source, deployment proof, 500–5,000 rps load
  certification on sized hardware, KMS custody + restore drill.

## Web app framework research checkpoint — 2026-12-12

- Owner direction: build a full professional web app from now on;
  research current frameworks/approaches on the internet and record
  the decision. Reread §5.2/§5.4/§5.5, §11.1, §19.1, §20.2 Phase 1 and
  Appendix D. The plan named no frontend framework (only SSR +
  API-first constraints); it is unchanged by this slice.
- Research (2026-12-12): official Next.js, React Router, SvelteKit and
  Astro docs plus 2026 production comparisons and large-catalogue SEO
  guidance. Warm SSR parity between Next.js and React Router v7 makes
  framework speed a non-decider; caching model, ecosystem/hiring
  (1 frontend FTE, §20.3) and workload fit decide it.
- Recorded [ADR 0041](decisions/0041-web-app-framework.md): Next.js
  App Router + TypeScript, standalone Node Docker (not
  Vercel-dependent), RSC-default with client islands, public-API-only
  (no BFF/DB), on-demand ISR with per-slug tags (never prerender 12M
  items; facet URLs dynamic + `noindex`/canonical, segmented
  sitemaps), generated OpenAPI types, and a two-route spike gate
  (collection + item, measured on the test server) before page
  migration retires the embedded gateway shell.
- No code, route, migration or plan change; the embedded static shell
  remains the only served web until the spike passes. Next: run the
  ADR 0041 spike when the owner schedules the web build.

## Phase 1 round 3 checkpoint — 2026-12-12

- Five lanes, disjoint ownership, stacked on PR #24's branch; main agent
  integrated (light verification only per owner directive: no local DB
  clusters, load, or live network — heavy proof belongs to CI/server).
  This commit also carries the parallel web-framework research above
  (ADR 0041 + its checkpoint section) as-recorded, docs only.
- **Deployment** (`Dockerfile`, `compose.yaml`, `.env.example`,
  `ops/runbooks/phase1-workers.md`): new `workers` profile with
  migrate (one-shot), projector-runner, scheduler, custody-broker
  (internal network, no published ports, read-only/cap_drop); gateway
  env passthrough with empty defaults (default disconnect + fail-closed
  unchanged). Findings: `.dockerignore` blocks baking migrations into
  images (bind-mounted instead; negation approval is a follow-up), and
  the broker's loopback-only bind makes it unreachable cross-container
  this phase (future code change). All execution steps are SERVER-side
  in the runbook; nothing was built/run locally.
- **Scheduler loop + TON live** (`services/scheduler`, `libs/tonapi`):
  `-loop` fixed-delay passes with exponential backoff and counts-only
  summaries; TON enumeration via the paged reader is real when
  configured (explicit collection map only), resale prices remain
  unavailable (no evidenced field; `ErrResalePriceUnavailable` path),
  unconfigured live-ton still exit 3 with zero network.
- **Telegram trial runner** (`ops/run_telegram_trial.py`): dry-run by
  default (zero client construction); `--live` requires confirm env,
  explicit bounds, and broker (token ≥32) or memory session; report is
  aggregates only with `denominator_unavailable` preserved; flood-wait
  stops the trial. No live auth performed.
- **FX ingest** (`services/fx-ingest`): file + HTTP tick feeds (env
  URLs only, no hardcoded provider), exact-timestamp bucketing,
  lower-median with §6.7 5% outlier drop and provisional 1%
  disagreement guard, idempotent writer to `fx_ticks` (migration 006),
  `-once`/`-loop`/`-dry-run` modes. DB writer test env-gated (CI).
- **Typesense adapter** (`services/api-gateway`): env-selected search
  backend (`LOCHIN_SEARCH_BACKEND=typesense`) composing over the DB
  source; supported constructs translated exactly, everything else
  (NOT/mixed-OR, cursors, native-price sorts, market/listing leaves)
  rejected with existing 400 semantics; floors never derived from USD;
  key from external file only. Stopgap per ADR 0030 — 12M gate numbers
  unchanged; live Typesense behaviour unverified (httptest fakes only).
- **Verification (main agent, light)**: `gofmt` clean, `go vet ./...`
  clean, `go test -count=1 ./...` exit 0 (all packages), targeted
  Python contracts (live-trial + resale-adapter + session-store +
  test_api) 54 OK (1 skipped). DB-gated round-3 tests (fx writer,
  scheduler DB integration additions) pending CI `postgres-integration`
  (package list now includes `./services/fx-ingest`,
  `./services/projector`, `./services/scheduler`). No live Telegram/TON/
  FX/Typesense calls were made.
- Next in plan order: merge stacked PRs (#24 → #26 → this round); CI DB
  proof; server-side workers run per runbook (migrate → projector →
  scheduler smoke); operator decisions — TON resale endpoint/source,
  FX provider + Stars table, `.dockerignore` migration baking, broker
  cross-container access. No live-ingestion or Phase 1 exit claim.

## Phase 1 round 4 lane 2 checkpoint — TON resale prices — 2026-12-12

- Official TonAPI v2 OpenAPI (`https://tonapi.io/v2/openapi.json`,
  documentation fetch only, no data calls) documents a per-item sale
  object on `GET /v2/nfts/{account_id}`:
  `Sale{market: AccountAddress, price: Price{currency_type, value
  (string), decimals, token_name}}`. Recorded TonAPI fixtures were
  re-grepped and still carry no sale/price evidence.
- `libs/tonapi`: `CaptureNFTSale`/`DecodeNFTSaleForAddress` — bounded
  single-attempt client reusing existing transport discipline;
  strict select-before-decode (only `sale.market.name` and
  `price.{currency_type,value,decimals,token_name}`; owner and
  market/sale addresses never decoded); float price, missing token,
  and non-integer decimals fail closed.
- `services/scheduler`: per-item enrichment of enumeration pages
  when a sale fetcher is configured — marketplace via exact
  registry-name match (`getgems`/`fragment` only), currency via
  `libs/money` (`native` only, GRAM/STARS), exact integer rescale to
  minor units; unknown marketplace/token and inexact/zero/overflow
  prices skip+count; tasks report honest `price_available` plus
  priced/skipped counts. `TONSaleToListing` takes caller-observed
  slug/num. Enumeration still emits zero listing events and
  `TONPage` still fails `ErrResalePriceUnavailable`: neither shape
  carries a slug/num (provider index is not a num) — recorded as a
  limitation, not fabricated around.
- cmd: `-ton-prices-required` with credentials now routes to
  sale-enriched enumeration (`prices_available: true` in summary);
  without credentials the legacy exit-3 path is unchanged. No live
  calls; httptest/fake tests only. `go vet ./...` and
  `go test -count=1 ./...` pass. Evidence:
  [verification/2026-12-12-phase1-ton-resale-prices.md](verification/2026-12-12-phase1-ton-resale-prices.md).
  Remaining: live verification on the test server against a real
  listed NFT (market display names, token spelling/decimals, sale
  semantics) and an observed address→slug binding before
  slug-bearing listings. Lane changes left uncommitted.

## Phase 1 round 4 integration checkpoint — 2026-12-12

- Five lanes integrated by main agent (light verification only per
  owner directive — no local DB/load/live runs). Integrator-applied:
  fx-ingest Dockerfile stage + compose service (Lane 1 Snippets A+B,
  real `-file` flag), `/v1/fx` gateway wiring in
  `cmd/gateway/main.go` (Lane 3 snippet, merged with Lane 5
  round-3 typesense wiring), CI DB list already included fx-ingest.
- **Broker access**: non-loopback bind only with explicit
  `LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND=1` AND valid token (checked
  first); compose publishes only `127.0.0.1:8091` on the internal
  network. Default loopback refusal unchanged.
- **TON prices**: `CaptureNFTSale` from official TonAPI v2 docs
  (documentation fetch only); strict sale-only decode, exact integer
  rescale; scheduler enrichment counts honestly — but enumeration
  still emits zero listing events (no slug/num in either shape;
  provider index is not a num). Live verification + observed
  address→slug binding remain operator/server work.
- **`/v1/fx`**: latest tick per currency, `usd_stale` at the §6.11
  5-min TTL (boundary-tested), future-tick skew exclusion, no auth
  exemption. DB-gated query test pending CI.
- **Typesense indexer**: schema/documents matching the adapter's
  evidenced fields (`collection` = int64 gift_id facet), chunked
  upserts, >int64 prices skip+count, dry-run zero-network. Live
  schema unverified (httptest fakes only).
- **Server smoke script**: `ops/phase1_workers_smoke.sh` automates the
  workers runbook (migrate ×2, projector drain, scheduler fixture
  pass, broker probe, fx dry-run guard); `--dry-run` verified locally,
  real path server-only by design.
- **Verification (light, main agent)**: gofmt/vet clean, full
  `go test -count=1 ./...` exit 0, targeted Python contracts pass.
  DB-gated round-4 tests (fx endpoint SQL, indexer DB source, broker
  compositions) pending CI `postgres-integration` on this PR.
- Next in plan order: merge stacked PRs (#26 → #27 already merged
  chain → this round); server workers smoke run; operator decisions
  (TON slug binding + live sale verification, FX provider, broker
  deployment on host). No live-ingestion or Phase 1 exit claim.

## Web app v0 slice checkpoint — 2026-12-12

- Owner direction: start building the professional web app per plan
  §19.1/§20.2 and ADR 0041. Reread §5.2/§11.1/§19.1 + ADR 0041 spike
  gate; plan unchanged. New branch `web-app-v0` (from
  `phase1-round4` HEAD `65e61e2`); all changes are new files under
  `web/` plus this log and the ADR spike-outcome note — the gateway's
  embedded shell is retained until page parity.
- Built: Next.js 16.5.1 (App Router) + React 19 + TypeScript strict +
  Tailwind v4, standalone output + Dockerfile. Routes `/` (collections
  + coverage summary, ISR 60 s), `/collections/[id]` (SSR facet
  sidebar with counts/floors, URL-driven model/pattern/backdrop/listed
  filters, TanStack Virtual grid with cursor pages over the
  same-origin `/backend` rewrite), `/items/[slug]` (poster-first
  MediaViewer with lazy dynamic Lottie + reduced-motion guard,
  attributes/rarity/backdrop colors, owner, listings, exact-money
  formatting, freshness seq/checked/updated), `/coverage`, and
  `POST /api/revalidate` (tag ISR webhook, fail-closed without
  secret). Types generated from `../api/openapi.json`
  (`npm run types`); server fetches use runtime `LOCHIN_API_URL`
  (+ optional server-only key), browser never sees a key.
  UI strings centralized in `lib/i18n.ts` (EN active; RU/UZ partial
  with explicit EN fallback — locale routing is follow-up).
- Verification (light, local): `npm run typecheck` clean after fixing
  4 real API-shape mismatches (embedded collection object,
  `offer_min_stars` string, Next 16 `revalidateTag` signature, i18n
  literal types); `npm run build` succeeds (home/coverage
  ISR-prerendered; collection/item dynamic on-demand); fixture-gateway
  smoke (throwaway loopback API, not committed) passed all checks:
  SSR content on all four pages, `140,000 STARS` exact formatting,
  `/backend` rewrite, revalidate 503 without secret. Home/coverage
  prerendered while the API was down correctly served the honest
  unavailable state until revalidation (rebuild with API up served
  data) — ISR behaviour, not a silent-stale bug.
- Not proven / deferred: Docker image build+run, real-data
  LCP/INP/JS budgets on the test server, remaining §19.1 pages
  (owner/portfolio, usernames/numbers, auctions, history/time-travel,
  API docs), locale routing, compare tool, dark-mode toggle (system
  scheme only). No gateway/API/plan behaviour changed; Go tree
  untouched by this slice (concurrent `ops/dump_catalog_mints.py`
  preserved as-is). Next: review/commit this branch, then build the
  remaining pages against the same API client.

## Web Docker + tunnel server checkpoint — 2026-12-12

- Owner sequence executed: Docker run → commit/push/PR → server UI →
  Cloudflare Tunnel. Local workstation has no Docker, so the image
  was built/run on the test server with the same `web/Dockerfile`
  (deviation recorded in the evidence doc). Committed `b55a683`,
  pushed `web-app-v0`, PR #32 opened against `phase1-round4`.
- Server (`18.192.122.16`): allow-listed `git archive` sync (no
  `.env`/`node_modules`), `lochin-web:v0` built, container running
  on `lochin-testing_default` at loopback `127.0.0.1:3000`
  (`--restart unless-stopped`); `GET /` and `/coverage` → 200.
  Server gateway still runs foundation mode (no DB env), so data
  routes show the honest unavailable state until gateway DB wiring
  per the workers runbook — recorded, not hidden.
- Tunnel: `cloudflared` container (`--restart unless-stopped`,
  token via env from a 600 file, both copies deleted after start,
  **token never in git/logs/PR**) registered 4 QUIC connections
  (fra03/07/10/19) with all pre-checks PASS. Public hostname follows
  the dashboard ingress (must target `http://127.0.0.1:3000`);
  owner action recorded: rotate the chat-exposed token in Cloudflare
  and update the container env. Evidence:
  [verification/2026-12-12-web-docker-tunnel.md](verification/2026-12-12-web-docker-tunnel.md).

## Web data enablement checkpoint — 2026-12-12

- Owner chose "enable real data" after the tunnel fix. Root cause
  was server-side only: the running gateway container predated its
  DB env (foundation mode, data routes 404) while `.env` and the DB
  (migrations 001–006, 151 projected collections from the recorded
  catalog sample) were already correct.
- Applied on the test server: `LOCHIN_ALLOW_INSECURE_NO_AUTH=1`
  added to server `.env` (documented dev opt-out; gateway remains
  loopback-only), gateway image rebuilt + container recreated
  (`/v1/status` → coverage/search `true`), migrate idempotent,
  scheduler fixture pass + projector drain (0 new — already
  projected). DB now serving: 151 collections, 20 items,
  20 listings, 2171 events; `issued` denominators null and shown
  unavailable. Public site (`/`, `/coverage`, item pages) verified
  serving this recorded-sample data with valid TLS via the tunnel.
  Live ingestion remains false; live backfill stays operator-gated.
  Evidence appended to
  [verification/2026-12-12-web-docker-tunnel.md](verification/2026-12-12-web-docker-tunnel.md).

## MVP gift-browsing slice — 2026-12-12

- Owner explicitly deferred long-running/load-heavy work to focus on a
  usable MVP. Added `docs/mvp-scope.md`; preserved the original plan and
  kept unmet coverage/load/production gates explicit.
- Built the core web flow using existing public API contracts: catalog
  search + populated collections first; URL attribute/listed filters;
  hotlinked posters; reliable manual cursor pagination with retry;
  item activity and exact saved prices. Runtime server-key proxy replaces
  the keyless broad rewrite. No new domain API, source, DB or infrastructure.
- Verified: typecheck/build; synthetic authenticated HTTP smoke; browser
  100→200→205 pages, filter reset and failed-page retry 100→103; exact
  decimal money/activity. Go vet/test pass; local Python real HTTP/OpenAPI
  suite 264 OK (1 skipped). No heavy/live runs or deployment in this slice.
- Evidence/limits: [web MVP verification](verification/2026-12-12-web-mvp-browse.md).
  Next product work follows the bounded MVP scope; full backfill and
  production certification remain deferred, not silently accepted.

## MVP test deployment — 2026-12-12

- Published the MVP in draft PR #33 on top of #32. Fetched the GitHub PR
  head and verified the web-only archive and all 30 deployed Git blobs.
  Both GitHub Actions runs passed at the deployed revision.
- Checked a loopback candidate, switched only the web container, then
  verified the same browsing flow on loopback and public HTTPS. Retained
  the previous container and source for rollback. The database, gateway,
  ingestion and tunnel configuration were unchanged.
- [Deployment evidence and limitations](verification/2026-12-12-web-mvp-browse.md#test-deployment).

## Read-only monitor/backfill status checkpoint — 2026-12-14

- Owner requested an independent check of the quoted one-hour monitor.
  Reread plan sections 6.2.3–6.2.4, 13 and 17; no implementation, deployment,
  configuration or database changes. The monitor completed at 04:48:45 UTC
  (09:48:45 Asia/Tashkent), samples 0–12 present: +17,952 items and +31,232
  logged listings; final sequence/checkpoint 1,129,379, unknown-item
  quarantine zero, shard-1 rolling-hour flood counter two.
- At the 05:50:21 UTC database snapshot: 567,148 items, 557,822 distinct
  actively listed items, 86 with inactive listings only, 9,240 with no
  listing row; sequence/checkpoint 1,171,521, all quarantine and committed
  projector backlog zero. Both campaign summaries remain incomplete and
  both workers are applying pending bundles; repeated snapshot fallback
  and event conflicts are observed, not fixed or certified safe here.
- Anonymous public `/v1/...` reads return 404 HTML, but the bounded
  `/backend/v1/items` web proxy returns 200 JSON without a client API key.
  The public coverage page still shows a December 12 timestamp and
  unavailable denominators. Neither internet isolation of all API data
  nor full coverage/freshness is claimed.
- [Evidence and limitations](verification/2026-12-14-monitor-1h-status.md),
  including historical gap-classification query timeouts. No code/storage
  changes; application test suites not rerun for this read-only check.

## Owner-authorized temporary web containment — 2026-12-14

- Browser use of `/backend` confirmed. Stopped only `lochin-web` at
  05:57:47 UTC (10:57:47 Asia/Tashkent), retaining the container. Anonymous
  external home/coverage/backend items/backend media/direct-status probes
  all return 502. Gateway, tunnel, stores, workers and other hosts were
  not changed; worker/projector PIDs remain identical and active.
- Retained web/gateway logs do not contain HTTP access events; the three
  backend tunnel error lines match our post-closure probes. Unknown
  visitors' request count is unavailable, not assumed zero.
- Current bundles each have a failed snapshot invocation and a running
  fallback invocation (two scheduler invocations, wrapper retry count 0).
  Completed historical sink reports record conflicts on `item.minted`
  and `listing.created`; exact occurrence totals and counting limits are
  in [the audit](verification/2026-12-14-web-containment-and-apply-audit.md).
- A read-only observer is waiting for both original pending bundles to
  finish before a distinct-item no-listing recount. That recount is
  pending; no retry/conflict/scheduler code or configuration was changed.

## Landing, workspace design and GitHub access — 2026-12-29

- Owner requested a full UI redesign, landing page, GitHub access and fixes
  for slow/unavailable views. Later direction explicitly requires reviewing
  the UI before approving production deployment. Original plan preserved;
  reread §§5, 10–11, 13–14, 16, 19–20 and the current MVP/containment records.
- Built a static animated landing, public GitHub sign-in/setup/error page,
  responsive sidebar workspace and charcoal/lime/light-mode design system.
  Protected existing workspace routes and the previously anonymous `/backend`
  proxy with Auth.js encrypted cookies, PKCE/state, minimal public profile,
  fixed origin and server-only configuration. Public coverage/status remain
  transparency pages. Added the web transport OpenAPI contract and setup guide.
- Verified typecheck/production build and synthetic HTTP access boundaries:
  anonymous HTML redirects; anonymous/invalid/expired proxy requests denied
  without upstream access; minimal session, safe return URLs, all existing
  browsing/search/detail/compare/name tools, exact money and proxy bounds.
  Real GitHub credentials/callback and deployed HTTPS remain unverified.

## Loading behavior and local UI review — 2026-12-29

- Removed landing gateway dependencies, catalog coverage coupling and automatic
  heavy retries. Streamed collection/header/facets/items independently; deferred
  poster enrichment and item history, bounded explicit pagination, disabled
  card/facet prefetch, moved global search facets behind an explicit action,
  and made coverage request-rendered so unavailable build output is not baked
  into it. Core connection errors offer retry/status; missing data stays unknown.
- Local static landing sample: 12.2 ms and zero gateway requests. Synthetic
  HTTP smoke, desktop/mobile visual review and FAQ/poster checks pass. Go vet
  and unit tests pass; Python real HTTP/OpenAPI suite: 298 OK, one skipped.
  Windows host; no Linux race run, DB/Docker changes, live data measurement or
  production performance claim. Catalog search remains page-scoped and labeled.
- [Evidence and limitations](verification/2026-12-29-web-redesign.md). Local
  synthetic design preview is available for the owner's review. Production
  deployment remains pending explicit UI approval; the server is unchanged.

## Reference design and Telegram gifts — 2026-12-29

- Reread §§10.9–10.11 and 19.1. Replaced the initial visual direction with
  the owner's falcn.html reference across the public and protected views.
  The website retains the real GitHub gate and gateway-backed tools.
- Verified five public model TGS responses in memory and checked all five
  in the browser's SVG player. The landing has no gateway dependency.
  Media is hotlinked with upstream credit. No observed facts, original
  artwork files, schema, deployment or database changes were introduced.
- Initial reference build and synthetic smoke passed. Go vet and Go tests
  passed on Windows. The HTTP suite ran 298 tests with one skip in 16.830 s.
  Owner feedback identified a scroll overlap and an unwanted pause control.

## Scroll motion and sign-in revision — 2026-12-29

- Reread §§10.9–10.10 and 19.1. The landing keeps one upstream TGS player,
  moves it without rotation through all sections, and keeps related copy
  and actions together. Removed the footer sentence and pause control.
  Public status lists the media provider. The owner selected Cozy Galaxy
  as the default model, replacing the peach. Manual switching remains.
- Sign-in now uses a full-page layout, the featured model's poster and
  destination-aware text. The real GitHub exchange still needs credentials.
  Verified the hotlink metadata, poster and TGS, rechecked desktop and
  mobile layout, and extended HTTP smoke assertions for the single stage,
  model, sign-in destinations, minimal footer and public credit.
  [Local verification](verification/2026-12-29-web-redesign.md).
  Production remains unchanged pending approval.

## Distinct gift previews and desktop hover — 2026-12-29

- Reread §§10.9–10.10 and 19.1. Added 50 distinct landing background
  collections and 11 different sign-in background collections. Smaller
  displays show fewer. The model picker and sign-in accents use separate
  collections. Only the requested featured Cozy Galaxy appears on both pages.
- Still hotlinks at rest, with TGS playback on desktop mouse hover only.
  The featured landing player continues through the scroll independently.
  Build, typecheck and extended smoke passed. Confirmed desktop preview
  player counts of 0 → 1 → 0 in the browser, plus mobile stills.
  No production changes. See the [review record](verification/2026-12-29-web-redesign.md).

## Collection speed and freshness review — 2026-12-30

- Reviewed §§6.2, 6.8–6.10, 9, 13–14, 19.1 and 20. Public HTTPS
  responded, anonymous collections required login, and coverage failed.
  SSH timed out twice. The status flag for live ingestion is hardcoded.
- Recorded [measurements and proposed filter/refresh design](verification/2026-12-30-collection-performance.md).
  Read-only review. No application, storage or deployment changes,
  authenticated load tests or live source calls. Phase gates remain open.

## Collection query path — 2026-12-30

- Reread §§9.1, 9.5, 13.3 and 14.2. Added catalog-wide predicates before
  pagination, filter-bound catalog cursors, lightweight collection lookup,
  limited item hydration and optional exact prices. Removed the web's
  60-second collection/item cache. Gateway unit tests and OpenAPI validation
  passed. Database tests require the isolated server, currently unreachable.

## Filtered Telegram resale checks — 2026-12-30

- Reread §§6.2, 6.8–6.10, 9.1, 13, 14, 16, 19.1 and 20. Added
  authenticated POST /v1/items:refreshTelegram and the OpenAPI contract.
  The host worker uses broker custody, one in-flight request at 1 start/s,
  bounded queued coalescing and persistent flood parking. The gateway
  resolves exact names to source IDs, verifies returned gifts and prices,
  appends changed observations and checks projection before responding.
  Unchanged prices carry the check time in the response. No absence-based
  removals or inferred full coverage.
- The collection grid renders 24 saved items initially. Filter navigation
  uses the URL and cancels obsolete requests. Telegram resale shows the
  checked first page. Other views show matched prices and a separate list
  of checked listings. Saved pagination remains available.
- Windows go vet ./... and go test ./... passed. HTTP/OpenAPI and Python
  contracts ran 301 tests with one POSIX skip. Web typecheck, production
  build and synthetic smoke passed. Chromium verified Model B, exact decimal
  price, browser back and clear. A local fake worker test coalesced four
  queued duplicate requests and stopped after a simulated flood wait.
- The dedicated server timed out over SSH before authentication. No live
  Telegram calls, deployment, database integrity checks, Linux race run
  or real-data performance measurements. The Phase 1 speed gate remains open.
  [Setup and evidence](verification/2026-12-30-collection-performance.md).

## Real-data collection testing — 2026-12-30

- Reread §§6.2, 9.1, 13, 14.1, 18 and 20. The current host was verified
  via the repository deployment variable, a pinned SSH host key and the
  owner-supplied key. The host also runs the production project. Testing
  used an isolated `lochin-testing` database and a loopback gateway.
- The rollback-only database checks passed. The public-field sample had
  1,593 items and 1,594 active listings across five collections. The
  MightyArm filter matched the original database on slug, both prices
  and observation time. No production data was modified.
- Replaced six sidebar aggregates with one query, preserving distinct
  item counts and excluding stale floors. The paired response hashes
  matched. Sidebar p95 fell from 723.27 to 405.98 ms on the sample. The
  exact filter exceeded 100 ms at p95. No load certification.
- Linux vet and Go unit tests passed. Windows vet, Go tests and 301
  contract tests with one skip passed after the change. The Linux host
  lacks GCC, so the race suite is running in an isolated Go container.
  [Measurements and limitations](verification/2026-12-30-collection-performance.md).

## Live Telegram verification — 2026-12-30

- Reread §§6.2.2, 6.8, 13.3–13.5 and 16. Used the owner's authorized
  pause after shard 1 completed its pending bundle. Resumed the same
  worker and confirmed the next run at 08:22:33 UTC.
- One authenticated live request for MightyArm, Knockout, Porrige and
  Jade Green took 723.7 ms. Telegram returned MightyArm-5 at 2,500 GRAM
  and 114,409 STARS. The latter was 116,973 in the stored sample.
- The isolated projector committed two events, no quarantine. A filtered
  GET matched the live prices. Rollback-only checks passed after ingest.
  No production deployment or SLO claim. [Evidence](verification/2026-12-30-collection-performance.md).
- The isolated Linux Go 1.26.12 container completed the race suite with
  34 passing packages, zero failures and no race warnings. Stopped the
  test PostgreSQL container and retained its volume. The production
  gateway remained healthy and the resumed backfill service active.

## Production collection filters and Telegram refresh — 2026-12-30

- Deployed revision `7b3cfd8` via [the production workflow](https://github.com/falcnio/falcn/actions/runs/52720395008).
  Foundation and schema checks passed. The gateway mounts only the private
  refresh socket. The owner approved reassigning shard 1 after its bundle
  completed. Backfill shard 1 is disabled with its journal retained.
  Shard 0 remains active. The refresh service is enabled and running.
- The production API returned MightyArm-5 in 2,872 ms with 115,479 STARS.
  The signed-in public page then checked Knockout, Porrige and Jade Green
  and displayed one matching resale listing at 12:17:27 UTC, priced at
  2,500 GRAM and 115,477 STARS. The projected row matched both prices and
  observation time. The check covers one filter and one page.
- The public site requires GitHub sign-in. This release does not certify
  the performance target or imply complete listing freshness.

## Falcn symbol and browser icon — 2026-12-30

- Reread §§16.1 and 19.1. The owner requested a simpler symbol after
  reviewing the falcon concept. Used a single gold F with a rounded
  shoulder and parallel angled ends on the landing page's midnight blue.
  The public and workspace headers share the mark. Added SVG, multi-size
  ICO and a 180-pixel home-screen icon.
- Checked the 16-pixel rendering and the landing header at 320, 390
  and 1440 pixels. No header overflow. Windows vet, Go tests, HTTP
  contracts (301 tests, one POSIX skip), web build and synthetic smoke passed.

## Page titles and approved symbol — 2026-12-30

- Reread §19.1. Added page-specific browser titles to the catalog, search,
  comparison, lookup, API reference, coverage, status, usernames, numbers
  and not-found pages. Detail pages use the collection title, gift slug,
  username or formatted number. Collection metadata and the page share
  the same request-scoped read.
- The owner approved the gold F and requested a standalone 512-pixel PNG
  for their own GitHub organization upload. The website uses the approved
  SVG, favicon and home-screen image. Web build, title assertions, HTTP
  smoke, go vet, Go tests and 301 contract tests with one skip passed.
- The [web-only production release](https://github.com/falcnio/falcn/actions/runs/52750069888)
  deployed `0b3c3c4`. The public SVG, ICO and Apple PNG matched local
  files byte for byte. Verified the home, coverage, status and sign-in
  titles over public HTTPS. The signed-in page title checks used fixtures.

## Collection gallery and original gifts — 2026-12-30

- Reread §§6.9, 7.2, 7.5, 7.7, 10.9 and 10.10. A single grid read
  returns all projected collections, observed distinct trait counts and
  optional original-gift records. The default query avoids a listing
  scan. Local search and hover stats work across all 152 public collection
  summaries in the preview. The preview uses synthetic authentication.
- Removed the external artwork provider from the grid, landing, status and
  sign-in pages. The gallery uses animated initials and displays a base
  Stars price when observed. The promotional pages use the Falcn mark.
- The Telegram adapter selects only the original sticker document ID, MIME
  type and base Stars price. The full catalog travels independently of
  the resale sweep. The typed catalog.original_observed event projects
  into nullable collection fields through migration 010. A replay keeps
  the same event ID and an older capture cannot replace a newer record.
- GET /v1/collections/{id}/original resolves a collection ID, exact prefix
  or Telegram gift ID. An unobserved original is null. Both this route
  and GET /v1/collections:grid expose the observation time and decimal
  strings for exact IDs and price. No document credentials, artwork bytes
  or inferred URLs are recorded. The Telegram catalog provides a document,
  and the current rights gate permits upstream hotlinks only.
- Windows vet, Go tests, 301 contract tests with one skip, TypeScript,
  Next build and smoke passed. The isolated PostgreSQL migration and
  rollback-only constraints passed. No production rollout or new live
  Telegram capture was performed for this change.
- Isolated Linux database and HTTP checks covered the three collection
  identifiers, incorrect prefix casing, missing records, anonymous
  denial, older captures and the projection sequence. The first database
  test exposed a missing supply event in the fixture. Added that event
  and reran on a separate test database. The grid returned 151 records
  in 28,617 bytes with no original observations, median 5.83 ms and
  p95 70.18 ms over 20 loopback requests. This is a small sample,
  not a production SLO. Both test databases passed the rollback checks.
- The signed-in web proxy also exposes the two original-gift reads.
  The rebuilt web smoke confirmed authenticated access, anonymous
  denial and rejection of unlisted paths. Checked hover and local
  search with MightyArm in the browser. The 152-card preview has no
  original observations, so it displays initials and observed counts.
- The Linux race suite completed in the isolated Compose project.
  Reran the scheduler and gateway tests after the fixture updates,
  then verified go test -p 1 -race ./... returned zero with 34
  passing packages. The test PostgreSQL container is stopped and
  the isolated volume was retained.

## Speed and owner profile proposal — 2026-12-30

- Owner asked for a plan only. Wrote
  [a proposed build order](speed-and-owner-profiles-plan.md) after reading
  §§9, 11.3, 14, 16 and 19.1, the code, and read-only production counts.
  Not approved. No code, database or deployment changes.

## Landing and collection motion — 2026-12-30

- Owner found the artwork-free pages empty and chose real gift art again.
  Reread §§10.9–10.10 and 19.1. Art is hotlinked from api.changes.tg
  (third party; Telegram artwork rights remain unconfirmed). Nothing is
  stored or re-served.
- Landing: featured animated gift with switcher, floating gifts per scene
  and a two-row gallery strip. Collections: original gift art by exact gift
  ID, hover lift and playback, entrance motion and A–Z / issued / models
  sorting. Motion respects reduced-motion.
- Typecheck, build and synthetic smoke passed. Checked desktop and 375 px
  in the browser with synthetic records. Hover playback was not confirmed.
  Local only; not deployed, awaiting owner review.

## Search page and gallery toolbar — 2026-12-30

- Owner reported squeezed sort buttons and a hard-to-use search form.
  Reread §§9.4, 9.5 and 19.1. Filters now sit beside the results (folded
  behind a button on narrow screens), apply on change and stay in the URL.
  Collections are chosen by name, traits from checklists of the chosen
  collection, and each active filter can be removed on its own.
- Typecheck, build and synthetic smoke passed. Browser check with sample
  records at about 846 px and 375 px. Local only; not deployed.
- Replaced both browser-default dropdowns (collection, sort) with a shared
  `components/Dropdown.tsx`: keyboard and pointer selection, a search box for
  long lists, hidden input for the form. Typecheck, build and smoke passed.
  Browser check: keyboard sort choice, searchable collection choice, phone
  width. Not checked with a screen reader. Choosing needs JavaScript.

## Release, migration 010 and backups — 2026-12-30

- Merged falcnio/falcn#51 (CI passed) and deployed `a543242` with the
  Deploy production workflow (run 52799089818, succeeded).
- Took Lightsail snapshot `falcn-pre-migration-010-202612301706` (still
  `pending` when last read), then applied `010_original_gifts` to production
  with the migration runner (1m47s; `events` locked during validation for up
  to that long).
- Live: public pages responded; landing checked in a browser. Signed-in pages
  not checked. Gateway: collection grid and attributes 200. Attributes returned
  503 once under load. `items:search` (60 rows) measured 11.2 s during the
  restore test, then 9.9, 5.9 and 5.2 s; no pre-release figure to compare.
- Original gift data is not yet ingested, so Stars badges are absent.
- Database dump `falcn-20261230-164048.dump` (714,658,296 bytes) succeeded.
  `falcn-backup.timer` enabled (daily 02:30 UTC). TON timer replaced with the
  30-minutes-after-finish schedule.
- Restore test of that dump passed in 1916 s: checksum OK, 6,840,387 events
  (sequence matches), 920,613 items, 920,207 listings, no invalid indexes,
  constraint checks passed; throwaway container and volume removed. This dump
  predates migration 010, so restoring it needs 010 applied afterwards.
- Checked 2026-12-31 03:10 UTC: the pre-migration snapshot is `available`; the
  first scheduled dump `falcn-20261231-023000.dump` (715,873,163 bytes)
  succeeded, not restore-tested. No automatic Lightsail snapshot was listed
  yet (scheduled from 03:00 UTC).

## Faster search — 2026-12-31

- Reread §§9.3, 9.5 and NFR-01. Measured on production before the change:
  price sort (STARS/GRAM) 14.6-20.0 s, not-listed filter 3.8 s, listed,
  currency and market filters about 2.1 s, default and number sort 0.6-1.5 s,
  one collection under 0.3 s.
- Broad price sorts now read listings in price order (migration
  `011_price_sort_indexes`); narrowed ones keep the previous query, because a
  price-index walk with a narrow filter took 24 s. Exact totals skip unused
  joins and are reused until the projection checkpoint moves.
- Both indexes were built `CONCURRENTLY` on production; EXPLAIN of the new
  page query: 67 ms ascending, 47 ms descending.
- The p95 60 ms target in NFR-01 is not met by this change: a first filtered
  count still takes about 1 s.
- Merged falcnio/falcn#53, recorded migration 011 and deployed `b534275` (run
  52895483752). Gateway timings afterwards (first / repeat): default 0.2 s /
  10 ms; listed, currency, market 0.9-1.8 s / 10-20 ms; STARS price ascending
  1.7 s / 10 ms once reused; GRAM ascending 2.1 s / 10 ms; second page of STARS
  ascending 50 ms with no overlap.
- Still slow: STARS price descending 9.3-13.6 s (25,418 active listings share
  the top price 100000 and all are read to order ties by gift and number);
  not-listed 1.2-3.9 s; number sort about 0.9 s on repeat.

## Gift page, collection page and price order — 2026-12-31

- Owner reported unreadable GRAM prices, a raw NFT address and dated gift and
  collection pages. Prices keep exact digits but drop trailing fraction zeros
  (the 75,000 GRAM listing checked was the stored value, not a unit error).
  NFT addresses show in the user-friendly form with copy and Tonviewer links.
- "Activity unavailable": the history query scanned `events` by payload slug.
  Migration `013_event_slug_history` adds the index.
- Migration `012_listing_item_key` puts `gift_id`/`num` on listings (set by
  trigger) so tied prices are ordered from the index.
- Go tests, 301 contract tests (pinned libraries), web typecheck, build and
  smoke passed; browser check with sample records. Database tests await CI.
  Not deployed.
- Released 2026-12-31: falcnio/falcn#54 merged (CI passed), 920,544 listings
  backfilled in batches (none missing), indexes built `CONCURRENTLY`, deployed
  `4c01039` (run 52898746964), migrations 012 and 013 recorded. Gateway timings:
  STARS price descending 40 ms (was 9.3-13.6 s); BDayCandle-3 history 200 with
  7 events in 0.25 s (was timing out). Signed-in pages not checked visually.

## Trait filters with artwork — 2026-12-31

- Collection and search pages share `components/TraitPicker.tsx`: checkboxes,
  model and pattern artwork hotlinked from api.changes.tg by collection title
  (rights unconfirmed, as for other gift art), backdrop dots from our own
  observed colors, most common first. Typecheck, build, smoke and a browser
  check with sample records passed. Not deployed.

## Untitled collections — 2026-12-31

- 42 of 152 collections have no stored title and none is in the event log. 17
  have gifts; the site now names them by splitting the observed slug prefix
  (display only, all 17 matched an outside name list). 25 have neither a title
  nor gifts and are hidden from the gallery and search filter.
- The projector ignored a title arriving after a row already existed; fixed,
  with a database test (passed in CI). Released as falcnio/falcn#57, deployed
  `22b2cc5` 2026-12-31; signed-in gallery not checked visually. One other
  entry has no gifts but has a name (Telegram Pin, total 1000); still shown.

## Name market pages and site palette — 2026-12-31

- Owner asked for usernames and +888 numbers with owner wallets, Telegram's
  username card colours, and Fragment's design. Adopted Fragment's layout
  patterns (dark slate and blue, centred search, table/card views, detail
  panels) under Falcn's own name and mark; no Fragment logo, font or code.
- Owner wallets show in full `UQ…` form with copy and Tonviewer links (for
  listed names the indexer already stores the seller, not the sale contract).
- Username cards use the rule the owner supplied (Java hashCode of the
  lower-cased name, mod 19) with colours observed on the same-named gift
  backdrops. Not verified against a Telegram client. Fragment's NFT artwork
  uses different colours. Numbers show that official artwork, hotlinked from
  nft.fragment.com (rights unconfirmed).
- Live data: 17,697 usernames and 260 numbers carry a sale price; no auction
  records. Typecheck, build, smoke and a browser check with sample records
  passed. Released as falcnio/falcn#59, deployed `b036261` 2026-12-31. Live
  gateway: name lists 0.00-0.06 s; `state=for_sale` 1.6-2.7 s. Signed-in pages
  not checked visually.

## Username card colour corrected — 2026-12-31

- The hashCode-mod-19 rule released in #59 was wrong (it gave Light Olive for
  a name whose Telegram card is Indigo Dye). Telegram-Android shows the
  colour of the name's Fragment picture, or a server-sent backdrop, and
  cycles colours when it has neither.
- Fragment's colour is SHA-256(name), first four bytes little endian, mod 20:
  fitted on 40 published pictures, then matched 36 unseen ones with no
  mismatch. Checked against one Telegram card (the owner's: colour and owner
  address match). The other 19 colour-to-backdrop pairings are by name and
  similarity; 20 Fragment colours map onto 19 backdrops.
- Card, signs, "Telegram username" label and the `EQ…` owner layout follow the
  owner's screenshot. "Purchased" and "Bought for" are omitted: not collected.
- Released as falcnio/falcn#60, deployed `d3a748f` 2026-12-31. Signed-in page
  not checked visually.

## Purchase date and price for names — 2026-12-31

- Owner asked for Telegram's "Purchased" and "Bought for" rows and approved
  using the connected account. Reread §§4, 6.6 (`fragment.getCollectibleInfo`).
  New `GET /v1/{usernames,numbers}/{value}/purchase`: on demand through the
  broker worker, only for indexed names, memory cache (6 h, 1 h when absent),
  20 lookups a minute, never more than two queue slots. Only the date and
  amounts leave the adapter; nothing is stored.
- Go, 306 contract tests (pinned libraries), typecheck, build and smoke
  passed. The live Telegram call is not yet verified. Not deployed.

## Black and bright blue design — 2026-12-31

- Owner found the site low quality and asked for bright blue and black across
  it, to be shown before any deployment. Black canvas, one bright blue, one
  page width for header and content, larger type and tables, blue logo and
  icons (gold removed), compact phone rows. Telegram's username card colours
  are data and are unchanged.
- Typecheck, build and smoke passed; browser check with sample records at
  1600 px and 375 px. Light theme not rechecked. Not deployed.
- Motion added (`web/app/motion.css`): page and list entrances, drifting
  background light, username card sweep and floating signs, turning sign-in
  rings. All under `prefers-reduced-motion: no-preference`. Smoke passed;
  checked in the preview. Not deployed.
- Released 2026-12-31 as falcnio/falcn#61 (purchase rows, black and blue design,
  motion), deployed `67c4d53`; refresh worker restarted. Live lookup for the
  owner's username: 200 in 0.1 s, 2026-01-18, 10 GRAM, USD 7.03 (their
  Telegram screenshot shows $7.04; cause not established). One live resale
  check after the restart returned 200. Signed-in pages not checked visually.

## Usernames that are not NFTs — 2026-12-31

- Owner asked for Fragment's non-NFT usernames with their backgrounds in a
  "Not owned" category. Fragment has no list of them; they appear only for a
  search. New `GET /v1/usernames:unowned?q=` reads Fragment's public search
  page once per search (no token or private interface, no crawl), keeps
  available/taken/unavailable rows, caches 10 minutes, 20 reads a minute,
  stores nothing. A changed page layout is an error, not "nothing found".
  The gateway image now carries CA roots for this outbound request.
- Card colour follows the SHA-256 rule; it matched all 8 published pictures of
  unminted available names tried. Taken and unavailable names have no picture.
- Go tests (parser also run on real saved pages), contract API tests, build,
  smoke and browser check passed. Not deployed; the server's access to
  fragment.com is untested.
- Released 2026-12-31 as falcnio/falcn#62, deployed `7254bbb`. Live gateway:
  `otabek` 192 available, `durov` taken, `durov123456x` unavailable, 0.05-0.2 s.

## Public documentation page — 2026-12-31

- New public `/docs` (content in `web/lib/docs.ts`): access status, data
  available, limits, conventions, search language and 23 endpoints with trimmed
  real examples. `/developers` redirects there. States that no public API key
  exists and the gateway is reachable only inside the server.
- Found, not fixed: `items:batchGet` listings always report `is_stale:false`,
  without freshness or the second price (`items_extra_db.go`).
- Typecheck, build, smoke and browser check (desktop, 375 px) passed. Not
  deployed.
- Rewritten in plain words (2026-12-31): three-step start, copy-paste tasks,
  word list, per-endpoint field meanings, "Try it" links, endpoint filter, 26
  endpoints. All 12 live links, the cheapest-gifts task and the search samples
  returned 200 against the production gateway (run with the operator key, not
  through a signed-in browser). Smoke and browser checks passed. Not deployed.
- The "Known issue" note was removed; this fix releases with the docs page.

## API keys and per-account limits — 2026-12-31

- Reread FR-19, NFR-10 and §§2, 6.3 for the gift data request; review and
  stages in `docs/gift-data-api-review.md`.
- Migration `014_api_keys` (hash only, GitHub account id), account page, public
  `/api/v1` that accepts only user keys, limits per account (2/s, burst 10,
  5,000 units a day, 30 live lookups an hour) and 20 units/s across all user
  keys. Account routes accept only the server key.
- Go and contract API tests, typecheck, build and smoke passed. The database
  key-store test runs in CI. Released below.

## batchGet freshness and second price — 2026-12-31

- `POST /v1/items:batchGet` now reports listing `is_stale`, `freshness` and
  `price_2`, and item `freshness`, as `GET /v1/items/{slug}` does (plan §11.5,
  §13.3, §13.5). Both routes share one listing query and row decoder; the
  OpenAPI schema already described the fields.
- `go vet`, `go test ./...`, `gofmt` and the contract suite passed. The first
  CI run of `TestDBBatchGetMatchesItemFreshness` against PostgreSQL failed on
  the test's own expectation (GRAM is written with nine decimals); fixed, and
  it then passed. Released below. The compare and lookup pages still show stale
  prices without a label.

## Own copies of gift art — 2026-12-31

- Owner decision: host plain-gift, model and pattern stickers, downloaded with
  the connected account, and keep other services' art out of the product. This
  is plan §10.9 "mirror mode" for these components only; the rights question in
  §10.9 is still open. Item pictures remain Fragment hotlinks.
- The refresh worker copies them when `LOCHIN_MEDIA_DIR` is set: one call at a
  time at up to 1 a second, live requests first, lists rechecked every 6 hours,
  stops below 2 GiB free. `blocked.txt` (one document id a line) is the takedown
  list. The gateway serves them; files are open with their own limit, lists
  need a key.
- Offline tests pass. Nothing has been downloaded yet: the Telegram calls, file
  counts, sizes and whether stickers carry still pictures are unmeasured. The
  website's model, pattern and plain-gift pictures depend on the copies.
- To turn on at release: create `/home/ubuntu/lochin-media` (0755), add
  `LOCHIN_MEDIA_DIR=/home/ubuntu/lochin-media` to the server `.env`, deploy,
  restart `falcn-telegram-refresh`. Release the website after the copy finishes.

## Release of API keys, docs and gift art — 2026-12-31

- falcnio/falcn#63 merged as `3a653d6`. Migration `014_api_keys` applied to
  production; `/home/ubuntu/lochin-media` created and `LOCHIN_MEDIA_DIR` added
  to the server `.env`; gateway deployed, worker restarted, then web deployed.
- Live gateway: gift art list 200 with the server key and 401 without; one
  animation, its JSON and its picture opened without a key; a made-up user key
  401; status reports `media_mirroring`. No gateway errors in the logs.
- Live site: `/`, `/docs`, `/login`, `/status` 200; `/account` redirects when
  signed out; public `/api/v1` 401 without a key and with a made-up one. Signing
  in and creating a key on the live site has not been tried.
- Copying: all 150 listed plain gifts have an animation and a still picture.
  Our database names 8,825 distinct model and pattern stickers, so about 17,700
  files; measured about 0.9 files a second and 24 KB a file, so roughly 5-6
  hours and under 0.5 GB. Not finished when this was written.
- The home page models were still 404 after the web release because their
  collections are late in the queue. The worker now copies those five models
  (`FIRST_MODELS`, matching `web/components/GiftAnimation.tsx`) before the rest.

## Owner wallets for on-chain gifts — 2026-12-31

- Reread FR-02 and §§7.5, 7.7, 8 (ownership precedence). The sales sweep already
  read every collection page, so `-owners` records holders from it with no extra
  TonAPI calls. A gift on sale records the seller, never the sale contract.
- A holder that differs from the stored wallet becomes a final
  `item.owner_changed` with `basis: "state"`: no transaction is claimed and the
  item's `checked_at` is left alone. Transfer history with transactions is still
  to be built; its backfill must not let an older transfer replace a newer
  holder.
- Migration `015_owner_wallets`: `wallet_labels` (projected, cleared by a
  rebuild) and `owner_sweeps` (last completed comparison per collection). t.me
  names are not stored, so a wallet is not tied to a Telegram username.
- API: `owner.label`, `owner.is_contract`, `owner.checked_at`, and
  `GET /v1/items?owner_wallet=`.
- Go, contract, typecheck, build and smoke checks passed. Database tests for
  eventstore, projector, gateway and projector service passed on a throwaway
  PostgreSQL container on the server, including the new holder test. A read-only
  dry run on three live collections matched 607 gifts and built a valid event for
  each.
- Released 2026-12-31 as falcnio/falcn#65 (`b97f171`): migration 015 applied,
  new projector restarted before any new event, gateway and web deployed, sweep
  binary replaced and `-owners` turned on. Previous binaries and script are kept
  beside them as `*.before-owners`.
- First run, a few minutes in: 4,874 of 232,640 on-chain gifts had a wallet,
  no quarantined events, projector not behind. Item, wallet filter and history
  checked through the live gateway. The full run had not finished.
- Open: 2,142 of those 4,874 are held by the wallet TonAPI names "Fragment Gift
  Minter". Our `on_chain` state is derived from Telegram reporting an NFT
  address, so some of these may really be held by Telegram accounts. Not
  checked.

## Who really owns the on-chain gifts — 2026-12-31

Checked with account 1's idle session (about 40 `getUniqueStarGift` reads; only
which fields were filled and whether addresses matched; nothing about people
stored) and with TonAPI.

- Held by "Fragment Gift Minter" (9,249 of 24,972 recorded so far): all 14
  checked have no `owner_address`, only an owner name. They are owned by Telegram
  profiles, so `state: on_chain` and a `ton_wallet` owner are wrong for them.
- Held by a contract (7,744): one gift per contract, the 8 checked share one
  601-byte code, and Telegram GRAM listings cover 7,706. These are per-gift sale
  contracts TonAPI does not recognise (inferred), so the recorded holder is not
  the seller. `holderOf` only resolves sales TonAPI reports.
- Held by a wallet (7,979): 7 of 7 agree with Telegram. `owner_address` can be a
  .ton or .t.me name instead of an address.
- Fixed, not released. Gifts held by the minter become `item.custody_changed`
  (state `in_telegram`, owner hidden, no identity). For contracts TonAPI reports
  no sale for, the sweep reads Toncenter account states in batches: with code
  hash `TelegramSaleCodeHash` the seller and gift address come from the contract
  data, and a mismatch leaves the owner unknown. Other contracts stay holders.
- Go, contract, typecheck, build, smoke and throwaway-PostgreSQL tests passed.
  Read-only trial on three live collections, 938 gifts: 396 held by Telegram,
  258 sellers read from sale contracts, 282 wallets unchanged, 2 unknown.
- To release: replace the projector and restart it BEFORE the new sweep runs
  (the old one skips custody events and would lose them); deploy gateway and
  web; replace the sweep binary and restart the sweep. No migration.


## GitHub profile and API keys — 2026-12-31

- Reread FR-19 and §§11, 16, 18 and 19.3. Auth.js assigns a UUID to
  `user.id` during OAuth. The gateway requires `github:<numeric id>`, so
  the account page received a validation error. The session now uses
  `account.providerAccountId`. Old UUID sessions require a fresh sign-in
  and return to `/account` when opened there.
- The header and account page load the GitHub avatar by numeric ID and
  show initials if the image fails. The account page offers a retry on a
  gateway failure.
- The web smoke suite now exercises the OAuth callback with synthetic GitHub
  responses and checks the owner header, account page and old-session redirect.
  Chrome displayed both images and the initials when the image was blocked.
  Typecheck, build, smoke, Go vet, Go tests and Linux race tests passed.
  The HTTP contract suite ran 312 tests with one POSIX-only permission check skipped on Windows.
  Local verification only. Production sign-in and key creation remain untested.

## Status page and footer navigation — 2026-12-31

- Reread FR-23 and §§11.3, 13.3, 17 and 19.5. The public and workspace
  footers now provide the only links to the status page. The page separates
  API health from feature flags, explains missing totals using the count of
  collections with unknown supply and shows rate observations and freshness.
  Refresh reads current health and FX responses. Coverage retains its
  60-second cache and displays its own observation time.
- The smoke suite checked footer placement, readiness failure and empty
  rates. Headless Chromium checked refresh and layout at 320, 390, 768
  and 1,417 px with synthetic data. No horizontal overflow was observed.
  Typecheck, build, smoke, Go vet, Go tests and Linux race tests passed.
  The HTTP contract suite passed 311 tests with one POSIX-only skip on
  Windows. Local change only.

## GRAM and USDT reference rates — 2026-12-31

- Reread §§6.7, 6.11, 7.3, 11.3, 13.1 and 19.5. The production host
  returned three successful responses per venue for Binance GRAM/USDT
  and Kraken TON/USD plus USDT/USD. The short sample took about one
  second per Binance request and under 120 ms per Kraken request.
- The opt-in spot worker polls at 1.1 s intervals, using observed book
  midpoints and rounding exact USD values once to microdollars. GRAM
  uses the existing lower median and 1% disagreement guard on Kraken's
  direct USD price and the Binance cross converted with Kraken USDT/USD.
  The paths share the USDT leg. USDT is a single Kraken observation.
  This is a reference price. Long-term availability, redistribution
  rights and the two-second freshness target remain unverified.
- Migration 016 adds USDT only to FX. Updated OpenAPI, API docs, generated
  types and Status. Tests cover missing, crossed, delayed and throttled
  books, disagreement and precision. Applied all 16 migrations to a new
  database in lochin-testing. Rollback checks passed with zero ticks
  remaining. The test container health probe timed out, but PostgreSQL
  accepted queries. Stopped the test container after the check.
- PR #69 merged as `eb63aed`. GitHub run 53013328012 verified both
  currencies in the worker image and applied migration 016. The Compose
  migration consumed the remaining shell input, so the workflow passed
  its public checks with the old gateway and web still running. The
  public USDT filter returned 400. Redirected migration stdin and made
  the workflow require the final deployment marker before retrying.

## Radar-orbit landing page redesign — 2026-12-31

- Replaced the scroll-hijacked public landing page (`/`) with a static
  radar-orbit showcase (`web/components/LandingPage.tsx`,
  `web/app/marketing.css`) and removed unused `web/components/LandingArt.tsx`.
  The hero opens directly on the headline and CTAs, followed by an interactive
  3D-tilting gift radar with 5 orbiting priority models from `FIRST_MODELS`,
  an edge-faded capability tape, three guarantee cards, an illustrative
  OpenAPI 3.1 response preview (`price: null` — no fabricated live prices),
  an interactive orb-weaver cursor silk web with upright domain labels, and a
  Radar Horizon footer keeping a single `/status` link.
- Fixed a synchronous `lottie_light` `"DOMLoaded"` race in
  `web/components/GiftAnimation.tsx` that left animated `.tgs` stickers hidden
  when already mounted, and added a single cache-bypass retry for stale media
  responses while preserving all existing exports for gallery pages.
- Updated `web/tests/smoke.mjs` to assert the radar-orbit landing markup and
  keep offline CI execution deterministic; `--serve` preview mode can proxy
  hosted sticker art from `LOCHIN_MEDIA_UPSTREAM` with a local vector Lottie
  fallback after smoke assertions finish.
- Verified locally on Windows (rebased onto `eb63aed`): `npm --prefix web run
  typecheck`, `npm --prefix web run build` (`/` static prerendered),
  `npm --prefix web run smoke` (16.8 ms static landing, zero gateway
  requests), headless Chromium visual check with zero console/network errors,
  `gofmt`, `go vet ./...`, `go test -count=1 ./...`, and the Python HTTP
  contract suite (312 tests OK, 1 POSIX-only skip on Windows). Linux race
  testing runs in GitHub Actions CI; live production deployment is not part of
  this change.

## FX deployment and cache age — 2027-01-01

- PR #70 deployed as `7c5f7c7` in GitHub run 53014260764. The checksummed
  migration was skipped on replay. The gateway and web switched and the
  spot worker started. The authenticated FX endpoint returned 200 with
  GRAM and USDT. The Status page showed both and timestamps advanced.
- Reread §§6.7, 6.11 and 13.1. On 2027-01-01, 25 of 50 worker cycles
  reported `feed_invalid`, alternating with successful writes. Server probes
  observed Kraken cache hits with HTTP Age 0 and 1. The worker now accepts
  one-second cache hits, using the earlier of HTTP Date and the age-adjusted
  receipt time. The GRAM cross uses the older leg. Responses over two seconds
  old are rejected, and duplicate timestamps retain the first stored quote.
  These times describe HTTP observations, not trades. The two-second target
  remains unverified.

## Live gift prices and exact FX quotes — 2027-01-01

- Reread §§6.7, 6.11, 11.5, 13.1 and 19.1. Binance GRAM/USDT and Kraken
  TON/USD reported 0.001 price increments. Kraken USDT/USD reported 0.00001.
  The cross can have more than six fractional digits. Migration 017 stores
  the full decimal alongside the microdollar tick. Older observations retain
  their recorded precision. The worker compares exact rational rates.
- The API returns `usd_per_major_unit` and exact GRAM reference values in
  `price_usd` and `price_2_usd` with `usd_rate`. Missing or stale rates
  suppress conversion. The listing observation has its own freshness.
  Search accepts `offers: true`. USD search ordering uses the event-time
  projection. `items:prices` reads active offers by exact slug in one query.
- Visible tabs share one public rate snapshot per second and recheck gift
  offers and collection floors every ten seconds. These intervals describe
  client refreshes. Marketplace updates still depend on ingestion. Status
  shows the full rate and gift cards show a compact value with exact detail.
- Verified all 17 migrations on a disposable lochin-testing database.
  Rollback checks left zero FX rows. Go vet, unit tests and Linux race tests
  passed. The HTTP contract suite ran 312 tests with one skip. Local browser
  fixtures verified 60 cards sharing rate reads, a changed GRAM amount,
  stale FX suppression, listing removal and Status updates at 390px width.
  Production latency remains unmeasured.
- The first PR #74 PostgreSQL run included a gift seeded by an earlier
  coverage test. Scoped the search regression check to its own collection
  and verified the returned slug alongside the offer.

## Filters kept when returning from a gift (2027-01-01)

- Site links now return to each list as it was last filtered in the same browser
  tab (`web/components/ListMemory.tsx`, sessionStorage): a gift's back link goes
  to the search results it was opened from, or to its filtered collection; the
  collection page's "← Collections" and the menu entries do the same. The menu
  entry of the current page still opens it unfiltered.
- The collections gallery sort order now lives in the URL (`?sort=`).
- Verified locally on Windows: `npm --prefix web run typecheck`, `build`,
  `smoke`, and click-through in the synthetic preview. "Load more" pages and
  scroll position are not restored. Go checks were not run (web-only change);
  not deployed.

## Username search keeps its tab and text — 2027-01-01

- A search with no NFT record no longer redirects to "Not owned": on "All" the
  Fragment results show in place. Status and view tabs keep the search text; an
  exact match opens its page only from the search box and otherwise lists in
  place. Numbers share the same behaviour, without the Fragment fallback.
  Name detail back links return to the list as it was last viewed.
- Verified locally on Windows: `npm --prefix web run typecheck`, `build`,
  `smoke` (new checks for these cases) and a synthetic-preview click-through.
  Go checks were not run (web-only change); not deployed.

## Usernames in every Fragment state — 2027-01-01

- Reread §§3.1 and 6.6. An auctioned name such as `voidx0` was dropped:
  `:unowned` keeps only names that are not NFTs. New
  `GET /v1/usernames:search?q=&status=` returns available, auction, for sale,
  sold, taken and unavailable names with price and end or sale time. Without
  `q` it lists auction, for sale or sold. `:unowned` keeps its contract and now
  reads decimal TON prices.
- Each read is one public Fragment page on demand, first page only (at most 500
  names), cached one minute, sharing the 20-a-minute limit. This extends the
  2026-12-31 search-only reads to the three market lists; no paging or crawl.
- Web: All, On auction, For sale, Sold, Owned and Not owned tabs. For sale is
  now Fragment's list, not our NFT records. Username pages show Fragment's
  current state, including names with no record here. Lists show 100 rows.
- Verified on Windows: `go vet`, `go test ./...`, HTTP contract suite (313,
  1 skipped), web typecheck, build and smoke, a synthetic-preview check at
  desktop and 375px, and a temporary test reading real fragment.com through
  the route, with responses matching the contract. Linux race test not run.
  Not deployed; needs both gateway and web.

## Fragment data stored and served — 2027-01-01

- Owner decision: keep what Fragment's public pages show, including wallets,
  and serve it from our API. Updated plan §§6.1, 6.4, 6.6 and 16, `AGENTS.md`
  and added ADR 0043.
- `GET /v1/usernames/{username}/fragment` returns prices, bids, owners and
  offers with wallets; the username page shows them. Migration 018 keeps names,
  pages and entries, so histories grow past the ten a page carries. The last
  stored page answers, marked `stored`, when Fragment cannot be read.
- `GET /v1/usernames:stored` lists kept names. A collector in the gateway reads
  the market lists and due pages, one read every ten seconds
  (`LOCHIN_FRAGMENT_COLLECT=off` stops it). Numbers are not collected. Names
  gain history only when a visitor or the collector reads them.
- Verified on Windows: `go vet`, `go test ./...`, HTTP contract suite (315,
  1 skipped), web typecheck, build and smoke, and the parser on 13 saved real
  pages. The SQL has not run on a real PostgreSQL yet: the DB test and
  constraint checks run in CI. Not deployed. Deploying needs `deploy_fx` too,
  which is what applies migrations.

## +888 numbers from Fragment — 2027-01-01

- Numbers now follow usernames: `GET /v1/numbers:search`, `/v1/numbers:stored`
  and `/v1/numbers/{number}/fragment`, stored in the migration 018 tables
  (no new migration). The collector shares its one read in ten seconds between
  both; auctions ending within a day are re-read half-hourly, longer ones
  six-hourly.
- Fragment finds part of a number only within a market state, so a search
  without a status needs the whole number. Numbers have no available, taken or
  unavailable state.
- Web: On auction, For sale and Sold tabs; number pages show bids and owners.
- Verified on Windows: `go vet`, `go test ./...`, HTTP contract suite (316,
  1 skipped), web typecheck, build and smoke, the parser on 23 saved real
  pages, and a temporary test reading real fragment.com through the routes with
  responses matching the contract. The changed database test runs in CI. Not
  deployed.

## Name page back link — 2027-01-01

- "← Usernames" did nothing after a name was opened from the search box: the
  remembered list address kept `lookup=1`, which reopened the same name. The
  flag is no longer remembered, and is dropped from addresses already saved in a
  tab. Numbers had the same fault.
- Verified on Windows: web typecheck, build, smoke and a synthetic-preview
  click-through of both. Not deployed.

## Every gift number — 2027-01-01

- Reread §§6.2.2 and 6.9. The backfill had been stopped since 2026-12-30 17:28:
  the strict decoder rejected the catalog's `original` field (fixed, PR #79).
- Measured on the server with account 1: no Telegram account id on 560 gifts, so
  reading owners' profiles is impossible. Plan §6.9.1 and ADR 0044 updated.
- The worker can now alternate listing sweeps with bounded gap batches
  (`BACKFILL_GAPS=1`), with batches marked stored only after the database write.
- Verified: contract tests (backfill 30, coverage measurement 8) and a
  simulation of the worker script on the server in `/tmp`. Not deployed; the
  worker is still stopped.

## Gap reads started — 2027-01-01

- Merged PRs #79 and #80, deployed `2b106ad`, and started `lochin-backfill@0`
  with gap turns at about 07:32 UTC. The stuck batch was written; stored items
  went from 913,760 to 924,519 by 08:15.
- `getUniqueStarGift` drew a 3 s flood wait after 60 reads in a row at one a
  second. A flood ends the run, sleeps 300 s, and four in an hour stop the
  worker. Set `BACKFILL_MAX_PROBES=50` (two batches of 50 then passed) and
  `BACKFILL_FLOOR_EVERY=3600`, since each price-check pass also drew a 21 s wait.
  At this setting gap reads are about 7,000 a day. The limit's window is
  unmeasured.
- Found: every batch fails the database comparison, because active Telegram
  listings (919,692) exceed the snapshot's 500,000 cap. Batches fall back to
  first-observation mode, which never marks a listing removed. Not fixed.

## Sold listings and lookup pace — 2027-01-01

- Reread §§6.2.2–6.2.3 and 6.9. Two causes kept sold gifts listed: the database
  comparison refused to load over 500,000 active listings, and today's full
  sweeps saw 96.7–98.8% of Telegram's reported count, under the 99% bar.
- Bundles are now compared one collection at a time (same events as before,
  checked by test), and the bar is 95%. Evidence over 272 saved sweeps: 92% of
  sweeps from 27–30 December passed 99%, none of 12 today; a listed gift was
  missed twice in a row in 0.036% of cases. Active listings not seen by recent
  sweeps were 7% (12–72 h old) and 17% (under 12 h).
- The worker waits out flood waits up to 60 s and spaces gap reads adaptively,
  and account 1 sweeps the whole catalog (`BACKFILL_SHARD_COUNT=1`).
- Verified: `go test ./...`, contract tests, and a read-only dry run on the
  server (37,446 listings: 2,909 price or miss updates, 19 removals, one
  collection held by the guard; 13 s, 372 MB against 326 MB before). The
  database test of removal runs in CI. Not deployed.

- Deployed 2027-01-01 (PR #81, tag 20270101-de8bfc9); account 1 worker restarted
  08:43 UTC with a new listing round. First hour: 1,992 listings flagged stale;
  waits were served in place and no flood ended a turn; one gap turn did about
  1,500 one-by-one reads and three sweeps in 29 minutes (about 38,000 reads a
  day if that holds; one hour measured).
- Open: the mass-miss guard holds the backlog. Two large sweeps were 31.9% and
  42.4% unseen against Telegram counts that match what the sweep saw, and 3 of
  18 earlier sweeps were over 20%. No first miss from the new program and no
  removal has been seen on the server yet.
- Owner approved switching the guard off for one week to clear the backlog
  (`LOCHIN_LISTING_GUARD_OFF_UNTIL=2027-01-08T12:00:00Z` on account 1's
  worker). It ends by itself; the 20% rule is otherwise unchanged.

## Gift history from Fragment — 2027-01-01

- Reread §§6.1, 6.4, 6.6 and 16. The owner approved reading
  `fragment.com/gift/<slug>` for this, recorded in ADR 0045; `AGENTS.md` and the
  §6.1 source map now name it. Step 2 of ADR 0044.
- Measured on nine real gift pages and two gifts without one, by hand: owner
  wallet and history are there, but **only the newest five changes**, so the mint
  is missing for a gift that has moved often. A gift without a page is redirected
  to the home page. Some pages name the original recipient. While listed on
  another marketplace the owner shown is its sale contract (one gift checked).
- Built: `GET /v1/items/{slug}/fragment` and an "On the blockchain" panel on the
  gift page. A page is read only when a gift seen on chain is opened, at most
  every ten minutes, within the 20 reads a minute shared with names. Migration
  019 keeps the page and every change seen. Only `.ton` wallet domains are kept;
  the recipient line is never read.
- Verified on Windows: `go vet ./...`, `go test ./...`, the contract suite (328
  tests, 1 skipped) with the project's Python environment, web typecheck, build,
  smoke and a synthetic-preview look at both panel states. The parser was also
  run once over the downloaded real pages, which were then deleted; tests use
  synthetic pages.
- Not verified here: migration 019, its constraint checks and the database store
  test need PostgreSQL, which this machine has not; `ops/check-foundation.sh`
  runs all three in CI. Race detector is CI only. No gift listed for sale or
  auction on Fragment and no priced history row was seen. Not merged or deployed.
- Live 2027-01-01 (PR #82, tag 20270101-dd4bbd4, worker restarted 10:16 UTC):
  the first full sweep turn let two collections past the guard, removed 518
  listings that had an earlier miss, and left 24,348 listings missed once. No
  flood wait ended a turn. Not yet seen: the second sweep of those collections.

## Gift history live — 2027-01-01

- Deployed PR #83 (tag 20270101-86b16c3) with gateway, web and the FX step,
  which applied migration 019. Public pages answered after the switch.
- One live read through the API (`ChillFlame-250691`) returned the owner wallet
  and five changes with more on Fragment, and they were stored. Three gifts had
  been read within a minute of the deploy; no more in the following half minute.
- Not checked: how the panel looks, because gift pages need a sign-in.

## Chain ownership history, measurement — 2027-01-01

- Reread §§6.3, 7.7 and 8. Measured TonAPI and Toncenter v3 on six gifts without
  API keys: [verification](verification/2027-01-01-ton-gift-history.md).
  Toncenter gives every transfer and the deployment; Fragment's rows on three
  gifts are the same transfers.
- Found: `ton-gifts-indexer -mode history` would record other gifts' transfers
  from the same trace. It is not what the timer runs.
- Proposed in [ADR 0046](decisions/0046-chain-gift-history.md): read on demand,
  store in the event log, new `/ownership` route.

## Chain ownership history, built — 2027-01-01

- The owner approved ADR 0046. Reread §§6.3, 6.6, 7.7, 8 and 16.
- Built: `GET /v1/items/{slug}/ownership` with its OpenAPI contract; the gift
  page's ownership table now comes from the chain, with Fragment adding its sale
  price and standing in when the chain cannot be read. The mint and each transfer
  are `item.owner_changed` events with basis `history`, which the projector never
  applies to the current owner. Migration 020. `ton-gifts-indexer -mode history`
  is removed.
- Verified on Windows: `go vet ./...`, `go test ./...`, the contract suite, web
  typecheck, build, smoke and a synthetic-preview look at desktop and phone
  widths. The reader's tests are synthetic.
- The built reader was run by hand against live Toncenter, without a key, on the
  six measured gifts, with an in-memory store: all six histories complete,
  listings answered as one change, the mint's first owner as measured, 1.7-3 s a
  gift.
- Not verified here: migration 020, its constraint checks and the database store
  test need PostgreSQL; `ops/check-foundation.sh` runs them in CI. A keyed limit
  was not measured, and no auction, Fragment-listed or burned gift was seen.
- To deploy, in this order: migration 020 (the deploy workflow runs migrations
  only with the FX option); rebuild and restart the projector, which in its
  present version would quarantine basis `history` (`ops/projector-host.sh`
  rebuilds by itself only when `services/projector/replay.go` changes, so remove
  the old binary first); then gateway and web.
  `LOCHIN_TONCENTER_API_KEY` in the server `.env` is optional. Not merged or
  deployed.

## Address links and in-place name search — 2027-01-01

- Wallet and NFT addresses on name pages, name lists and gift pages are blue
  Tonviewer links that drop the middle when they do not fit, as Fragment writes
  them. Owner wallets on name pages and lists now use the "UQ" form, like the
  history tables. The username card shows the same link and a Copy button in
  place of the four-character groups and "View owner on Tonviewer".
- The search box no longer opens an exact match by itself (usernames and
  numbers): it is listed with the other results and opens when clicked.
- Verified on Windows: `go vet ./...`, `go test ./...`, the contract suite (328
  tests, 1 skipped), web typecheck, build and smoke, and a synthetic preview of
  the address styles at desktop and phone widths and of the gift page's
  ownership table on its own. No signed-in gift page was opened. Not deployed.

## Search and collection filter fixes — 2027-01-01

- Reviewed the search and collection-page filters against §§9.3–9.5 and fixed
  ten defects. Query: a facet now leaves out its own filter when it is the only
  clause; a market and a currency describe one listing, and price sorts use only
  the chosen listings; GRAM includes a dual-currency listing's second price
  (Stars still counts the first only, so TON-only gifts stay out).
- Web: a new search shows loading instead of old results; several collections
  are counted and their facet chips named; "Previous page" returns one page (the
  URL keeps passed cursors) and reads "First page" without history; a reversed
  number range is swapped; trait counts follow the sale scope (new
  `telegram_listed_count` on collection attributes); pattern and backdrop start
  closed and their lists no longer trap scrolling.
- Checked: `go vet ./...`, `go test ./...`, web typecheck, webpack build and
  smoke, and the built app against a stub API in the browser. Database tests,
  including the new ones, were skipped (no local PostgreSQL) and the contract
  suite was not run; both run in CI. No query was timed against real data.
- Limits: facet floors still follow neither the market nor the currency; search
  page trait counts for Getgems, Fragment or a currency show all-market listed
  counts.
- Deploy: migration `021_gram_price_indexes`. On the live catalog build its two
  indexes `CONCURRENTLY` first. Not merged or deployed.

## Search filter fixes deployed — 2027-01-01

- Merged falcnio/falcn#87 (`e6431b0`; all CI jobs passed, including the
  database tests). Built both GRAM indexes `CONCURRENTLY` on production (about 5 s
  each, 37 MB each, valid; an ordered GRAM page reads in 2 ms).
- The first deploy run (53174643791) failed at the FX probe before migrating or
  switching anything. By hand the probe returned GRAM in 4 of 8 runs: a fresh
  process often ends with quotes older than the 2 s limit. The second run
  (53175056018) deployed gateway, web and FX and recorded migration 021.
- Gateway, same searches before and after (first read): GRAM filter 1.6 s to
  2.7–3.4 s and 365,903 to 939,235 results; cheapest GRAM 1.5 s to 2.7–3.1 s;
  Stars filter 1.9 s to 2.5–4.0 s. The time is the exact count (2.3–2.7 s in
  `EXPLAIN`); repeats take about 10 ms unless the projector has moved the
  checkpoint. NFR-01's 60 ms is still not met.
- "Getgems + Stars" went from 29 results to 0, correctly: Getgems has 864 active
  listings, all in GRAM. Fragment has no active gift listings, so its market box
  returns nothing.
- `telegram_listed_count` is served on live collection attributes. Public pages
  answered 200. The signed-in filter pages were not opened on the live site.

## FX deploy probe reliability — 2027-01-01

- Reread §§6.7, 6.11 and 13.1. The `deploy_fx` probe failed at random with "FX
  probe did not return both currencies" (all three attempts of run
  53174643791); by hand on the server it returned GRAM in 4 of 8 runs.
- Cause: a one-shot process sets up both connections inside the observation.
  Binance is the slow leg, so Kraken's quote, stamped with a whole-second HTTP
  Date, passed the two-second limit while waiting. A synthetic pair of feeds
  dropped GRAM in 0/10 fetches with Binance 1.0 s behind, 5/10 at 1.4 s and
  8/10 at 1.8 s. From a Windows machine (not the server), a new Binance
  connection took 1.0 s and a reused one 0.23 s.
- `SpotSource` now opens both connections on its first `Fetch` and discards
  those replies before observing, so the probe measures what the long-running
  worker does. The two-second limit and the probe script are unchanged; a feed
  that is down or stays slow still leaves GRAM out. The first cycle of a process
  makes two requests to each venue.
- The test covers a slow new connection, a slow feed and a failing feed, and
  fails without the change. `go vet ./...`, `go test ./...` and the contract
  suite passed on Windows. The race detector was not run locally (no C
  compiler). Kraken was unreachable from that machine and the server was not
  accessed, so the probe has not been tried against the live feeds with this
  change. Not merged or deployed.

## FX probe fix deployed — 2027-01-01

- Merged falcnio/falcn#89 (`695c75a`; all CI jobs passed, including the race
  detector and the database tests).
- FX-only deploy run 53176832185 passed. The probe returned both currencies on
  its first attempt and `fx-spot` was recreated. No new migration; gateway and
  web were not switched.
- Afterwards the public Status page showed GRAM and USDT as fresh, observed at
  17:59:14 UTC.
- Ten further dry runs of the deployed image on the server, each a new
  container as in the deploy script, all returned GRAM and USDT (1.7-2.0 s per
  run). Before the change it returned GRAM in 4 of 8. The failure with a feed
  down was checked only by the synthetic test.

## Chain-only gifts — 2027-01-01

- Reread §§6.3.2, 6.3.4, 6.9 and 16. The chain walk dropped every NFT whose
  address was not already on an item. The last complete production sweep read
  1,853,702 NFTs over 126 collections and matched 246,971, so about 1.6 million
  on-chain gifts were not matched.
- Sampled 300 Chill Flame NFTs from TonAPI without a key: each carries the gift
  number, a media address with the lower-case prefix and the model, backdrop and
  symbol names. None carries rarity, sticker documents or backdrop colors, which
  `item.minted` requires. Some also carry the original sender, recipient and
  message; these are never decoded.
- The owner approved filling rarity and art from the trait names already stored,
  and read-only production counts ([ADR 0047](decisions/0047-chain-only-gifts.md)).
  Read-only queries: 963,260 items, 249,562 with an address; a tiered model
  matched Telegram's crafted flag on every item; all 42,805 trait rows are
  complete; 27 of 153 collections have no prefix and no chain item.
- `ton-gifts-indexer -mint` (off by default, bounded by `-mint-limit`) records
  unknown NFTs and adds the address of a gift stored without one. `-dry-run`
  counts per collection. The projector fills a missing address; one gift stays
  one row.
- Storage, from production table and row sizes: about 2.4 KB a gift (mint and
  owner events with indexes, and the item row), so about 4 GB for 1.6 million,
  on a 7.7 GB database with 18 GB free. Backups grow with it. Projector
  throughput, memory use under load and index effects were not measured. The
  backfill worker's folder already takes 12 GB and is still growing.
- Verified on Windows: `go vet ./...`, `go test ./...` and the contract suite
  (329 tests, 1 skipped). Database tests for eventstore, projector and projector
  service passed in a throwaway PostgreSQL container on the server. The race
  detector runs in CI.
- Production dry run with `-mint` (126 collections, 1,855,313 NFTs, nothing
  written): 1,571,879 gifts would be recorded and 17,713 addresses added. Left
  out: 9,483 unreadable, 4,659 with 814 unstored trait names, 245 whose stored
  traits differ, 222 stored under another address. About 53,000 Getgems and
  Fragment listing events would also be appended.
- **Open, before any `-mint` run:** 3,652 of 251,112 gifts already on record by
  address (1.5%) have metadata that disagrees with the stored number or traits,
  all in Desk Calendar, Myth Mask, Creamy Bowl, Jingle Bells, Resistance Dog and
  Hoarse Horse. The cause was not investigated; new gifts recorded from these
  collections could carry wrong traits.
- Nothing was written to production and nothing is deployed.
- To deploy: remove the old projector binary, rebuild and restart it (the host
  script rebuilds only when `replay.go` changes); then replace the indexer; then
  add `-mint -mint-limit` to the sweep script, with approval.
