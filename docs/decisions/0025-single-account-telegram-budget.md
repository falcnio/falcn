# ADR 0025: Accept a single-account Telegram planning baseline

Date: 2026-12-05. Status: accepted by the project owner.
Plan: §6.2.2, §6.10, §20.2 and §22.2.
Supersedes the account-count prerequisite in ADR 0024 and the earlier plan.

## Decision

The owner has one dedicated Telegram account, has no three additional accounts,
and considers the current result sufficient for the current scope. Use that
account with one active ingest/test session. Additional accounts, multi-session
scaling and account-versus-IP comparisons do not block acceptance of the current
Phase 0 Spike A baseline. Do not create accounts, duplicate authorization sessions
to claim extra capacity, rotate IPs or switch accounts to bypass a flood wait.

Accept the recorded ten-minute campaign as the current planning evidence:
538 source reads, five collections, ten detail/value items, zero observed source
errors/flood waits and confirmed logout. The target shared start rate of 1 rps
achieved 0.886528 rps. Use one request in flight and a shared configured 1-rps
development cap across the four profiled read methods. This limit is an operating
choice; it is not an inferred upstream ceiling or a guarantee of sustainable
production throughput. If the sole account is limited or unavailable, Telegram
work waits and affected data is honestly delayed/unavailable.

## Boundaries and continuation

The available session count of one is an owner resource decision. It is distinct
from a measured required session count. Preserve the historical JSON reports,
including null safe-rate/session-count fields and `spike_a_complete=false`;
their experiment-time conclusions are not rewritten by later scope acceptance.
New measurements remain opt-in; no further login or load trial is required to
accept this planning baseline.

Higher-rate, repeated/sustained, full-workload and multi-account capacity checks
remain future evidence requirements before any corresponding production claim.
The current result does not establish daily capacity, full catalog coverage,
freshness SLOs, long-term availability or a per-account/IP limit.

Session security remains required: no persisted session until reviewed encrypted
custody and lifecycle controls exist. Existing tests use memory-only sessions and
logout. Original sender/recipient/message and bidder identities remain excluded.
The rest of Phase 0, public API/data work and production acceptance gates are
unchanged. Continue the remaining work using the one-account constraint rather
than treating unavailable accounts as a blocker.

Evidence: [campaign report](../verification/2026-12-05-telegram-campaign.md).
