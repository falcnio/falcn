# Implementation progress

Updated: 2026-12-03 (Asia/Tashkent). Requirements source:
[`lochin-project-plan.md`](../lochin-project-plan.md), v0.2.

## Current checkpoint

**Phase 0 — bounded Telegram and Toncenter source slices built.**
The first executable foundation was published and merged through
[PR #1](https://github.com/lochin-app/lochin/pull/1), with successful Windows,
Ubuntu and platform GitHub checks. [PR #2](https://github.com/lochin-app/lochin/pull/2)
merged the typed catalog/gift/transfer observations and isolated synthetic source
servers as `d286d87`. PR #3 merged schema pinning, drift review and source probes
as `8aa6b57`. PR #4 merged the public-fact Telegram parser and sanitized replay
as `a1de16d`. The current TON slice adds public NFT transfer/transaction decoding
and provider-reported inclusion checks. This is not complete live source integration.
The Phase 0 exit criteria are not met: no upstream budget measurements,
12 M-document benchmark, renderer decision, legal sign-off, or partner route
validation has been completed. No production data or public MVP is claimed.

The entire plan, sections 0–22 and appendices A–F, was read before implementation.
The original plan is preserved. Relevant sections were reread after each piece:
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
| HTTP gateway and OpenAPI | Six implemented routes with GET/HEAD, standard problems, request IDs, conditional schema GET, graceful shutdown; readiness/coverage remain 503 without a source | §11 |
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

Offers, auctions, sales, partner tables, production source adapters, complete event payloads,
full upstream method coverage, search, API authentication/rate limits, web surfaces, snapshots,
media processing and encryption/key lifecycle are still future work. The storage
baseline and event metadata are not the complete canonical model.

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

Foundation CI passed on [the PR run](https://github.com/lochin-app/lochin/actions/runs/47046425781)
and the branch-push run. Source checkpoint `ff24d77` also passed its
[branch workflow](https://github.com/lochin-app/lochin/actions/runs/47051152002),
including Linux race checks and the 8-service platform. Each subsequent change
still requires its own checks; current PR status is available on
[PR #2](https://github.com/lochin-app/lochin/pull/2).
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
3. Define typed event-family payloads and the privacy/encryption boundary;
   implement transactional global sequence assignment and idempotent projections.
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
- Implementation `94688ef` passed [PR #3 CI](https://github.com/lochin-app/lochin/actions/runs/47057262529)
  on Windows, Ubuntu (including race detector) and the full 8-service platform.
  The diagnostic implementation `7455bdb` also passed
  [all three PR jobs](https://github.com/lochin-app/lochin/actions/runs/47058171134),
  including all 21 Python contracts. Later evidence-only commits change no code;
  their current-head status is available on [PR #3](https://github.com/lochin-app/lochin/pull/3).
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
  dispatched successfully after merge in [run 47061351240](https://github.com/lochin-app/lochin/actions/runs/47061351240).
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
- Implementation `8c48df1` passed [PR #4 CI](https://github.com/lochin-app/lochin/actions/runs/47061912243):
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
  [Its CI run](https://github.com/lochin-app/lochin/actions/runs/47062422733) and
  [PR #4](https://github.com/lochin-app/lochin/pull/4) retain implementation and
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
  Implementation `ed64ba9` passed [Windows, Ubuntu/race and platform CI](https://github.com/lochin-app/lochin/actions/runs/47103000038).
  Dedicated-server verification exited 0 at `2026-12-03T12:12:16Z`: 32 Python
  source/schema checks, Go vet/race, both recorded replays in a network-disabled
  SDK container, full image builds, existing/fresh database integrity and all
  eight loopback-bound services. See [the server log](verification/2026-12-03-toncenter-decoder-server.txt).
  No live credentials, wallets or message bodies were uploaded. Later evidence-only
  commits change no code; [PR #5](https://github.com/lochin-app/lochin/pull/5)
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
  open. Implementation `4585502` passed [Windows, Ubuntu/race and full-platform CI](https://github.com/lochin-app/lochin/actions/runs/47106222224).
  Dedicated-server verification exited 0 at `2026-12-03T12:31:49Z`: 39 Python
  source/schema checks, v2 recorded replay, Go vet/race in a network-disabled
  SDK container, full image builds, existing/fresh database integrity and all
  eight loopback service bindings. See [the server log](verification/2026-12-03-telegram-values-server.txt).
  No credentials or sessions were uploaded and no volume was reset. Later
  evidence-only commits change no code; [PR #6](https://github.com/lochin-app/lochin/pull/6)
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
  [Implementation CI](https://github.com/lochin-app/lochin/actions/runs/47109390975)
  passed Windows, Ubuntu/race and full-platform checks. The later pacing
  correction's verification is recorded separately below.
- The pacing correction and recorded-report privacy checks passed all 62 local
  Python contracts, including the real HTTP/OpenAPI suite. Go, Docker application
  code and migrations are unchanged by this follow-up.
- Corrected implementation `c575db4` passed 58 Ubuntu source/schema contracts,
  offline report validation and an eight-start pacing check at
  `2026-12-03T12:54:43Z` (minimum gap 334.326 ms at a 333.333 ms target, no provider
  calls). See [the follow-up log](verification/2026-12-03-telegram-budget-update-server.txt)
  and [its CI results](https://github.com/lochin-app/lochin/actions/runs/47110165675).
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
  [implementation CI](https://github.com/lochin-app/lochin/actions/runs/47115364396).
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
