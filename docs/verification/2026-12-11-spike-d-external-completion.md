# Spike D external contenders — completion attempt (BLOCKED at SSH preflight) — 2026-12-11

Scope: the external-contender side only (Typesense + ClickHouse harnesses and,
if preflight had passed, a 12M Typesense run on the dedicated test server).
This record does **not** amend
[the bounded Spike D benchmark](2026-12-11-spike-d-benchmark.md) or
[ADR 0030](../decisions/0030-filter-engine-gate.md): the 1M gate signal and the
12M stall addendum stand exactly as written. **No new engine numbers are
claimed here.** The server attempt did not start (see Preflight), and no heavy
benchmark was run on the local workstation (owner correction applied: local
work was harness audit/fixes, `py_compile`, and light stub tests only; the
small local stub-test artifacts were deleted afterwards).

## Harness fixes (owned files only)

### `ops/bench_typesense.py`

All pre-existing CLI flags keep their names and defaults
(`--file`, `--reps 200`, `--json`). Added flags are optional.

- **Percentiles — nearest-rank, consistent with prior evidence.**
  The old `int(p*N)-1` truncation was wrong whenever `p*N` was not an
  integer (demonstrated: n=3, p50 returned the 1st sample instead of the
  nearest-rank 2nd). Fixed to `rank = ceil(p*N)`, index `rank-1`. At the
  default 200 reps this is value-identical to the old code for
  p50/p95/p99, so the published 1M numbers remain comparable.
- **Q4 slug-prefix vs token-hit semantics — measured, not normalised.**
  The Q4 query is unchanged in behaviour (`q=Bench000-1`, `query_by=slug`,
  `prefix=true` tokenized text search). The report now records, alongside
  the raw Typesense `found` count, the exact slug string-prefix hit count
  scanned streaming from the dataset (`--q4-prefix-count`, default on;
  `--no-q4-prefix-count` disables) under `queries.q4_slug_prefix.semantics`
  and top-level `q4_semantics`. True slug-prefix matching in Typesense
  would require a dedicated prefix structure/field (e.g. precomputed
  truncated-prefix fields or the Hot Index prefix trie, plan §9.6); the
  harness deliberately does not rewrite Q4 to fake equality with the
  bitmap/ClickHouse prefix semantics.
- **Import — raw NDJSON, streamed (prior multipart fix verified and kept).**
  The 12M path no longer does `Path.read_bytes()` (whole ~3 GB file in
  memory on the client). It now streams the open file via `http.client`
  with `Content-Type: text/plain`, explicit `Content-Length`, and
  `action=upsert&batch_size=1000`. Per-line `success:false` counting,
  `first_failure`, and the collection document count are retained, plus
  `bytes`, `timeout_s`, `expected_documents`, and
  `documents_match_expected`. This is the change that makes a 12M import
  attempt on the small test server feasible at all from the client side.
- **Timeouts and bounded retries.** `--timeout` (default 120 s, unchanged)
  and `--import-timeout` (default 3600 s, unchanged) are per-socket-operation
  bounds; total wall time must additionally be bounded externally
  (`timeout 1500 …`, see operator commands). `--retries` (default 2) with
  exponential `--retry-backoff-s` applies **only to idempotent GET/DELETE**
  on transport errors and HTTP 429/502/503/504. The import POST is never
  blindly retried.
- **Dataset-size parameterization (1M/12M).** `--expected-documents`
  (e.g. `1000000` or `12000000`) verifies the imported `num_documents`;
  a mismatch or any per-line import failure now makes the process exit 1
  (previously exit 0 with failures merely counted) after still emitting
  the JSON report.
- **Clean failure reporting.** Fatal scan/import failures emit a JSON
  report (`stage`, truncated `error`) and exit 1 instead of a bare
  traceback. Per-query warm-up/rep failures are recorded per query
  (`errors`, `first_error`) and the remaining queries still run. The Q2
  concurrency probe (`--workers 20`, `--per-worker 50`, defaults unchanged)
  now collects per-task errors instead of losing the whole run to the
  first exception: `attempted`, `errors`, `first_error`, and
  `achieved_rps` over successful completions are reported.

### `ops/bench_clickhouse.sh`

Positional CLI is backward compatible (`FILE PROJECT REPS`); the expected
document count is an optional 4th argument. Audit-only for ClickHouse in
this run (no server access — see Preflight); the script was not executed
against a real ClickHouse.

- **Nearest-rank percentiles added**, alongside the original fields, so
  lines keep the `label reps=… mean_ms=… best_ms=…` prefix and gain
  `samples=`, `errors=`, `p50_ms=`, `p95_ms=`, `p99_ms=` (integer ms,
  `rank=ceil(p*n/100)`). Earlier output was mean/best only.
- **Docker-exec overhead caveat retained and printed on every run**
  (header comment + `NOTE …` line): each rep spawns a fresh
  `docker compose exec` client, so timings include that overhead and are
  upper-bound reference timings only.
- **Timeouts / bounded retries.** `BENCH_TIMEOUT_S` (default 120),
  `BENCH_IMPORT_TIMEOUT_S` (default 1800), `BENCH_QUERY_RETRIES`
  (default 1, clamped to ≤3) — SELECT reps retry bounded times via
  `timeout -k 5s` where available. The bulk `INSERT` is **never**
  auto-retried (duplicate-row risk after a partial insert); it fails
  cleanly with a labelled error.
- **Dataset-size parameterization.** Optional expected count verifies
  `SELECT count()` after import and aborts before timed queries on
  mismatch. Input validation (non-empty file, positive integer reps/
  timeouts via env) with labelled errors.
- **Clean failure reporting.** A query group whose reps all fail prints
  `status=FAILED`, the remaining groups still run, a summary error is
  printed, and the script exits 1 (previously `set -e` aborted mid-run).
- **Q4 semantics documented in-script:** ClickHouse `LIKE 'Bench000-1%'`
  is true slug string-prefix — explicitly not the Typesense token
  semantics.

## Offline verification (workstation has no Docker — verified)

Lightweight only, per owner correction. No 12M (or larger) dataset was
generated locally; no local Typesense/ClickHouse was run. Local stub-test
artifacts (~0.8 MB in the OS temp dir) were deleted after use (confirmed).

- `python -m py_compile ops/bench_typesense.py ops/benchdata/generate.py`
  — pass.
- `python tests/contract/test_benchdata.py -v` — 2 tests pass
  (deterministic/shaped dataset; 125 collections, unique slugs).
  No existing tests import `bench_typesense.py`, so none were edited.
- Percentile unit checks — pass, incl. the old bug case
  (n=3 p50 → 2nd sample) and n=200 p50/p95/p99 unchanged.
- Typesense harness against a **local stub HTTP server** (not Typesense):
  3,000-row generated dataset imported (server observed raw
  `text/plain`, non-multipart body, 3,000 lines; documents matched
  `--expected-documents 3000`); Q4 reported stub token `found=4` beside
  the true dataset slug-prefix count (111 for that stub dataset);
  sequential queries and the 4×10 concurrency probe completed with
  `errors=0`. Injected stub HTTP 503 on Q2: process exited 1 with a clean
  JSON report, Q2 recorded `errors=1`, the concurrency probe recorded
  40/40 errors, and the other queries still ran. Stub numbers are harness
  evidence only — they are not engine measurements.
- ClickHouse script syntax-checked with Git Bash 5.2 (`bash -n`) and
  exercised against **fake `sudo`/`docker` stubs** on PATH (no Docker):
  success run printed all five groups with `samples=5`, nearest-rank
  fields, and exit 0 (the ~100 ms values are MSYS stub process overhead,
  not ClickHouse); count-mismatch run aborted pre-query with exit 1;
  forced-failure run printed `status=FAILED` for every group, attempted
  all groups, and exited 1. This stub pass caught and fixed one real bug
  (`read -ra` over here-string truncated samples to the first line;
  replaced with `mapfile`).

## Server preflight — BLOCKED (exact blocker)

Per `ops/server-testing.md` (current entry): host
`ubuntu@18.192.122.16` (owner-supplied 2026-12-11 as the current test
server; the previously documented `63.185.87.94` was unreachable that day),
user `ubuntu`, source dir `/home/ubuntu/lochin-testing`, Compose project
`lochin-testing`. The repo doc does not name a specific key file; it says
to use the user-supplied PEM from outside the repository.

Workstation checks (existence only — no key contents were read, printed,
or copied anywhere):

- No Docker on this workstation (`docker` command not found), so all
  Docker-side work was always server-only.
- Git OpenSSH 10.2p1 (`C:\Program Files\Git\usr\bin\ssh.exe`, the
  hybrid-KEX client measured in the repo doc) and the Windows OpenSSH
  9.5p2 both exist; `known_hosts` exists in `~/.ssh`.
- The sole `*.pem` private-key file in `~/.ssh` exists (candidate key;
  contents never inspected). The local SSH config contains no host block
  for the current host (checked alias/identity-file metadata only).

One bounded SSH probe was attempted (the single probe permitted):

```
& 'C:\Program Files\Git\usr\bin\ssh.exe' -i <external-pem> `
  -o BatchMode=yes -o ConnectTimeout=10 -o StrictHostKeyChecking=yes `
  -o IdentitiesOnly=yes -o UserKnownHostsFile=C:/Users/hamro/.ssh/known_hosts `
  -o KexAlgorithms=mlkem768x25519-sha256,sntrup761x25519-sha512,sntrup761x25519-sha512@openssh.com `
  ubuntu@18.192.122.16 'hostname; sudo -n docker ps --format "{{.Names}} {{.Status}}"; free -m'
```

Result: **exit 255, `Permission denied (publickey)`** — the probe reached
public-key authentication and the candidate PEM was rejected for
`ubuntu@18.192.122.16`. No remote command output (hostname / docker ps /
free) was obtained, so server CPU/RAM/container state for this attempt is
**unknown**, not assumed from the prior records.

Per instructions, server work **stopped here**: no second key was sprayed
against the host, host verification was never disabled, KEX was not
weakened, no retry loop was run. Consequently in this run:

- No 12M (or any) dataset was generated on the server; the prior 3.0 GB
  streaming generation (2m28s, per the stall addendum) was on the server
  in that earlier session and is not repeated here.
- No bench override file was created anywhere (none on this workstation,
  none on the server); tracked `compose.yaml` is untouched.
- No container was started, stopped, or recreated; **no Docker volume was
  reset, deleted, or pruned** (nothing was run server-side at all).
- Typesense 12M import, Q1/Q2/Q3 queries, concurrency probe, and
  ClickHouse 12M reference queries were **not attempted**. There are no
  new 12M numbers to report and none are fabricated.
- ClickHouse side is therefore **audit-only** (above).

**Unblock precondition:** the owner must identify/provision the correct
external private key for `ubuntu@18.192.122.16` (the sole `*.pem`
candidate in `~/.ssh` is not authorized for this fresh host) or confirm
the correct key path/host. Re-run the one-probe preflight above; only on
hostname + `docker ps` + `free -m` success proceed with the operator
commands below.

Machine/limits context carried over from prior evidence (not re-measured
here): dedicated Ubuntu server, 2 CPU, 7.6 GiB RAM; tracked compose
platform profile caps Typesense at `mem_limit: 1536m` and ClickHouse at
`2g`, all ports loopback-only. The prior 12M Typesense import stalled
under the 1.5 GiB cap (health lagging, CPU ~0.3%, raft replay after
restart) — that remains the last real 12M observation. Co-location
caveat unchanged: client and servers on the same 2 CPUs depress
concurrency figures, so even a completed 12M run on this box would be a
bounded signal, not production certification.

## Exact operator commands for the retry (server only, when preflight passes)

Run on the dedicated test server. **Never** add `-v`/`--volumes` to any
`compose down`, never `volume rm/prune`, never reset a volume. The bench
override is untracked and server-only; delete it from the server (or just
leave it untracked there) after the run — do not commit it. Client and
server co-location on this 2-CPU box must be stated in any report.

```sh
# 0) Preflight (read-only; adjust only the key path, keep verification ON)
ssh -i <external-owner-only-key> -o BatchMode=yes -o ConnectTimeout=10 \
  -o StrictHostKeyChecking=yes -o IdentitiesOnly=yes \
  -o UserKnownHostsFile=C:/Users/hamro/.ssh/known_hosts \
  -o KexAlgorithms=mlkem768x25519-sha256,sntrup761x25519-sha512,sntrup761x25519-sha512@openssh.com \
  ubuntu@18.192.122.16 'hostname; sudo -n docker ps; free -m'

# 1) On the server: sync/refresh source WITHOUT touching data volumes,
#    then create the untracked bench override (raise Typesense memory only)
cd /home/ubuntu/lochin-testing
cat > compose.bench-override.yaml <<'YAML'
services:
  typesense:
    mem_limit: 6g
YAML
# (6g fits only if other platform services are stopped or the host has
#  headroom; on a 7.6 GiB box prefer stopping redpanda/clickhouse first.)

# 2) Start ONLY the needed platform services (volumes retained), wait healthy
sudo docker compose -p lochin-testing --profile platform \
  -f compose.yaml -f compose.bench-override.yaml up -d --wait typesense
sudo docker compose -p lochin-testing --profile platform \
  -f compose.yaml -f compose.bench-override.yaml ps

# 3) Generate the 12M dataset server-side (streaming; temp file, deleted later)
python3 ops/benchdata/generate.py --count 12000000 --seed 20261211 \
  --output /tmp/bench-items-12m.ndjson

# 4) Import + sequential queries + bounded 20-worker Q2 probe (~25 min import box)
#    Overall wall-clock bound via timeout(1); import socket timeout matches it.
timeout -k 10s 1500s python3 ops/bench_typesense.py \
  --file /tmp/bench-items-12m.ndjson \
  --expected-documents 12000000 \
  --reps 200 --workers 20 --per-worker 50 \
  --timeout 120 --import-timeout 1500 --retries 2 \
  --json /tmp/bench-typesense-12m.json

# 5) ClickHouse 12M reference (only if still healthy; docker-exec caveat applies)
sudo docker compose -p lochin-testing --profile platform \
  -f compose.yaml -f compose.bench-override.yaml up -d --wait clickhouse
BENCH_TIMEOUT_S=300 BENCH_IMPORT_TIMEOUT_S=1800 BENCH_QUERY_RETRIES=1 \
  bash ops/bench_clickhouse.sh /tmp/bench-items-12m.ndjson lochin-testing 50 12000000

# 6) Cleanup: delete the server-side temp dataset; stop bench containers
#    WITHOUT -v so typesense-data/clickhouse-data volumes stay intact.
rm -f /tmp/bench-items-12m.ndjson
sudo docker compose -p lochin-testing --profile platform \
  -f compose.yaml -f compose.bench-override.yaml down
sudo docker compose -p lochin-testing --profile platform ps   # confirm down; volumes retained
```

If the import stalls again at the timebox: do not extend silently —
capture `sudo docker … ps`, Typesense `/health`, and a short log tail
(aggregates only, no secrets), stop the bench container with plain
`compose down` (no `-v`), and record a second honest stall. Restoring
health must not involve deleting the `typesense-data` volume.

## Remaining gaps for full §9.10 certification

Nothing below is claimed by this blocked run; each item needs the stated
hardware/preconditions plus the fixed harnesses above:

1. **Precondition — working SSH access** to `18.192.122.16` with the
   correct external key (this run's blocker). Until then there is no
   server-side 12M evidence at all.
2. **12M Typesense completion on sized hardware.** The 7.6 GiB / 2-CPU box
   with a 1.5 GiB tracked cap already stalled once; even with an untracked
   6g override it is co-tenanted. Certification needs a host where the
   Typesense cgroup has ≥6 GiB without co-tenant pressure (or shard/
   scale-out), separated load generator, and the import in §above
   finishing with `documents_match_expected=true`, followed by
   Q1 browse, Q1 floors (`group_by`), Q2 cross-attribute top-50, Q3 owner
   at nearest-rank percentiles.
3. **Load levels 500 / 2,000 / 5,000 rps** at the plan §9.10 mix
   (60/20/10/10) with NFR-01 at 2× target. The current harnesses offer
   only sequential reps plus a 20-worker probe — a real load tool
   (k6/vegeta per plan) on a separate host is still required; loopback-only
   ports mean the load generator must be on-host or reached via an SSH
   tunnel, and that topology must be recorded.
4. **50M synthetic dataset.** `ops/benchdata/generate.py` hard-caps at
   12,000,000 (`--count` outside 1,000..12,000,000 exits 2); the generator
   must be extended (and its memory profile re-verified) before any 50M
   attempt.
5. **Mutation throughput** (plan §9.10: sustained ≥5,000 mutations/s with
   query p99 degradation ≤20%). Neither external harness has a mutation
   workload today; this is entirely unmeasured for Typesense/ClickHouse.
6. **ClickHouse 12M/50M reference run** with the fixed script, ideally
   also quantifying the per-query `docker exec` overhead separately
   (direct client vs exec) so reference timings can be corrected rather
   than merely caveated. ClickHouse stays off the interactive path (§9.6).
7. **Q4 true slug-prefix for Typesense** requires the dedicated prefix
   field/structure decision (§9.6 trie or precomputed prefixes); until
   then Q4 cross-engine comparisons remain semantics-mismatched by
   design and must be reported as two different queries.
8. **Facet-floor cost at production cardinality** (per-collection models
   ~7,940 in reality vs 20 shared in the synthetic vocab) and
   precomputed-floor fallback measurement — bounded-signal caveats from
   the 1M run carry forward unchanged.

ADR 0030's gate call (Typesense stopgap only; Hot Index required) stands
regardless of this blocked completion attempt.

---

## Correction / second attempt — 2026-12-11 (correct key found; attempt aborted for concurrent-bench contention)

The blocked-attempt history above is preserved unchanged. This section
appends the retry mandated after a parallel agent identified (by local
filename metadata only) the correct key and used it successfully.

### Harness tweak before the retry (local, light only)

`ops/bench_typesense.py` gained a backward-compatible `--collection`
option (default from `TYPESENSE_COLLECTION` env, else `bench_items`) and
records `collection` in the JSON report, so a retry can use a fresh
collection name instead of any partial state a prior stalled import left
in the `typesense-data` volume. Verified locally: `py_compile` pass,
`--help` shows the flag, `tests/contract/test_benchdata.py` still passes.
No heavy local run; no local dataset generation.

### Probe with the correct key — PASSES

- Existence only: `%USERPROFILE%\Downloads\lochin-test.pem` exists
  (`Test-Path`); contents never read/printed/copied.
- Exactly one bounded probe: Git OpenSSH, `-i` that key,
  `BatchMode=yes`, `ConnectTimeout=10`, `StrictHostKeyChecking=yes`,
  hybrid KEX per `ops/server-testing.md`, remote read-only commands
  `hostname; free -m; sudo -n docker ps; sudo -n docker stats --no-stream`.
  Result: **exit 0**. Host `ip-172-26-2-78`; RAM 7,816 MB total,
  **6,508 MB available** (used 1,307 MB, buff/cache 5,271 MB, no swap);
  disk `/` 154G with 138G available. So the SSH blocker from attempt 1
  is resolved and headline available RAM meets the ≥5 GiB precondition.

### Resource state at probe — concurrent 12M bench already running

`docker ps`/`stats` showed, besides the healthy `lochin-testing` stack
(postgres, redis, clickhouse, gateway, redpanda all up/healthy;
`lochin-testing-typesense-1` up at its tracked 1.5 GiB limit, ~30 MiB
used, `/health` answering instantly on loopback 8108):

- **`ts-bench-12m`** — a separate Typesense 30.1 container (loopback
  18108→8108, **5 GiB mem limit**, created minutes before this probe,
  evidently a parallel agent's 12M bench), already at NET I/O
  2.81 GB in / 455 MB–6.79 GB block I/O.

Bounded read-only monitoring followed (no key guessing; same correct
key; health `curl -m 5` + `docker stats --no-stream` only):

| Server time (UTC) | ts-bench-12m uptime | CPU | MEM | NET I/O | BLOCK I/O | /health (18108) |
|---|---:|---:|---:|---|---:|---|
| ~19:02 | 6 min | 0.24%→100.71% | 128 MiB / 5 GiB | 2.81 GB / 480 kB | 455 MB / 6.79 GB | empty reply |
| 19:06:30 | 7 min | 100.41% | 126.8 MiB | 2.81 GB / 480 kB | 455 MB / 6.79 GB | timeout (curl 28) |
| 19:10:42 | 12 min | 97.66% | 126.9 MiB | 2.81 GB / 484 kB | 455 MB / 6.79 GB | timeout (curl 28) |
| 19:15:00 | 16 min | 100.71% | 126.9 MiB | 2.81 GB / 489 kB | 455 MB / 6.79 GB | timeout (curl 28) |

Available RAM stayed ~6.47–6.51 GiB throughout and all neighbours stayed
healthy. But the pattern is unambiguous: **one full core saturated,
network/block counters byte-identical for 10+ minutes, flat memory,
health unresponsive while the lochin Typesense on 8108 answers
instantly** — the parallel import is stalled/spinning (same failure
family as the original 12M stall, here CPU-saturated instead of idle),
with its 5 GiB cgroup cap still claimed against a 7.8 GiB host.

### Decision (documented abort of *my* attempt)

My 12M attempt was **aborted before starting** — no dataset generated,
nothing synced, no override created, no container started/stopped by me.
Rationale: headline available RAM (6.5 GiB ≥ 5 GiB) is misleading while a
concurrent 12M Typesense bench holds a 5 GiB cap and a saturated core on
this 2-CPU host. Launching server-side generation + a second import
(planned 6g cgroup) would (a) run two 12M imports concurrently,
invalidating both and blowing the ~25 min timebox, and (b) risk memory
pressure/OOM against postgres/gateway neighbours as either instance
grew toward its cap (5G + 6g > 7.8 GiB host). Per the amended
instruction (never OOM neighbours; if tight, stop and record), effective
headroom was unsafe. The parallel `ts-bench-12m` container is **not
mine and was not touched** — its owner must abort/clean it; my
monitoring above is independent evidence its import had stalled by
16 minutes uptime.

Consequently, again: **no new Typesense import, query, concurrency, or
ClickHouse numbers exist from this follow-up.** ClickHouse remains
audit-only (fixed script; docker-exec caveat retained). When the host
is actually free, the retry sequence is exactly the operator commands in
the section above, amended with `--collection bench_items_retry2` (new
name; never wipe `typesense-data`) and `--workers 20 --per-worker 20`
for the bounded probe.

### Cleanup / volume-safety confirmation (this attempt)

- Server-side: **nothing created** by this session (no temp dataset, no
  synced scripts, no `compose.bench-override.yaml`); nothing deleted on
  the server by me; no container started/stopped/recreated by me.
- Neighbouring `lochin-testing` services remained up/healthy at every
  poll (postgres/gateway/redis/clickhouse healthy, redpanda up).
- **No Docker volume was reset, deleted, or pruned at any point**
  (attempt 1: nothing ran server-side; attempt 2: read-only SSH only).
- Locally: only `py_compile`, `--help`, and the light benchdata contract
  test were run; `__pycache__` removed afterwards. No local dataset.

### Updated remaining §9.10 gaps

Items 2–8 above stand, with these updates:

- **Gap 1 (SSH access) is closed** — `Downloads\lochin-test.pem` is the
  correct key for `ubuntu@18.192.122.16` (proven by the passing probe);
  the earlier `~/.ssh/*.pem` candidate was simply a different key.
- **Gap 2 gains a scheduling precondition:** runs must be serialised —
  at retry time a parallel 12M bench (`ts-bench-12m`, 5 GiB cap) was
  occupying the host with a stalled import (frozen I/O counters,
  health timeouts at 7/12/16 min uptime). A certifying run needs an
  idle, sized host (≥6 GiB Typesense cgroup without co-tenant pressure,
  separated load generator), the fixed streaming harness, a fresh
  collection name, and `documents_match_expected=true` at 12M — still
  not achieved by any external-contender run to date.
- Gaps 3–8 unchanged: 500/2,000/5,000 rps certification needs a real
  load tool on a separate host; 50M needs the generator cap raised;
  mutation throughput (≥5,000/s, p99 degradation ≤20%) has no external
  harness at all yet; ClickHouse 12M/50M reference still pending a free,
  healthy server window; Q4 true-prefix needs the §9.6 prefix structure;
  production-cardinality facet floors remain unmeasured.

ADR 0030 stands as before.
