# Source-contract checkpoint verification

Date: 2026-12-03 (Asia/Tashkent). Branch: `feat/source-contracts-fixtures`.

## GitHub foundation

Authenticated account `hamroqulovv` has admin access to `lochin-app`.
The private repository is [lochin-app/lochin](https://github.com/lochin-app/lochin).
The plan/bootstrap commit is `c0bbbd4`; the foundation commit is `4b0625e`.
[PR #1](https://github.com/lochin-app/lochin/pull/1) was merged on 2026-12-03 as
`6f67aa4`. [The follow-up PR #2](https://github.com/lochin-app/lochin/pull/2)
targets `main` and contains the source-contract checkpoint.
Its Windows, Ubuntu and platform checks passed on both push and pull-request
runs, including [the PR workflow](https://github.com/lochin-app/lochin/actions/runs/47046425781).

## First source-contract slice

Go vet and unit tests passed, including real HTTP fixture/client round trips,
privacy-field rejection, missing required facts, duplicate keys, case aliases,
hash semantics, cursor progress, provider-independent identity, finality,
cancellation, redirects and failure classification without implicit retries.
Eight Python contract tests passed: four exercise the running gateway and four
validate the source schemas and synthetic fixtures.

A short `FuzzGiftBoundary` run passed 20 executions. It is a smoke run, not a
long fuzz campaign. Initial statement coverage was 79.4% for `libs/sources` and
82.2% for `tests/fakes`.

`BenchmarkGiftObservationDecode`, 200 ms setting, on Windows amd64 with the
local Intel i5-12400, reported 2,077 iterations, 107,669 ns/op, 5.23 MB/s,
45,603 B/op and 1,228 allocs/op. The workload decodes and validates one synthetic
gift. These values describe this JSON correctness prototype, not live API
budgets, the final event codec, filter latency or a production acceptance gate.

The source checkpoint `ff24d77` passed its own
[branch CI run](https://github.com/lochin-app/lochin/actions/runs/47051152002):
Windows/Ubuntu unit and contract jobs, the Linux race detector and the 8-service
platform job. The current PR head still needs its own checks after changes.
No upstream spike is marked complete.

## Authorized Ubuntu server

`verify-source-fixtures.exit` was 0. The captured record is
[`2026-12-03-source-fixtures-server.txt`](2026-12-03-source-fixtures-server.txt).
The existing `lochin-testing` Compose project was updated using an explicitly
allow-listed archive with no key, session, `.env`, `.git` or tool environment.

The build ran the Go tests and produced the gateway and source-fixture targets.
All eight services started. The deployed fixture checker validated catalog
hash behavior, all three gifts (including a tombstone), transfer pagination,
the pending/final pair, uint64 logical-time precision and structured failures.
The foundation HTTP checks and existing/fresh PostgreSQL integrity checks also
passed. No data volumes were reset or applied migrations altered.

No source credentials, live Telegram requests, TON provider calls, personal
identifiers, media downloads, public synthetic projections or new cloud
resources are part of this verification. The fixture services remain on
loopback behind the opt-in `fixtures` profile. Source adapters, event payloads,
the normalizer/projectors and the Phase 0 measurements remain future work.
