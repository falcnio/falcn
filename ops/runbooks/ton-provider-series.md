# Bounded provider head latency series

Phase 0 measurement only; see [ADR 0021](../../docs/decisions/0021-bounded-provider-head-series.md).
Install the existing development requirements. Use the two separate external,
owner-only credential files from [provider comparison](ton-provider-comparison.md).
Do not place key material in arguments, source, logs, archives or containers.

Capture to a new file with 2–12 planned rounds; default/maximum is 12:

```powershell
.\.venv\Scripts\python.exe ops/measure_ton_providers.py --capture --rounds 12 --output <new-normalized-series.json>
```

Each round reads Toncenter `/api/v3/masterchainInfo` and TonAPI
`/v2/blockchain/masterchain-head`, alternating which is first. All requests are
sequential, use fresh verified TLS 1.3 connections and wait 4.2 seconds after the
prior response, including between rounds. Maximum 24 requests; socket timeout
15 seconds and response limit 1 MiB. No retry, redirect, polling scheduler or
rate increase is allowed. Stop on the first HTTP/transport/decode error or 429;
preserve a partial stopped record and investigate before any separate later run.

Live stderr contains safe progress counters only. Stdout contains an aggregate
result. Existing output and invalid round budgets are rejected before credentials
or network use. CLI exit 0 means the planned sample completed, not that a production
budget passed. Stopped/unavailable runs exit nonzero. `--tonapi-credentials` and
`--toncenter-credentials` accept protected external paths; replay ignores them.

```powershell
.\.venv\Scripts\python.exe ops/measure_ton_providers.py --replay tests/fixtures/ton-provider-series/completed.json
.\.venv\Scripts\python.exe ops/measure_ton_providers.py --replay tests/recorded/ton-provider-series/2026-12-05-head-baseline.json
```

The [closed schema](../../api/schemas/ton-provider-series.schema.json) excludes
arbitrary fields and personal/source bodies. Python additionally checks alternating
order, planned/attempted budget, first-error stop, UTC ordering/window/pacing,
strict source integers, exact derived counts/quantiles and snapshot digest. The
pacing replay check allows 10 ms accounting tolerance; it is not a clock proof.

Per-method timing summaries use successful calls only, include sample counts and
use nearest-rank selection. No success means null statistics, never zero. For
12 samples, p95 and p99 are the maximum. Failure/rate-limit counts are separate;
successful-round count excludes an incomplete or failed pair. First/last head
sequence and regression counts are observations, not freshness or indexing-lag
claims. Heads at different heights are not compared as conflicting block hashes.

Timings include fresh connection/TLS/request/decode cost. This short sequential
workstation baseline cannot establish representative NFT/event/getter performance,
safe rate ceilings, availability, production tail latency or primary-provider choice.
It does not update the production polling budget or enable failover. Chain proof,
full Spike B and other Phase 0 gates remain open. See
[verification evidence](../../docs/verification/2026-12-05-ton-provider-series.md).
