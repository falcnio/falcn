# Full-universe backfill runbook (ADR 0042)

Goal: every issued gift 1..end per collection, with custody and
Telegram-market listings, inside the single-account 1 rps budget.
This replaces bounded 200-row samples. Run it collection-subset by
collection-subset; each run writes one bundle that the scheduler
applies idempotently.

## 1. Capture (operator workstation, authorized session)

Dry-run first (no client constructed):

```powershell
.\.venv\Scripts\python.exe ops/run_backfill.py `
  --max-collections 5 --max-pages 100000 --max-probes 20000000
```

Live (broker mode preferred; memory mode mirrors the trial tool):

```powershell
$env:LOCHIN_BACKFILL_CONFIRM = "1"
.\.venv\Scripts\python.exe ops/run_backfill.py --live `
  --session broker --broker-url http://127.0.0.1:8091 --subject-id <uuid> `
  --envelope-path <external-envelope-path> `
  --max-collections 5 --max-pages 100000 --max-probes 20000000 `
  --output results/backfill-top5.json
```

- `--max-pages` bounds resale pages per collection (100/page);
  `--max-probes` bounds total `getUniqueStarGift` gap probes.
- Output must be a new file under `--results-dir` (default `results`).
- The summary prints `complete`: true only when every sweep exhausted
  and every gap was probed (found or slug-invalid). Partial bundles
  are still valid input — they apply facts without fabricating
  removals — but coverage will show the remaining gaps.
- At 1 rps, budget time honestly: probes dominate. A collection with
  450k issued and few listed needs ~450k gap probes ≈ 5+ days at the
  cap. Prefer TON-side discovery first where bindings exist, and run
  collections in the Phase 1 order (top-5 exit gate first).

## 2. Apply (server or local stack with Postgres)

```sh
# first load (no previous state):
go run ./services/scheduler/cmd/scheduler -mode bundle \
  -bundle results/backfill-top5.json -db-sink

# convergence re-runs (previous supply/listings from projection):
go run ./services/scheduler/cmd/scheduler -mode bundle \
  -bundle results/backfill-top5.json -db-snapshot -db-sink
```

Requires `LOCHIN_DATABASE_URL`. Project with the projector runner
(or `go run ./services/projector/cmd/projector`) until the
checkpoint reaches the bundle's last seq, then verify:

- `GET /v1/coverage` — issued/known/gap per collection (denominators
  are real once supply events project; null means never observed).
- `GET /v1/collections/{id}` — issued/total, listed count, floors.
- Item detail — `state` (in_telegram/hosted/on_chain/burned),
  `freshness`, listing `is_stale`.

## 3. Cadence afterwards

- Re-run capture on the scheduler cadence classes (plan §13.1):
  hot collections frequently (resale sweep early-stops upstream in
  the Go resalepoll path; this runner always sweeps to exhaustion —
  bound `--max-pages` to the expected pages for routine refreshes
  and treat the result as partial).
- Mint watch: supply increases between runs become P1_MINT gaps in
  the planner; the next bundle's gap probing covers them.
- TON transfers/sales remain the real-time path (≤5s target) once
  the live-ton bridge is configured; Telegram remains the
  completeness/off-chain path, not a per-second poller.

## Limits (read before claiming coverage)

- Telegram-market listings only in this bundle v1. Getgems/Fragment
  chain listings and MRKT/Portals partner ingest are separate feeds;
  an item absent here may be listed on those venues.
- `market_escrow` custody is not derivable from Telegram alone.
- A bundle proves its own capture completeness (`complete` flag),
  not current upstream state; freshness fields carry the age.
