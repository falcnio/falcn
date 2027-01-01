#!/usr/bin/env bash
# Lochin backfill worker (ADR 0042): one account, one shard, forever-safe.
#
# Invariants protecting the account (plan 6.2.2 — ban avoidance first):
# - exactly one session per worker; pacing is the adapter's shared
#   1 rps token bucket with one request in flight (never parallelized);
# - a flood wait parks the worker for the full provider wait + margin
#   (park file written by the runner, honored here across restarts,
#   because a fresh process bucket would otherwise forget the park);
# - 10s between invocations after a successful cycle, 300s after an
#   error/no-result cycle (flood park overrides both), so process
#   restarts can never burst above the per-account budget — the in-run
#   1 rps bucket remains the pacing authority;
# - after 6 consecutive runs with zero journal progress (or 6 apply
#   failures) the worker STOPS instead of hammering a possibly
#   quarantined/banned session;
# - every fact is journaled (fsync) before the next upstream call, so
#   SIGTERM/SIGKILL/reboot lose at most one in-flight call.
#
# Env (from systemd EnvironmentFile .env + unit): LOCHIN_DATABASE_URL
# (compose DNS form is rewritten to loopback for host binaries),
# LOCHIN_CUSTODY_TOKEN, LOCHIN_TELEGRAM_API_ID/HASH. BACKFILL_SHARD=i
# selects account envelope acct<i+1> and catalog shard i of 2.
# Secrets are never printed; logs carry counts and static strings only.

set -u
cd "$(dirname "$0")/.." || exit 1
ROOT="$PWD"
SHARD="${BACKFILL_SHARD:?BACKFILL_SHARD is required}"
case "$SHARD" in 0|1) ;; *) echo "invalid shard"; exit 2;; esac
export BACKFILL_HOME="${BACKFILL_HOME:-$HOME/lochin-backfill}"
RESULTS="$BACKFILL_HOME/results$SHARD"
JOURNAL="$BACKFILL_HOME/journal$SHARD"
PARK="$BACKFILL_HOME/park$SHARD.json"
PENDING="$RESULTS/pending-bundle.txt"
BIN="$BACKFILL_HOME/bin"
ENVELOPE="$HOME/lochin-secrets/session-envelope-acct$((SHARD + 1)).json"
mkdir -p "$RESULTS" "$JOURNAL" "$BIN"
export PATH="/usr/local/go/bin:$PATH"

# Host binaries need the loopback Postgres address (server .env uses
# the Compose DNS name). Rewrite only the hostname; never print the DSN.
if [ -n "${LOCHIN_DATABASE_URL:-}" ]; then
  LOCHIN_DATABASE_URL="$(LOCHIN_DATABASE_URL="$LOCHIN_DATABASE_URL" python3 - <<'PY'
import os
from urllib.parse import urlparse, urlunparse
u = urlparse(os.environ["LOCHIN_DATABASE_URL"])
if u.hostname == "postgres":
    u = u._replace(netloc=u.netloc.replace("postgres:", "127.0.0.1:", 1))
print(urlunparse(u))
PY
)"
  export LOCHIN_DATABASE_URL
fi

# Single-instance lock per shard.
exec 9>"$BACKFILL_HOME/worker$SHARD.lock"
if ! flock -n 9; then
  echo "worker shard $SHARD already running; exiting"
  exit 1
fi

child=""
trap 'if [ -n "$child" ]; then kill "$child" 2>/dev/null; fi; exit 0' TERM INT

build_if_stale() {
  out="$1"; shift
  src="$1"; shift
  if [ ! -x "$out" ] || [ "$src" -nt "$out" ]; then
    echo "building $out"
    go build -o "$out" "$@" || exit 1
  fi
}
build_if_stale "$BIN/scheduler" services/scheduler/backfill_bundle.go ./services/scheduler/cmd/scheduler
build_if_stale "$BIN/projector" services/projector/replay.go ./services/projector/cmd/projector

# Gap probing (plan 6.9.1) keeps its own journals: the listing rotation
# archives its journals, and probed numbers must not be probed again.
GAP_JOURNAL="$BACKFILL_HOME/journal-gaps$SHARD"

journal_bytes() {
  find "$JOURNAL" "$GAP_JOURNAL" -type f -name '*.jsonl' -exec stat -c%s {} + 2>/dev/null \
    | awk '{s+=$1} END {print s+0}'
}

no_progress=0
apply_fail=0
last_bytes="$(journal_bytes)"

# Apply one bundle (snapshot diffs first, first-observation fallback).
# Event-append is idempotent (deterministic ids), so re-applying an
# interrupted bundle completes it without duplicating effects.
apply_bundle_file() {
  if ! "$BIN/scheduler" -mode bundle -bundle "$1" -db-snapshot -db-sink \
      >> "$RESULTS/apply.log" 2>&1; then
    echo "apply with snapshot failed; retrying first-observation mode"
    "$BIN/scheduler" -mode bundle -bundle "$1" -db-sink \
      >> "$RESULTS/apply.log" 2>&1 || return 1
  fi
  # A delta bundle is marked stored only now, so a failed write repeats it.
  if [ -f "$1.emitted.json" ]; then
    .venv/bin/python ops/run_backfill.py --mark-applied "$1.emitted.json" \
      >> "$RESULTS/apply.log" 2>&1 || return 1
  fi
}

while true; do
  # Interrupted apply completion: a bundle left pending by a kill/stop
  # is re-applied (idempotently) before any new capture.
  if [ -f "$PENDING" ]; then
    pending_bundle="$(sed -n 1p "$PENDING")"
    pending_tries="$(sed -n 2p "$PENDING")"; pending_tries=${pending_tries:-0}
    if [ -s "$pending_bundle" ]; then
      echo "re-applying pending bundle tries=$pending_tries"
      if apply_bundle_file "$pending_bundle"; then
        rm -f "$PENDING"; apply_fail=0
      else
        pending_tries=$((pending_tries + 1))
        printf '%s\n%s\n' "$pending_bundle" "$pending_tries" > "$PENDING"
        if [ "$pending_tries" -ge 3 ]; then
          echo "STOPPED shard=$SHARD pending apply failed 3 times (manual review required)"
          exit 1
        fi
        sleep 300
        continue
      fi
    else
      rm -f "$PENDING"
    fi
  fi

  # Floor pass is time-based (owner direction): every
  # BACKFILL_FLOOR_EVERY seconds (default unit: 1200 = 20 min) this
  # invocation becomes a floor-only pass instead of a sweep invocation.
  # Invocations process at most 3 collections, so floor passes also run
  # between collections inside a long overall cycle.
  floor_flag=""
  floor_every="${BACKFILL_FLOOR_EVERY:-0}"
  last_floor_file="$RESULTS/last-floor.ts"
  if [ "$floor_every" -gt 0 ]; then
    last_floor=0
    if [ -f "$last_floor_file" ]; then last_floor=$(cat "$last_floor_file"); fi
    now_epoch="$(date +%s)"
    if [ $((now_epoch - last_floor)) -ge "$floor_every" ]; then
      floor_flag="--floor-only"
      echo "$now_epoch" > "$last_floor_file"
    fi
  fi
  stamp="$(date +%Y%m%d%H%M%S)"
  if [ -n "$floor_flag" ]; then
    bundle="$RESULTS/bundle-floor-$stamp.json"
  else
    bundle="$RESULTS/bundle-$stamp.json"
  fi
  rm -f "$PARK"
  echo "run start shard=$SHARD at $(date -u +%FT%TZ)"
  listing_flag=""
  if [ "${BACKFILL_LISTING_ONLY:-0}" = "1" ] && [ -z "$floor_flag" ]; then listing_flag="--listing-only"; fi
  # BACKFILL_GAPS=1: every other invocation reads missing numbers one by one,
  # a bounded batch at a time. BACKFILL_GAP_SHARD_COUNT=1 lets one account
  # cover every collection while the other is busy.
  run_journal="$JOURNAL"; shard_count="${BACKFILL_SHARD_COUNT:-2}"; max_probes=200000; gap_args=()
  max_collections="${BACKFILL_LISTING_COLLECTIONS:-3}"
  if [ "${BACKFILL_GAPS:-0}" = "1" ] && [ -z "$floor_flag" ]; then
    if [ "$(cat "$RESULTS/gap-turn" 2>/dev/null)" = "1" ]; then
      echo 0 > "$RESULTS/gap-turn"
      mkdir -p "$GAP_JOURNAL"
      run_journal="$GAP_JOURNAL"; listing_flag=""; gap_args=(--delta)
      shard_count="${BACKFILL_GAP_SHARD_COUNT:-2}"
      max_probes="${BACKFILL_MAX_PROBES:-1500}"
      max_collections=3
    else
      echo 1 > "$RESULTS/gap-turn"
    fi
  fi
  prio_args=()
  if [ -n "${BACKFILL_PRIORITY_COLLECTIONS:-}" ]; then
    prio_args=(--priority-collections "$BACKFILL_PRIORITY_COLLECTIONS")
  fi
  .venv/bin/python ops/run_backfill.py --live --session broker \
    --envelope-path "$ENVELOPE" --broker-url http://127.0.0.1:8091 \
    --journal-dir "$run_journal" --shard-index "$SHARD" --shard-count "$shard_count" \
    --max-collections "$max_collections" --max-pages 100000 --max-probes "$max_probes" --new-only \
    --pause-longest "${BACKFILL_PAUSE_LONGEST:-60}" \
    --pauses-per-hour "${BACKFILL_PAUSES_PER_HOUR:-20}" \
    --pace-file "$BACKFILL_HOME/pace$SHARD.json" \
    $listing_flag $floor_flag "${gap_args[@]}" "${prio_args[@]}" \
    --park-file "$PARK" --results-dir "$RESULTS" --output "$bundle" \
    > "$RESULTS/last-run.json" 2> "$RESULTS/last-run.err" &
  child=$!
  wait "$child"; rc=$?
  child=""

  # Apply whatever facts were captured (complete or partial). The
  # bundle is recorded pending first; only a clean apply clears it, so
  # an interrupted apply is re-applied idempotently next cycle.
  if [ -s "$bundle" ]; then
    printf '%s\n0\n' "$bundle" > "$PENDING"
    if apply_bundle_file "$bundle"; then
      rm -f "$PENDING"; apply_fail=0
    else
      apply_fail=$((apply_fail + 1))
      echo "apply failed (consecutive=$apply_fail)"
    fi
  fi

  if [ "$rc" -eq 4 ]; then
    stop_reason="$(python3 -c "import json,sys; print(json.load(open(sys.argv[1])).get('stop_reason') or 'skip_rate_exceeded')" "$RESULTS/last-run.json" 2>/dev/null || echo skip_rate_exceeded)"
    echo "STOPPED shard=$SHARD reason=$stop_reason (manual review required)"
    exit 1
  fi

  # Flood rule (owner direction 2026-12-14): a wait over 5 minutes, or
  # more than 3 flood waits within one hour on this shard, stops the
  # worker instead of continuing (account protection over throughput).
  if [ "$rc" -eq 3 ]; then
    park_s="$(python3 -c "import json,sys; print(json.load(open(sys.argv[1])).get('park_seconds') or 0)" "$RESULTS/last-run.json" 2>/dev/null || echo 0)"
    now_epoch="$(date +%s)"
    echo "$now_epoch $park_s" >> "$RESULTS/flood-times.txt"
    awk -v cutoff=$((now_epoch - 3600)) '$1 >= cutoff' "$RESULTS/flood-times.txt" > "$RESULTS/flood-times.tmp" && mv "$RESULTS/flood-times.tmp" "$RESULTS/flood-times.txt"
    flood_count="$(wc -l < "$RESULTS/flood-times.txt")"
    echo "flood recorded park_seconds=$park_s floods_1h=$flood_count"
    if [ "$park_s" -gt 300 ] || [ "$flood_count" -gt 3 ]; then
      echo "STOPPED shard=$SHARD reason=flood_rule park_seconds=$park_s floods_1h=$flood_count (manual review required)"
      exit 1
    fi
  fi

  complete="$(python3 -c "import json,sys; print(json.load(open(sys.argv[1])).get('complete', False))" "$RESULTS/last-run.json" 2>/dev/null || echo False)"
  campaign_complete="$(python3 -c "import json,sys; print(json.load(open(sys.argv[1])).get('campaign_complete', False))" "$RESULTS/last-run.json" 2>/dev/null || echo False)"
  echo "run end shard=$SHARD rc=$rc complete=$complete campaign_complete=$campaign_complete apply_fail=$apply_fail"
  if [ "$complete" = "True" ] && [ "${#gap_args[@]}" -eq 0 ]; then
    echo "worker shard $SHARD COMPLETE"
    exit 0
  fi
  if [ "$campaign_complete" = "True" ]; then
    # Listing-only rotation finished: archive journals and start the
    # next rotation (finished collections re-enter the queue; the
    # two-consecutive-miss rule then applies across rotations).
    start_file="$BACKFILL_HOME/rotation$SHARD.start"
    now_epoch="$(date +%s)"
    duration_s="unknown"
    if [ -f "$start_file" ]; then
      duration_s=$((now_epoch - $(cat "$start_file")))
      rm -f "$start_file"
    fi
    archive="$BACKFILL_HOME/journal$SHARD.archive-$(date +%Y%m%d%H%M%S)"
    mv "$JOURNAL" "$archive"
    mkdir -p "$JOURNAL"
    echo "ROTATION_COMPLETE shard=$SHARD duration_s=$duration_s archived=$archive; next rotation after 600s"
    no_progress=0
    last_bytes="$(journal_bytes)"
    sleep 600
    continue
  fi
  if [ ! -f "$BACKFILL_HOME/rotation$SHARD.start" ]; then
    date +%s > "$BACKFILL_HOME/rotation$SHARD.start"
  fi

  now_bytes="$(journal_bytes)"
  if [ -n "$floor_flag" ] && [ "$rc" -eq 0 ]; then
    # Floor passes do not write journals; a clean rc=0 pass is progress.
    no_progress=0
  elif [ "$now_bytes" -le "$last_bytes" ]; then
    no_progress=$((no_progress + 1))
    echo "no journal progress (consecutive=$no_progress)"
  else
    no_progress=0
  fi
  last_bytes="$now_bytes"
  if [ "$no_progress" -ge 6 ] || [ "$apply_fail" -ge 6 ]; then
    echo "STOPPED shard=$SHARD no_progress=$no_progress apply_fail=$apply_fail (protecting account; manual review required)"
    exit 1
  fi

  # Sleep: flood park honored exactly. Otherwise 10s after a successful
  # cycle (rc=0, apply ok, journal progressed) and 300s after an error
  # or no-result cycle, so restarts never burst the per-account budget
  # (the in-run 1 rps bucket remains the pacing authority).
  if [ -f "$PARK" ]; then
    sleep_s=300
  elif [ "$rc" -eq 0 ] && [ "$apply_fail" -eq 0 ] && [ "$no_progress" -eq 0 ]; then
    sleep_s=10
  else
    sleep_s=300
  fi
  if [ -f "$PARK" ]; then
    until_epoch="$(python3 -c "import json,sys; print(json.load(open(sys.argv[1]))['park_until_epoch'])" "$PARK" 2>/dev/null || echo 0)"
    now_epoch="$(date +%s)"
    wait_s=$((until_epoch - now_epoch))
    if [ "$wait_s" -gt 7200 ]; then wait_s=7200; fi
    if [ "$wait_s" -gt "$sleep_s" ]; then sleep_s="$wait_s"; fi
    echo "flood park honored: sleeping ${sleep_s}s"
  fi
  sleep "$sleep_s"
done
