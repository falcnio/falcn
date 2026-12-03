# Implementation progress

Updated: 2026-12-03 (Asia/Tashkent). Requirements source:
[`lochin-project-plan.md`](../lochin-project-plan.md), v0.2.

## Current checkpoint

**Phase 0 — foundations in progress.** The first executable foundation is built.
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
| Git repository and Go module | Private `lochin-app/lochin` repository created; plan bootstrap committed on `main`; foundation feature branch prepared for PR review; deployment pipeline not configured | §20.2, Appendix D |
| Exact money | Decimal strings, 38 minor-unit digits, TON alias, precision rejection, property/fuzz seed tests; nine-decimal GRAM convention remains provisional | §7.3 |
| Identifier shape | Observed gift prefixes and case, username/number normalization; upstream issuance policy is not guessed | §7.2 |
| Event identity and metadata | Unambiguous SHA-256 identity, distinct finality transitions, sequence metadata, internal-event visibility; no generic raw payload or durable log yet | §7.7, §12.2 |
| Freshness and coverage math | Explicit unknown state; threshold tests; distinct in-supply items; null ratio for empty universe; no live completeness scheduler | §6.9, §13.5 |
| HTTP gateway and OpenAPI | Six implemented routes with GET/HEAD, standard problems, request IDs, conditional schema GET, graceful shutdown; readiness/coverage remain 503 without a source | §11 |
| Storage baseline | Collections, attributes, items, listings, names, media metadata, encrypted-subject boundary and projection checkpoints; exact USD units and integrity constraints | §7.5, §8.8, §16 |
| Local/test platform | Gateway, PostgreSQL 16, Redis, Typesense, ClickHouse, Redpanda; loopback ports and resource caps | §15.1 |
| Tests and CI configuration | Go unit/concurrency checks, real HTTP/OpenAPI contract tests, rollback-only SQL checks; Windows/Linux CI and full-platform job prepared | §18 |
| Operations and continuation | Runbook, metrics, dashboard/alert templates, ADRs, spike register and repository instructions | §17, §20.4 |

Offers, auctions, sales, partner tables, source adapters, complete event payloads,
source fakes, search, API authentication/rate limits, web surfaces, snapshots,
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

Windows/Linux and full-platform CI jobs are configured for pushes and pull
requests in [the private repository](https://github.com/lochin-app/lochin).
Remote execution results must be checked on GitHub before claiming CI passed.
Prometheus/Grafana templates are supplied; monitoring servers are not deployed.
No full-universe latency, production availability, coverage or live freshness
target is inferred from these foundation checks.

## Next work, in plan order

1. Finish Phase 0 source contracts and deterministic fake Telegram/TON fixtures.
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
