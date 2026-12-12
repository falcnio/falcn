#!/usr/bin/env bash
# Phase 1 workers smoke driver — SERVER-SIDE ONLY.
#
# Automates the sequence in ops/runbooks/phase1-workers.md on the
# dedicated test server (ops/server-testing.md). Do NOT run this on a
# laptop/workstation: it builds images and starts/mutates the server
# test stack (migrations are idempotent; the scheduler fixture pass
# appends synthetic events to the test database — see runbook §5).
#
# Prerequisites (server-side, see runbook §1):
#   - Source synced to ~/lochin-testing (allow-listed archive; the
#     archive must not contain .env or secrets, and syncing must not
#     overwrite the server .env or any volume).
#   - Server .env (mode 0600, outside version control) containing
#     LOCHIN_DATABASE_URL and LOCHIN_CUSTODY_TOKEN (>= 32 chars,
#     generated on the server, never printed by this script), plus
#     the custody master-key file it points at. This script checks
#     only that .env exists; it never cats or echoes secret values.
#
# Usage:
#   ops/phase1_workers_smoke.sh [project] [--live-scheduler] [--dry-run]
#     [project]         Compose project name (default: lochin-testing)
#     --live-scheduler  Run the scheduler as a single live-ton pass
#                       (-mode live-ton -db-snapshot -db-sink) instead
#                       of the default offline fixture pass. Without
#                       TonAPI credentials the binary fails closed
#                       (exit 3, summary still printed) — recorded as
#                       an honest outcome, not a wiring failure.
#                       telegram-live remains refused by the binary.
#     --dry-run         Print the step list and exit 0 WITHOUT calling
#                       docker. Safe to run anywhere (reviewer check).
#
# Safety invariants (AGENTS.md + runbook):
#   - Never `down -v`, never volume removal, never reset a volume.
#     The EXIT trap only `stop`s the named workers it may have
#     started: projector-runner, scheduler, custody-broker.
#   - This script publishes no ports itself. The only host publish in
#     the workers profile is custody-broker's loopback-only mapping
#     (127.0.0.1:8091) in compose revisions that define it; the
#     step-f curl probe (when present) targets loopback only.
#   - Secrets are never printed; summary JSON carries counts only.
set -euo pipefail

project="lochin-testing"
live_scheduler=0
dry_run=0

usage() {
  printf 'Usage: ops/phase1_workers_smoke.sh [project] [--live-scheduler] [--dry-run]\n'
}

# --- argument parsing -------------------------------------------------------
project_set=0
for arg in "$@"; do
  case "$arg" in
    --live-scheduler)
      live_scheduler=1
      ;;
    --dry-run)
      dry_run=1
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    -*)
      printf '[smoke] unknown option: %s\n' "$arg" >&2
      usage >&2
      exit 2
      ;;
    *)
      if [[ "$project_set" -eq 1 ]]; then
        printf '[smoke] unexpected argument: %s\n' "$arg" >&2
        usage >&2
        exit 2
      fi
      project="$arg"
      project_set=1
      ;;
  esac
done

# Project-name validation: same pattern as ops/check-foundation.sh.
if [[ ! "$project" =~ ^[a-z0-9][a-z0-9_-]*$ ]]; then
  printf '[smoke] Invalid Compose project name: %s\n' "$project" >&2
  exit 2
fi

# --- dry-run: print the step list, call no docker ---------------------------
if [[ "$dry_run" -eq 1 ]]; then
  cat <<EOF
[smoke] dry-run mode: printing steps only, no docker commands will run
[smoke] project=$project live_scheduler=$live_scheduler
[smoke] step a: cd repo root; verify docker compose available; verify .env exists (existence only)
[smoke] step b: docker compose -p $project --profile workers config --quiet
[smoke] step b: docker compose -p $project --profile workers build migrate projector-runner scheduler custody-broker [+ fx-ingest if present in config]
[smoke] step c: docker compose -p $project --profile workers run --rm migrate
[smoke] step c: second migrate run; count 'skip' lines (idempotent re-run proof)
[smoke] step d: docker compose -p $project --profile workers up -d postgres
[smoke] step d: docker compose -p $project --profile workers run --rm projector-runner -once
[smoke] step d: psql via compose exec postgres: SELECT COALESCE(MAX(last_seq),0) FROM projection_checkpoints; SELECT count(*) FROM events;
[smoke] step e: docker compose -p $project --profile workers run --rm scheduler   # fixture default: -mode replay -fixture /fixtures/telegram-listings.json -db-snapshot -db-sink
[smoke] step e (--live-scheduler only): ... run --rm scheduler -mode live-ton -db-snapshot -db-sink
[smoke] step e: grep captured output for "events_emitted" summary; tolerate fixture-miss / live-ton fail-closed exits when summary present
[smoke] step e2 (runbook §6): second projector-runner -once drain after scheduler; recapture checkpoint + event count
[smoke] step f: docker compose -p $project --profile workers up -d custody-broker; sleep 3; compose ps + logs grep; if rendered config publishes 127.0.0.1:8091, curl -X POST http://127.0.0.1:8091/v1/protect unauthenticated expecting 401
[smoke] step g: if fx-ingest service present in config and FX_FEED_FILE configured: ... run --rm fx-ingest -once -dry-run -source file; else skip with notice
[smoke] step h: print summary JSON as the last line: {migrations,checkpoint,events,scheduler_summary_found,broker_status,fx_status}
[smoke] on EXIT (real runs only): docker compose -p $project --profile workers stop projector-runner scheduler custody-broker  # never down -v
EOF
  exit 0
fi

# --- helpers ----------------------------------------------------------------
log() {
  printf '[smoke] %s\n' "$*"
}

fail() {
  printf '[smoke] ERROR: %s\n' "$*" >&2
  exit 1
}

# --- preflight --------------------------------------------------------------
log "Phase 1 workers smoke starting (project=$project, live_scheduler=$live_scheduler)"

# Run from the repo root regardless of the caller's cwd (same pattern as
# ops/check-foundation.sh).
cd "$(dirname "${BASH_SOURCE[0]}")/.."

command -v docker >/dev/null 2>&1 \
  || fail "docker not found on PATH; this script is SERVER-SIDE ONLY (see ops/server-testing.md)"
if ! docker compose version >/dev/null 2>&1; then
  fail "docker compose plugin not available on the server"
fi
[[ -f .env ]] \
  || fail ".env not found in repo root; create the server .env per ops/runbooks/phase1-workers.md §1 (mode 0600, LOCHIN_DATABASE_URL + LOCHIN_CUSTODY_TOKEN>=32 generated on the server) — never commit it"

# Prefer plain `docker compose`; fall back to sudo when the docker
# daemon is not reachable without it (runbook uses `sudo docker compose`).
compose_cmd=(docker compose -p "$project" --profile workers)
if ! docker info >/dev/null 2>&1; then
  log "docker daemon not reachable without sudo; falling back to 'sudo docker compose'"
  compose_cmd=(sudo docker compose -p "$project" --profile workers)
fi

# EXIT trap: stop ONLY the named workers this script may have started.
# Never `down`, never -v, never any volume operation (AGENTS.md).
cleanup() {
  "${compose_cmd[@]}" stop projector-runner scheduler custody-broker >/dev/null 2>&1 || true
}
trap cleanup EXIT

# Summary fields (counts/statuses only; defaults until measured).
migrations_count=0
checkpoint_value=0
events_count=0
scheduler_summary_found=false
broker_status="not_run"
fx_status="not_run"
overall_status=0

# psql scalar query through the postgres container, unaligned tuples-only.
psql_at() {
  local query="$1"
  "${compose_cmd[@]}" exec -T postgres \
    psql -U lochin -d lochin -At -v ON_ERROR_STOP=1 -c "$query"
}

capture_checkpoint_events() {
  local checkpoint events
  checkpoint="$(psql_at 'SELECT COALESCE(MAX(last_seq),0) FROM projection_checkpoints;')" \
    || fail "psql checkpoint query failed"
  events="$(psql_at 'SELECT count(*) FROM events;')" \
    || fail "psql events count query failed"
  # Trim whitespace defensively; require plain integers.
  checkpoint="${checkpoint//[[:space:]]/}"
  events="${events//[[:space:]]/}"
  [[ "$checkpoint" =~ ^[0-9]+$ ]] \
    || fail "unexpected checkpoint value from psql: '$checkpoint'"
  [[ "$events" =~ ^[0-9]+$ ]] \
    || fail "unexpected events count from psql: '$events'"
  checkpoint_value="$checkpoint"
  events_count="$events"
  log "checkpoint last_seq (max over projections)=$checkpoint_value events=$events_count"
}

# --- step b: config validation + build -------------------------------------
log "step b: validating compose config (--profile workers)"
"${compose_cmd[@]}" config --quiet \
  || fail "docker compose config failed for project '$project' (profile workers)"

# fx-ingest exists only in some compose revisions (added per-round);
# tolerate its absence instead of failing the build.
fx_present=0
if "${compose_cmd[@]}" config --services 2>/dev/null | grep -qx 'fx-ingest'; then
  fx_present=1
fi

build_services=(migrate projector-runner scheduler custody-broker)
if [[ "$fx_present" -eq 1 ]]; then
  build_services+=(fx-ingest)
fi
log "step b: building workers targets: ${build_services[*]}"
"${compose_cmd[@]}" build "${build_services[@]}" \
  || fail "docker compose build failed for: ${build_services[*]}"

# --- step c: migrate (apply, then idempotent re-run) ------------------------
log "step c: running migrate (applies 001-006 idempotently)"
migrate_out=""
migrate_status=0
migrate_out="$("${compose_cmd[@]}" run --rm migrate 2>&1)" || migrate_status=$?
printf '%s\n' "$migrate_out"
[[ "$migrate_status" -eq 0 ]] \
  || fail "migrate exited $migrate_status; do NOT reset the volume or edit a migration — read the error above"

migrations_count="$(printf '%s\n' "$migrate_out" | grep -c 'checksum=' || true)"
migrations_count="${migrations_count//[[:space:]]/}"
[[ "$migrations_count" =~ ^[0-9]+$ ]] && [[ "$migrations_count" -gt 0 ]] \
  || fail "migrate produced no checksum lines; expected one per migration (001-006)"
log "step c: first migrate reported $migrations_count migration(s)"

log "step c: re-running migrate to prove idempotent skip"
migrate2_out=""
migrate2_status=0
migrate2_out="$("${compose_cmd[@]}" run --rm migrate 2>&1)" || migrate2_status=$?
printf '%s\n' "$migrate2_out"
[[ "$migrate2_status" -eq 0 ]] \
  || fail "second migrate exited $migrate2_status (checksum drift or operational failure)"
skip_count="$(printf '%s\n' "$migrate2_out" | grep -c 'skip ' || true)"
skip_count="${skip_count//[[:space:]]/}"
[[ "$skip_count" =~ ^[0-9]+$ ]] \
  || fail "could not count skip lines in second migrate output"
if [[ "$skip_count" -ne "$migrations_count" ]]; then
  fail "second migrate skip count ($skip_count) != first-run migration count ($migrations_count); expected a checksum-checked no-op"
fi
log "step c: second run skipped all $skip_count migration(s) — idempotent"

# --- step d: projector drain + checkpoint capture (baseline) ----------------
log "step d: ensuring postgres is up for projector/checkpoint queries"
"${compose_cmd[@]}" up -d postgres \
  || fail "failed to start postgres dependency"

log "step d: projector-runner -once (drain; 0 applied on a fresh DB is acceptable)"
projector_out=""
projector_status=0
projector_out="$("${compose_cmd[@]}" run --rm projector-runner -once 2>&1)" || projector_status=$?
printf '%s\n' "$projector_out" | tail -n 20
[[ "$projector_status" -eq 0 ]] \
  || fail "projector-runner -once exited $projector_status"

log "step d: capturing checkpoint + event count (pre-scheduler baseline)"
capture_checkpoint_events

# --- step e: scheduler smoke (fixture default, or --live-scheduler) ---------
if [[ "$live_scheduler" -eq 1 ]]; then
  log "step e: scheduler live-ton single pass (--live-scheduler; fail-closed exit 3 without TonAPI credentials is an honest outcome)"
  scheduler_args=(-mode live-ton -db-snapshot -db-sink)
else
  log "step e: scheduler fixture smoke (compose-default offline-safe command: replay fixture + db-snapshot + db-sink)"
  scheduler_args=()
fi

scheduler_out=""
scheduler_status=0
if [[ "${#scheduler_args[@]}" -eq 0 ]]; then
  scheduler_out="$("${compose_cmd[@]}" run --rm scheduler 2>&1)" || scheduler_status=$?
else
  scheduler_out="$("${compose_cmd[@]}" run --rm scheduler "${scheduler_args[@]}" 2>&1)" || scheduler_status=$?
fi
printf '%s\n' "$scheduler_out" | tail -n 50

# Assert only that a counts summary was printed. Exact counts are NOT
# asserted: on an empty/fixture-miss DB the runbook (§5) accepts
# honest outcomes such as events_emitted=0 or a pass error, as long
# as the JSON summary (mode/report/events_emitted/...) is present.
if printf '%s\n' "$scheduler_out" | grep -q '"events_emitted"'; then
  scheduler_summary_found=true
  if [[ "$scheduler_status" -ne 0 ]]; then
    log "step e: scheduler exited $scheduler_status but printed a JSON summary; recording as honest outcome (fixture-miss / fail-closed), not a wiring failure"
  fi
else
  fail "scheduler exited $scheduler_status with no JSON summary (no '\"events_emitted\"' found); see output above"
fi
log "step e: scheduler summary found=$scheduler_summary_found (exit=$scheduler_status)"

# Runbook §6: after the scheduler appends events, drain again and
# recapture so the summary checkpoint reflects the post-scheduler state.
log "step e2: projector-runner -once again after scheduler (runbook §6)"
projector2_out=""
projector2_status=0
projector2_out="$("${compose_cmd[@]}" run --rm projector-runner -once 2>&1)" || projector2_status=$?
printf '%s\n' "$projector2_out" | tail -n 20
[[ "$projector2_status" -eq 0 ]] \
  || fail "post-scheduler projector-runner -once exited $projector2_status"
capture_checkpoint_events

# --- step f: custody-broker startup wiring ----------------------------------
# Broker routes (services/custody/cmd/broker/main.go): POST /v1/protect,
# /v1/project, /v1/session/protect, /v1/session/project, /v1/forget —
# every handler checks the token BEFORE reading the body, so an
# unauthenticated POST returns 401. There is no root/health route, so
# GET / (404) would prove nothing; the probe below POSTs instead.
# Whether a host port exists depends on the compose revision: older
# revisions publish nothing and the broker binds only its container
# loopback (host curl would be refused and prove nothing), while the
# round-4 revision publishes 127.0.0.1:8091:8091. Detect the publish
# from the rendered config and curl only when it is actually there.
log "step f: starting custody-broker (startup wiring; conditional loopback curl probe)"
"${compose_cmd[@]}" up -d custody-broker \
  || fail "failed to start custody-broker"
sleep 3

broker_ps=""
broker_ps="$("${compose_cmd[@]}" ps custody-broker 2>&1)" || broker_ps=""
printf '%s\n' "$broker_ps"

broker_logs=""
broker_logs="$("${compose_cmd[@]}" logs --tail=50 custody-broker 2>&1)" || broker_logs=""
printf '%s\n' "$broker_logs" | tail -n 50

if printf '%s\n' "$broker_logs" | grep -q 'custody broker starting'; then
  broker_status="started"
  log "step f: custody-broker log shows 'custody broker starting' (token-gate passed; token value never logged)"
  # Conditional unauthenticated probe: only when this compose revision
  # actually publishes the broker on host loopback (rendered config
  # shows published: 8091). No token is sent; expect 401.
  broker_published=0
  if "${compose_cmd[@]}" config 2>/dev/null | grep -Eq 'published: "?8091'; then
    broker_published=1
  fi
  if [[ "$broker_published" -eq 1 ]] && command -v curl >/dev/null 2>&1; then
    broker_http_code=""
    broker_http_code="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 -X POST http://127.0.0.1:8091/v1/protect 2>/dev/null)" || broker_http_code=""
    if [[ "$broker_http_code" == "401" ]]; then
      broker_status="started_http401"
      log "step f: unauthenticated POST /v1/protect on 127.0.0.1:8091 returned 401 as expected (auth gate live)"
    else
      broker_status="started_http_unexpected:${broker_http_code:-none}"
      overall_status=1
      log "step f: unauthenticated POST /v1/protect returned '${broker_http_code:-none}', expected 401"
    fi
  elif [[ "$broker_published" -eq 1 ]]; then
    log "step f: broker port 8091 is published but curl is not available; relying on startup logs"
  else
    log "step f: no published broker host port in this compose revision; skipping curl probe (startup logs only)"
  fi
elif printf '%s\n' "$broker_logs" | grep -q 'LOCHIN_CUSTODY_TOKEN'; then
  broker_status="token_gate_failed"
  overall_status=1
  log "step f: custody-broker FAILED the token gate (exit 2 path). Fix .env on the server per runbook §1:"
  log "step f:   grep -q '^LOCHIN_CUSTODY_TOKEN=' .env || printf 'LOCHIN_CUSTODY_TOKEN=%s\\n' \"\$(openssl rand -hex 32)\" >> .env  # >=32 chars, no whitespace"
  log "step f:   chmod 600 .env  # then re-run this script; never print the token"
elif printf '%s\n' "$broker_logs" | grep -q 'custody master key unavailable'; then
  broker_status="master_key_unavailable"
  overall_status=1
  log "step f: custody-broker cannot load the master key. Per runbook §1/§7 the key file lives OUTSIDE the repo (e.g. /home/ubuntu/lochin-secrets/custody-master.hex, 64 hex chars, mode 0600) and LOCHIN_CUSTODY_KEY_FILE_HOST in .env must point at it."
else
  broker_status="unknown"
  overall_status=1
  log "step f: custody-broker neither logged a clean start nor a known gate failure; see logs above"
fi
log "step f: broker_status=$broker_status"

# --- step g: fx-ingest dry-run (only if service + file feed present) --------
log "step g: fx-ingest check"
if [[ "$fx_present" -ne 1 ]]; then
  fx_status="absent"
  log "step g: fx-ingest service not present in this compose revision; skipping"
elif grep -q '^FX_FEED_FILE=' .env; then
  # -dry-run needs no DSN and writes nothing; file source is resolved
  # from FX_FEED_FILE in the container env (values never printed).
  log "step g: FX_FEED_FILE configured in .env; running fx-ingest -once -dry-run -source file"
  fx_out=""
  fx_status_code=0
  fx_out="$("${compose_cmd[@]}" run --rm fx-ingest -once -dry-run -source file 2>&1)" || fx_status_code=$?
  printf '%s\n' "$fx_out" | tail -n 20
  if [[ "$fx_status_code" -eq 0 ]]; then
    fx_status="dry_run_ok"
  else
    fx_status="dry_run_failed:$fx_status_code"
    log "step g: fx-ingest dry-run exited $fx_status_code (recorded honestly; check FX_FEED_FILE passthrough/mount in compose)"
  fi
else
  fx_status="skipped_no_feed"
  log "step g: FX_FEED_FILE not set in .env; skipping fx-ingest dry-run (no feed file present)"
fi
log "step g: fx_status=$fx_status"

# --- step h: summary JSON (last line, counts/statuses only) -----------------
if [[ "$overall_status" -ne 0 ]]; then
  log "smoke finished WITH FAILURES (broker_status=$broker_status); see messages above"
else
  log "smoke finished OK (migrations=$migrations_count checkpoint=$checkpoint_value events=$events_count broker=$broker_status fx=$fx_status)"
fi
printf '{"migrations":%s,"checkpoint":%s,"events":%s,"scheduler_summary_found":%s,"broker_status":"%s","fx_status":"%s"}\n' \
  "$migrations_count" "$checkpoint_value" "$events_count" "$scheduler_summary_found" "$broker_status" "$fx_status"
exit "$overall_status"
