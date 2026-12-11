# ADR 0029: Durable PostgreSQL event log and transactional sequence allocation

Status: accepted for the Phase 0/1 foundation.
Date: 2026-12-11. Plan: §5.3, §7.5, §7.7, §8.2, §8.6, §12.2, §18, §20.2/§20.4.

The in-memory Sequencer (ADR 0026) proved envelope semantics but is not
durable. Migration `003_events` adds the `events` table (one row per
canonical event: seq, event_id, type/asset, event/ingestion times, source,
finality, schema version, supersedes link, JSONB payload) and an
`event_sequence` counter row. The single allocation authority is the
plpgsql `append_event` function, which in one transaction locks the counter
row, returns the stored event for an exact re-delivery, rejects the same
event_id with different facts (23505) or an invalid supersedes link (23503),
and otherwise increments the counter and inserts with the next gapless
sequence. Rejected appends consume no sequence, matching the in-memory
rules exactly so the two implementations cannot drift.

`libs/eventstore` is a thin typed caller over database/sql (`lib/pq`, the
first external Go dependency; the `jackc/pgx` module could not be verified
in the development environment — inconsistent sumdb tile on its test
dependency — while `lib/pq` fetched and verified cleanly). `Append`
validates pre-sequence fields, calls `append_event` in one transaction,
reads back the persisted row, and maps SQLSTATEs to `ErrConflict` /
`ErrSupersedes`. The integration test runs against a disposable database
via `LOCHIN_TEST_DATABASE_URL` and is skipped without one; the same
semantics are covered credential-free by rollback-only SQL fixtures in
`tests/integration/postgres_constraints.sql`, exercised on the dedicated
server for existing and fresh databases.

Deferred: projectors into current-state tables (collections/items need
nullable issued/total handling the 001 baseline does not yet allow),
ClickHouse/Redpanda projections, snapshot `seq_cut` cutover semantics,
batched appends, and any live ingestion wiring. No public route changes.
Sequence allocation is serialized through one counter row by design;
partitioning is a later decision if append throughput demands it.
