# Phase 1 workers smoke script — verification (Lane 5, round 4)

- **Date:** 2026-12-12
- **Artifact:** `ops/phase1_workers_smoke.sh` (new, uncommitted)
- **Directive honoured:** the script is for **server execution later**.
  It was NOT run server-side; no Docker, database, or network execution
  happened locally. Local validation was limited to `bash -n`,
  `--dry-run` (a path that calls no docker), argument-error paths, and
  static pattern scans.

## What the script does (steps vs `ops/runbooks/phase1-workers.md`)

| Script step | Runbook section | Behaviour |
| --- | --- | --- |
| header | — | SERVER-SIDE ONLY warning; prerequisites (source at `~/lochin-testing`, server `.env` mode 0600 with `LOCHIN_DATABASE_URL` + `LOCHIN_CUSTODY_TOKEN` ≥32 generated on server, never printed); usage `[project] [--live-scheduler] [--dry-run]`, default project `lochin-testing` |
| a preflight | §1 | cd repo root; project-name regex copied from `ops/check-foundation.sh` (`^[a-z0-9][a-z0-9_-]*$`, exit 2); docker + compose plugin present; `.env` existence checked only (never catted). Plain `docker compose`, falling back to `sudo docker compose` if the daemon is unreachable without sudo (runbook uses sudo) |
| b config/build | §2 | `config --quiet` under `--profile workers`, then build `migrate projector-runner scheduler custody-broker` (+ `fx-ingest` only if present in `config --services`) |
| c migrate ×2 | §3 | `run --rm migrate`; count `checksum=` lines; second run must exit 0 with an equal `skip ` count (idempotent, checksum-checked no-op). Fail-fast; message forbids volume reset / migration edits |
| d projector + capture | §6 (baseline half) | `up -d postgres` (so `exec` has a target), `run --rm projector-runner -once` (0 applied on a fresh DB accepted), then `psql -At` via compose exec: `COALESCE(MAX(last_seq),0)` from `projection_checkpoints` + `count(*) FROM events` |
| e scheduler | §5 | Default: compose-default offline-safe command (fixture replay + `-db-snapshot -db-sink`), no override. `--live-scheduler`: single `-mode live-ton -db-snapshot -db-sink` pass (see Decisions). Asserts only that output contains `"events_emitted"`; nonzero exit with a summary present is recorded as an honest fixture-miss/fail-closed outcome, exact counts never asserted |
| e2 second drain | §6 | `projector-runner -once` again after the scheduler pass, then recapture checkpoint/events, so the summary reflects post-scheduler state (the directive's step d alone would report the pre-scheduler baseline) |
| f broker | §7 | `up -d custody-broker`, `sleep 3`, `ps` + `logs --tail=50`; classifies `started` / `token_gate_failed` / `master_key_unavailable` / `unknown`. Token-gate and master-key failures print the runbook §1 remediation (generate into `.env`, key file outside repo) and set overall exit 1 after the summary. If the rendered config publishes port 8091 (round-4 compose does: `127.0.0.1:8091:8091`), also curls an unauthenticated `POST /v1/protect` expecting 401 → `started_http401` (see Decisions) |
| g fx-ingest | §6.7 / fx-ingest flags | Guarded by `config --services` presence (tolerates compose revisions without the service → `fx_status=absent`). Runs only `-once -dry-run -source file` when `FX_FEED_FILE=` is configured in `.env` (name-only check); else `skipped_no_feed`. Nonzero dry-run exit recorded as `dry_run_failed:<code>`, not fatal |
| h summary | — | Last stdout line: `{"migrations":N,"checkpoint":N,"events":N,"scheduler_summary_found":bool,"broker_status":"...","fx_status":"..."}` — counts/statuses only. (Review caught a trailing log line after the JSON; fixed so JSON is truly last.) |

Safety: `set -euo pipefail`; EXIT trap runs only
`docker compose -p <project> --profile workers stop projector-runner scheduler custody-broker`.
No `down`, no `-v`, no volume operation anywhere (verified by scan —
the only `down -v` occurrences are warning comments). `--dry-run`
never reaches docker: no trap, no `.env`/docker preflight.

## Decisions (evidence-based)

- **Conditional broker curl probe.** `services/custody/cmd/broker/main.go`
  registers only `POST /v1/protect|project|session/protect|session/project|forget`,
  and every handler checks the token before reading the body — so an
  unauthenticated POST returns 401, while GET `/` (no root/health route)
  would be a meaningless 404. Compose revisions differ on reachability:
  round-3 published no host port and the binary refused non-loopback
  binds (host curl would prove nothing); the round-4 in-tree
  `compose.yaml` (Lane 1, landed in parallel during this lane) publishes
  `127.0.0.1:8091:8091` with `LOCHIN_CUSTODY_ALLOW_NONLOOPBACK_BIND=1`
  inside the internal network. The script therefore detects
  `published: 8091` in the rendered `docker compose config` output and,
  only when present (and curl exists), POSTs unauthenticated to
  `http://127.0.0.1:8091/v1/protect` expecting 401; otherwise it relies
  on startup logs. The token is never sent or printed by the probe.
- **fx-ingest absent in current in-tree compose.** Lane 1's compose
  comment states fx-ingest is intentionally not wired (no Dockerfile
  stage yet), so on this revision the script records
  `fx_status=absent`; the guarded dry-run path activates only if a
  later revision adds the service and `FX_FEED_FILE` is configured.
- **`--live-scheduler`** is defined as a single `live-ton` pass with
  `-db-snapshot -db-sink`. Without TonAPI credentials the scheduler
  binary fails closed (exit 3, JSON summary still printed); the script
  records that honestly instead of failing. `telegram-live` stays
  refused by the binary and is never invoked.
- **Checkpoint value** is `MAX(last_seq)` over `projection_checkpoints`
  (`COALESCE(...,0)`), since the table is keyed by
  `(projection, version, partition_key)` and may hold several rows or
  be empty on a fresh DB.
- **fx-ingest flags** verified in `services/fx-ingest/cmd/fx-ingest/main.go`:
  `-once`, `-dry-run` (no DSN needed, writes nothing), `-source file`,
  `-file`/`FX_FEED_FILE`. The script relies on `FX_FEED_FILE` reaching
  the container env; if a compose revision does not pass it through,
  the dry-run exits 2 and is recorded as `dry_run_failed:2`.
- **Fail-fast split:** config/build/migrate/projector/scheduler-summary
  failures exit immediately (trap still stops named workers);
  broker/fx outcomes are recorded and reported in the summary, with
  overall exit 1 if the broker gate failed — so the summary JSON is
  still emitted for triage.

## Local validation executed

```text
$ bash -n ops/phase1_workers_smoke.sh        → exit 0
$ command -v shellcheck                      → NO_SHELLCHECK (not available;
                                               manual shellcheck-style review only)
$ bash ops/phase1_workers_smoke.sh --dry-run → exit 0; step list printed;
                                               no docker invoked (safe path)
$ bash ... 'BAD NAME' --dry-run              → exit 2 (invalid project name)
$ bash ... --bogus                           → exit 2 (unknown option)
$ bash ... --help                            → exit 0
$ bash ... my-proj --live-scheduler --dry-run→ exit 0 (project/live flags parsed)
```

Dry-run output (abridged):

```text
[smoke] dry-run mode: printing steps only, no docker commands will run
[smoke] project=lochin-testing live_scheduler=0
[smoke] step a: cd repo root; verify docker compose available; verify .env exists (existence only)
[smoke] step b: docker compose -p lochin-testing --profile workers config --quiet
[smoke] step b: ... build migrate projector-runner scheduler custody-broker [+ fx-ingest if present in config]
[smoke] step c: ... run --rm migrate
[smoke] step c: second migrate run; count 'skip' lines (idempotent re-run proof)
[smoke] step d: ... run --rm projector-runner -once
[smoke] step d: psql via compose exec postgres: SELECT COALESCE(MAX(last_seq),0) FROM projection_checkpoints; SELECT count(*) FROM events;
[smoke] step e: ... run --rm scheduler   # fixture default ...
[smoke] step e2 (runbook §6): second projector-runner -once drain after scheduler; recapture checkpoint + event count
[smoke] step f: ... up -d custody-broker; sleep 3; compose ps + logs grep; if rendered config publishes 127.0.0.1:8091, curl -X POST http://127.0.0.1:8091/v1/protect unauthenticated expecting 401
[smoke] step g: if fx-ingest service present in config and FX_FEED_FILE configured: ... -once -dry-run -source file; else skip
[smoke] step h: print summary JSON as the last line: {migrations,checkpoint,events,scheduler_summary_found,broker_status,fx_status}
[smoke] on EXIT (real runs only): ... stop projector-runner scheduler custody-broker  # never down -v
```

Static scans: no `docker compose down`, `down -v` (execution),
`volume rm`, or `.env` cat in the script; the EXIT trap names exactly
`projector-runner scheduler custody-broker`; no secret values are
printed (only env-var names in guidance text).

## Not executed (honest list — server evidence still required)

- The real (non-dry-run) path was **not** executed anywhere: no
  `docker compose build/run/up/exec/ps/logs`, no migrations, no
  projector drain, no scheduler pass, no broker start, no fx-ingest
  dry-run, no psql queries. Nothing here claims a server pass.
- **Shellcheck was unavailable** locally; only `bash -n`, dry-run,
  error-path exits, and manual review were performed. Run shellcheck
  on the server (or CI) before first real use.
- Whether `fx-ingest` exists in the deployed compose revision, whether
  `FX_FEED_FILE` is passed into its container, and whether the broker
  loopback probe returns 401 are properties of the deployed compose
  revision (in-tree round-4: broker published, fx-ingest unwired); the
  script detects/guards each case but deployed behaviour is unproven
  until a server run records it.
- First real server run must follow `ops/runbooks/phase1-workers.md` §1
  (server `.env`, token ≥32 chars generated on the server, master-key
  file outside the repo) and its output recorded as evidence per
  AGENTS.md before claiming the smoke passed.
