# ADR 0021: Bounded alternating provider head series

Status: accepted for Phase 0 measurement evidence only.
Date: 2026-12-05. Plan: §6.3.1/§6.3.5, §16, §18, §20.2/§20.4.

A common-block hash match checks compatibility but provides only single request
timings. Add a bounded repeated head-request series before representative source
budget work. Keep it separate from the three-read common-height comparison and
from production provider/failover selection.

Each round reads both public masterchain heads. Alternate the provider queried
first: Toncenter/TonAPI in even rounds, TonAPI/Toncenter in odd rounds, starting
from zero. Accept 2–12 planned rounds, maximum 24 total requests. Reuse the existing
fixed-origin TLS 1.3 transport, response projection, byte/socket limits and isolated
credential routing. Wait 4.2 seconds after each response across round boundaries.
No faster rate option, concurrency, retry, redirect or rate-ceiling probe is added.

Stop at the first source error, including HTTP 429 or malformed required fields.
Keep attempted calls and completed successful pairs distinct. Never fill missing
calls or substitute a zero timing/block. Five synthetic two-round fixtures cover
completion, head regression and early/later failures. Live progress counters contain
only attempted rounds, request count and stop status.

Persist the closed call projection plus planned rounds, fixed pacing and UTC
window. Derive per-method attempt/success/error/rate-limit counts, min/max and
nearest-rank p50/p95/p99 from successful calls only. No successful observations
means null timings and null first/last sequence. Retain provider head regressions
as observations; they do not prove a chain fork or provider fault. Twelve samples
make both p95 and p99 equal the sample maximum; these are empirical statistics,
not estimated production tails or confidence bounds.

Replay validates the source call schema, order, exact budget, early stop, UTC
window and a conservative pacing integrity check. Completion timestamps minus
rounded current-call duration must leave at least 4.19 seconds, allowing 10 ms
rounding/clock accounting tolerance. Capture itself always sleeps 4.2 seconds.
Wall-clock metadata is not a monotonic-clock or source-authentication proof.
Derived summaries and normalized digest are recomputed, with no credential reads
or network calls. The inherited call contract is checked against its original
schema to detect drift.

No raw body, account/creator/owner/bidder data, balance, BOC or credential is saved.
Only public block facts and timings remain. Separate owner-only external provider
files are reused and never uploaded. `chain_verified=false` remains mandatory;
unsigned digest validation is integrity checking only.

Alternating order reduces fixed first/second ordering bias, but these observations
still come from sequential head endpoints, one workstation, fresh connections,
one short window and one credential per provider. They cannot establish safe
polling limits, representative NFT/transfer/getter latency, indexing lag, sustained
availability or which provider should be primary. No public route, canonical event,
storage migration, automated scheduler or completed Spike B is introduced.

The [TonAPI rate/authentication documentation](https://docs.tonapi.io/tonapi)
was checked before the measurement. See [runbook](../../ops/runbooks/ton-provider-series.md)
and [verification](../verification/2026-12-05-ton-provider-series.md).
