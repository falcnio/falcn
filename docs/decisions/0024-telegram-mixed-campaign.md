# ADR 0024: A bounded multi-collection Telegram capacity campaign

Date: 2026-12-05. Status: accepted for the Phase 0 measurement tool.
Account-count and planning-acceptance requirements below were superseded by
[ADR 0025](0025-single-account-telegram-budget.md); this original decision is retained as history.
Plan: §6.2.1–6.2.4, §6.10, §16, §18 and §20.2/§20.4.

The first Spike A baseline measured one collection, one detail/value item and
resale pages of one. It cannot establish sustained representative capacity.
The operator currently has one dedicated account. Preserve the original plan,
its four-session prerequisite and the original measurement/report contracts.

Add a separate opt-in campaign with a closed aggregate report. Default to one
request/s over a ten-minute mixed stage, five observed resale-eligible collections,
two distinct items per collection and requested resale pages of 100. Bound all
source calls, stage durations, timeouts, collections and targets. Stop at the
first source/schema error or flood wait; do not retry or move to another account.

Reuse constructor-checked public-field adapters, the high-resolution shared
pacing gate, safe error codes and the existing memory-only login/logout helper.
There is no SQLite session, exported token, raw payload serialization or live
owner/bidder storage. Discovery refuses insufficient or duplicate targets rather
than lowering the sample requirement. Gift identifiers are transient request
context and excluded from reports, including error summaries.

Interleave all four methods, alternate full/conditional catalog reads, rotate
resale collections and rotate exact observed detail/value items. Preserve
requested page size separately from actual returned sizes, selected cohort size
separately from successfully measured distinct targets, and successful RPC
latencies separately from stage elapsed time/shared pacing. Nullable observations
must not become zero. Reports validate configured bounds, counts, interleaving,
spacing, stop ordering, pin digests and explicit incomplete-Spike-A conclusions.
Unsigned report validation does not authenticate source observations.

The tool performs no live request by default when invoked with `--plan` or
`--check`. A live run requires interactive sign-in in the operator's terminal.
No KMS integration, persistent session pool, stable egress verification, production
poller, public route, storage migration, telemetry deployment or safe-capacity
decision is added. The mixed workload is a preliminary experiment, not the final
production load model. Full Spike A remains open until the sustained evidence,
measured demand, session lifecycle and capacity decision exist.

See [the runbook](../../ops/runbooks/telegram-measurements.md) for bounds,
commands, cleanup and the remaining evidence gates.
