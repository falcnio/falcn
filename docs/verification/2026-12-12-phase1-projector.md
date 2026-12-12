# Phase 1 projector lane — verification evidence (2026-12-12)

Lane 2 of 5, branch `phase0-engineering-completion`, in-tree uncommitted
work owned strictly by `libs/projector/*.go` plus this file. No eventstore,
gateway, shared-doc or migration files were edited by this lane (Lane 4
owns `ops/postgres/005*`; its migration was present in-tree in parallel and
was read, not modified, to confirm the contract below).

## Defects addressed

| ID | Defect (5-agent review) | Fix |
|---|---|---|
| HIGH-2 | `ValidatePayload` accepts any JSON object; a sequenced `item.minted={}` failed typed `Validate()` inside the batch transaction, aborting the whole batch, checkpoint never advancing — projection wedged forever. | Pre-validation split + per-event `SAVEPOINT` + `projection_quarantine`; checkpoint advances past the poison event in the same transaction (below). |
| HIGH-5 | Batch query did not select `finality`; pending `item.owner_changed` overwrote current `owner_wallet` as if confirmed. | Batch selects `events.finality`; pending writes only `pending_owner_*`, final writes `owner_*` and clears pending (below). |
| — | 17 of 25 known event families silently checkpoint-advanced; unknown-item listings silently skipped. | Explicit counted outcomes in new `Result` (`Unprojected`, `UnknownType`, `UnknownItem`); checkpoint semantics for unprojected/unknown types deliberately unchanged, justified below. |
| LOW | `listingItemID` matched `(gift_id,num)` only, never slug prefix; wrong-case prefix attached silently (DB trigger backstops mints only). | Case-sensitive prefix verification against the stored item slug; mismatch quarantines instead of attaching. |

## Design

### 1. Poison pill: pre-validate, savepoint, quarantine, advance

- `decideEvent(typ, payload, finality)` is a pure, DB-free pre-validation
  split run for every sequenced row before any statement executes for that
  event. For the 8 projected families it unmarshals and runs the
  per-family `Validate()` from `libs/events/payloads.go`; failures become
  quarantine reasons `invalid_payload` (typed validation) or
  `payload_unmarshal` (malformed JSON). Envelope finality is validated
  for `item.owner_changed` only (`invalid_finality`).
- Application then runs under `SAVEPOINT projector_event` / `RELEASE`.
  A permanent apply error (validation re-check, slug mismatch, or a
  database constraint error such as the items slug-prefix trigger) does
  `ROLLBACK TO SAVEPOINT`, undoes only that event's partial writes, inserts
  the quarantine row, tallies `Quarantined`, and continues the batch.
- Transient failures still abort the whole batch for retry: context
  cancellation/deadline, `sql.ErrConnDone`/`driver.ErrBadConn`, and pq
  SQLSTATEs `40001`, `40P01`, `55P03`, `57P03`, `53300`, `08xxx`.
  Everything else from application is treated as permanent-for-this-event
  and quarantined as `apply_error`.
- Quarantine rows contain only `event_id`, `seq`, and a fixed reason
  class (`invalid_payload`, `payload_unmarshal`, `slug_prefix_mismatch`,
  `invalid_finality`, `apply_error`). Reasons are sanitized through a
  fixed allow-list; driver error text, slugs, wallets and payload bytes
  never reach `projection_quarantine.reason` (plan §8.8; unit-tested).
  Insert is `ON CONFLICT (event_id) DO NOTHING`, so a shadow/checkpoint
  replay cannot duplicate or rewrite a quarantine record.
- The quarantine insert, all applies and the checkpoint update commit in
  the same batch transaction, so the checkpoint can never claim progress
  past an event that was neither applied, counted-skipped, nor quarantined.

### 2. Pending vs final ownership (HIGH-5)

Justification: §6.3.6 publish `pending` immediately, upgrade to `final`
as a second, distinct event (`supersedes`); §12.2 the changefeed emits
both transitions carrying envelope `finality`; §7.7 lists `finality` in
the common envelope and `item.owner_changed` meaning "owner differs from
stored state"; §6.8 "chain finality always wins" with newer
`observed_at` winning only within a trust level. Presenting a pending
chain observation in the current-state `owner_wallet` column would label
unconfirmed data as current ownership, which §6.8/§6.3.6 do not permit.

- The envelope (not the payload — `OwnerChangedPayload` has no finality
  field; `normalize.OwnerChanged` sets envelope finality from the
  transfer observation) is authoritative. The batch query now selects
  `events.finality`.
- `pending`: `UPDATE items SET pending_owner_kind=2,
  pending_owner_wallet=<to>, pending_owner_checked_at=<event_time>,
  last_seq=<seq> WHERE gift_id AND num AND last_seq < seq`. It never
  touches `owner_kind`, `owner_wallet`, `owner_subject_ref`, `checked_at`
  or `updated_at`. `last_seq` moves only as guard bookkeeping so a
  replayed older-seq pending cannot overwrite a newer pending (there is
  no separate pending-seq column in the Lane 4 contract; items.last_seq
  is the shared guard, as in the other applies).
- `final`: sets `owner_kind=2, owner_wallet=<to>, owner_subject_ref=NULL,
  checked_at=updated_at=<event_time>, last_seq=<seq>` and clears all
  three `pending_owner_*` columns, same `last_seq < seq` guard. A final
  superseding its pending is sequenced after that pending
  (`append_event` requires the superseded row to exist first), so its
  seq always passes the guard and final wins over its pending, per §6.8.
  Known limitation, recorded rather than hidden: the Lane 4 contract has
  no per-transfer pending sequence, so ordering between *different*
  transfers follows global `seq` (e.g. a late final for transfer T1
  sequenced after a pending for T2 clears T2's pending). Ordering by
  chain LT would need a contract change beyond this lane.
- `ToWallet == nil` remains an explicit no-op skip for both finalities
  (pre-existing behaviour; a validated payload with no destination
  records no owner in either projection).
- Unknown/empty finality on `item.owner_changed` quarantines
  (`invalid_finality`); it is never guessed final. That guess was HIGH-5.

### 3. Unknown / unprojected types and unknown items: explicit counted skips

Decision: **skip + count, checkpoint still advances — semantics
unchanged, now explicit.** Alternatives considered: quarantine every
unprojected/unknown-type event. Rejected because:

1. 17 of the 25 `events.KnownType` families are known-but-unprojected by
   this projector version (`catalog.attributes_changed`,
   `item.custody_changed`, `item.crafted`, `item.burned`,
   `item.fields_changed`, `sale.completed`, 4× `offer.*`, 3×
   `auction.*`, 2× `media.*`, 2× `system.coverage_gap_*`). Quarantining
   them would flood `projection_quarantine` with legitimate, expected
   abstentions and conflate "not implemented in v1" with poison data,
   and no quarantine-replay tooling exists in this lane to drain it.
2. The event log is immutable and is the rebuild source (§8.6): a future
   projector version rebuilding from snapshot + replay from `seq_cut`
   re-encounters these events and can project them then. A v1 counted
   skip is an abstention by this version, not loss at source.
3. Truly unknown types (`UnknownType`, not in `KnownType`) cannot pass
   envelope validation at append (`Envelope.Validate`, plus Lane 1 /
   migration known-type checks in parallel lanes), so a sequenced unknown
   row implies a future type deployed ahead of the projector. Counting
   makes that spike visible to the runner/operator (and a human can hold
   the projector upstream) without wedging ingest on a type this version
   cannot interpret. No checkpoint-hold mechanism is added by this lane.

Unknown-item projected events (listing whose `(gift_id,num)` is not yet
an item, owner event whose collection slug-prefix or NFT address does not
resolve) are likewise explicit counted skips (`Result.UnknownItem`),
not quarantines: a listing/transfer may legitimately be sequenced before
its mint/NFT mapping, so diverting it permanently to quarantine would
lose ordering-race events. They are no longer silent. This changed the
pre-existing DB test expectation only where that test asserted the
HIGH-5 defect itself (see below).

### 4. Slug prefix on listings (LOW)

`listingItemID` now selects the stored item `slug` and compares its
prefix to the payload slug prefix case-sensitively
(`slugPrefixMismatch`, pure helper). `ids.ParseGiftSlug` preserves case
(plan: observed case-sensitive gift prefixes). Mismatch — including a
wrong-case prefix that matches `(gift_id,num)` — returns a quarantine
error (`slug_prefix_mismatch`); no listing row is written. An absent
payload slug carries no prefix evidence and cannot mismatch, but all
three listing payload `Validate()`s already require a parseable slug, so
in practice absence quarantines earlier as `invalid_payload`. Items'
slugs are already constrained to equal `collections.slug_prefix || '-' ||
num` by the 001 trigger at mint, so comparing against the item slug is
comparing against the observed collection prefix.

### 5. API compatibility and projection version

- `Apply(ctx, limit) (applied, skipped int, err error)` is unchanged.
  Lane 1's runner defines its applier surface as exactly this signature
  (`services/projector/runner.go`, read-only observation), and its
  `ApplyUntilDrained` stops when `applied+skipped == 0`; therefore the
  legacy `skipped` count includes quarantined events
  (`Result.LegacySkipped() = Skipped + Quarantined`), preserving
  `applied + skipped == batch size` on every successful call.
- Additive: `ApplyDetailed(ctx, limit) (Result, error)` and the exported
  `Result` struct (`Applied`, `Skipped`, `Quarantined`, `Unprojected`,
  `UnknownType`, `UnknownItem`). Invariant:
  `Applied + Skipped + Quarantined == batch size`; `Unprojected`,
  `UnknownType`, `UnknownItem` are subsets of `Skipped` (the remainder
  of `Skipped` is valid projected no-ops: duplicate/conflict inserts,
  seq-guard blocks, nil `ToWallet`). On error the returned `Result` is
  zero and the transaction rolls back.
- `projectionVersion` stays `1`. Per §8.6 a new version should run in
  shadow against side tables and swap after row-count/sampled-equality
  checks. This lane has no side tables, and bumping the version in-place
  would replay into the same tables where mint `DO NOTHING` and
  `last_seq` guards block correction of already-projected rows — a
  false repair. Consequence, stated plainly: fresh/disposable databases
  get the corrected behaviour directly; a database that already projected
  pending transfers into `owner_wallet` needs a §8.6 shadow rebuild
  (snapshot + replay into side/fresh tables, then swap) — that rebuild
  is operator/Lane-1-runner work, not claimed by this lane.

### 6. Lane 4 contract conformance

Used exactly as specified, and only in the pending/final-owner and
quarantine paths: `items.pending_owner_kind INT`,
`items.pending_owner_wallet TEXT`, `items.pending_owner_checked_at
TIMESTAMPTZ`, `projection_quarantine(event_id TEXT PK, seq BIGINT,
reason TEXT, quarantined_at TIMESTAMPTZ DEFAULT now())`. The final-owner
`UPDATE` also references the pending columns (to clear them), so owner
events require migration 005. Deployment ordering is therefore:
apply 005 before running this projector. Without 005 the failure is
loud, not silent — a missing quarantine table aborts the batch
transaction (rollback, error returned); pending-column absence with the
quarantine table present quarantines the affected owner event as
`apply_error`, visible in `projection_quarantine`. No DB evidence is
claimed for either path in this lane (below).

## Files changed (this lane only)

- `libs/projector/projector.go` — decision split, savepoints, quarantine,
  `Result`/`ApplyDetailed` (legacy `Apply` preserved), finality-aware
  owner projection, slug-prefix listing check, transient/permanent
  classification.
- `libs/projector/projector_pure_test.go` (new) — DB-free unit tests for
  the decision logic.
- `libs/projector/projector_test.go` — DB-gated tests updated for HIGH-5
  semantics (pending ≠ current; final clears pending) and a new
  poison-pipeline DB test; migration comments now 001–005.
- `docs/verification/2026-12-12-phase1-projector.md` — this file.

## Test evidence

Commands run on the Windows workstation, 2026-12-12:

- `go vet ./libs/projector/...` — passes.
- `go test ./libs/projector/... -count=1 -v` (no database configured) —
  **PASS**: 8 pure tests run (poison-payload decision for all 8 projected
  families, unprojected-17 / unknown-type classification and the
  8+17=25 KnownType accounting, owner finality modes incl.
  invalid-finality quarantine, slug-prefix mismatch table incl.
  wrong-case, `Result` tally invariant and legacy skipped, quarantine
  reason payload-freeness, transient-vs-permanent pq/SQLSTATE
  classification, bad-argument guards); the 4 DB-gated tests **SKIP**
  on `LOCHIN_TEST_DATABASE_URL not set`, as designed.
- `go test ./libs/... -count=1` — passes for every `libs/...` package,
  including `libs/projector`, `libs/eventstore`, `libs/events`,
  `libs/normalize`, `libs/snapshotstats` (all projector `Apply`
  consumers), verifying the preserved legacy signature compiles and
  behaves for existing callers.
- `go vet ./...` — passes.
- `go test ./... -count=1` — **passes for every package** at handoff
  (no database configured, so DB-gated tests skip). During the lane the
  parallel gateway lane's in-flight edits transiently broke its test
  build; that settled before the final run and this lane did not edit
  those files.

### Real-DB evidence (throwaway cluster, migrations 001–005)

Docker is not on PATH on this workstation and the user's local Postgres
on 127.0.0.1:5432 requires credentials this lane does not have (none
guessed). Instead, a throwaway PostgreSQL 17.9 cluster was created with
`initdb --auth=trust` in the approved temp directory
(`%TEMP%\opencode\lochin-pg17-test`, loopback port 55433 only), a fresh
database `lochin_lane2_test` was created, and migrations
001–005 from this tree (including Lane 4's `005_projector_pending_quarantine.sql`)
were applied cleanly (`schema_migrations` shows 001–005). No existing
database, volume or test-server resource was touched. With
`LOCHIN_TEST_DATABASE_URL=postgres://postgres@127.0.0.1:55433/lochin_lane2_test?sslmode=disable`:

- `go test ./libs/projector/... ./libs/snapshotstats/... -count=1 -v` —
  **PASS, no skips**: all 8 pure tests plus
  `TestProjectorNameFlow`, `TestProjectorListingFlow`,
  `TestProjectorCatalogFlow` (now asserting pending writes only
  `pending_owner_*` with current owner still hidden, then final sets
  `owner_*` and clears pending), and `TestProjectorPoisonAndSlugMismatch`
  (poison `item.minted={}` quarantined `invalid_payload`, wrong-case
  listing slug quarantined `slug_prefix_mismatch` with zero listing
  rows for that item, `sale.completed` counted `Unprojected=1`,
  checkpoint at the sale seq, legacy skipped includes quarantined,
  second apply a zero-result no-op).
- Lane interaction found by this run: Lane 1's eventstore now rejects
  typed-invalid payloads at append (`validateTypedPayload`), so the
  poison DB test seeds its poison row through `append_event` SQL
  directly — simulating a pre-hardening sequenced row, which is exactly
  what the projector quarantine must survive. The test comment records
  this.
- Consumer check: `TestReplayRecordedFixturesAgainstTestDB`
  (`services/projector`, Lane 1's runner/replay over this projector)
  **PASS** on a fresh database with the same DSN. (On a reused database
  it fails by design — fixtures dedupe and applied=0 — which was
  confirmed to be shared-state reuse, not a projector change.)
- `libs/snapshotstats` DB test also PASS under the same DSN.

The throwaway cluster was stopped and its temp directory removed after
the runs; the database was disposable and is not retained evidence
beyond this record.

### Still not covered by executed evidence

- Linux race-detector run (`go test -race ./...` on Linux per AGENTS.md)
  was not run from this Windows workstation.
- Pre-005 loud-failure behaviour (quarantine/pending SQL against a
  001–004 database) is reasoned and documented above but was not
  executed; the executed DB runs used 001–005.
- Retroactive repair of databases that already projected pending
  transfers as current owners requires the §8.6 shadow rebuild
  described above; not performed or claimed by this lane.
