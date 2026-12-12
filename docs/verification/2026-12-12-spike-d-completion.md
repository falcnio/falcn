# Spike D completion (Lane 4/5) — race fix verified, 12M Typesense certification blocked on sized hardware — 2026-12-12

Scope: finishing Phase 0 Spike D (filter engine, plan §5.5/§9.6/§9.10/§20.2)
within one lane's ownership: `libs/filterbench/*.go`, `ops/bench_typesense.py`
(unchanged — see §4), `ops/bench_clickhouse.sh` (audit only, no
change needed), and this one new evidence doc. Shared docs
(phase-0-spikes/assessment/progress/legal-checklist/ADR 0030) were **not**
edited. Nothing is committed.

Headline, honestly bounded:

- The filterbench reader-mutation race is **fixed and regression-tested**
  (§2–§3). The bitmap prototype is still a labeled, unwired benchmark
  prototype, not a production Hot Index (AGENTS.md gate preserved).
- The property/brute-force suite passes on this host (§3).
- Typesense 12M certification was **not** run and is **not** claimed: no
  Docker, no Typesense binary/container, and no sized host is available
  here (§4). The streaming harness was instead verified at 100k against a
  local HTTP stub (harness evidence only, §4.2), and §5 is a ready-to-run
  certification runbook for sized hardware.
- ADR 0030 stands unchanged: Typesense is a stopgap only, the Hot Index is
  required at scale. The 50M prototype facet p99 of **254.3 ms exceeds the
  NFR-01 p99 budget of 150 ms** and is stated, not hidden (§6).

Host for everything measured in this doc (2026-12-12, workstation
`HAMROQULOV`): Windows, Go 1.26.12 windows/amd64, Python 3.12.10, 12 logical
processors, 16,943,874,048 bytes RAM (~15.8 GiB), C: 0.79 GB free / D: 191.25 GB
free. WSL2 Ubuntu is present but capped at 7.6 GiB RAM with neither `docker`
nor `typesense-server` installed (§4.1). Bench numbers from earlier sessions
(2-CPU test server, 7.6 GiB) are cited as prior evidence, never re-measured
or re-labelled here.

## 1. What the race was

`TopByPrice`/`Floors` lazily rebuilt the price order on the read path
(`ensurePriceOrder` → `RebuildPriceOrder`) whenever a mutation batch had set
`priceDirty`. That rebuild ran **unsynchronized** and **in place**
(`e.priceOrder = e.priceOrder[:0]`, append, sort, write `priceDirty`), so
concurrent first readers after any lazy mutation (`ApplyMutations(...,
false)`, `UpdatePrice`, `SetListed`) raced each other on the dirty flag,
the slice header, and the reused backing array. The pre-existing
`TestConcurrentReaders` never caught it because it only read a clean
(not dirty) engine. The bitmap accessors compounded it: they returned
engine-owned slices/bitsets directly, so any caller mutation poisoned
shared state and raced other readers.

## 2. Fix (minimal, semantics preserved)

All in `libs/filterbench/filterbench.go`; the prototype disclaimer and the
"mutations are single-writer, never concurrent with reads" contract are kept
verbatim in spirit (price/listed columns are still written by mutations, so
concurrent mutation+read remains unsupported — what is now safe is
concurrent *reads*, including the first reads after a dirty batch, and
concurrent rebuilds against stable columns):

- `Engine` gains `priceMu sync.RWMutex` guarding exactly `priceOrder` and
  `priceDirty`. Mutation entry points mark dirty through `markPriceDirty()`
  (brief write lock).
- `ensurePriceOrder()` now **returns a snapshot slice**: read-lock fast
  path when clean; otherwise double-checked write lock so exactly one of
  any number of concurrent first readers rebuilds and the rest share the
  published result. `TopByPrice`/`Floors` walk the returned snapshot.
- Rebuilds (`rebuildPriceOrderLocked`) allocate a **fresh backing array**
  (`make([]uint32, 0, e.listed.Count())`) and publish it under the write lock;
  they never rewrite a previously published array via `[:0]` reuse, so a
  snapshot already handed to a reader stays valid while later rebuilds run.
- Lazy semantics are preserved deliberately: `ApplyMutations(muts, false)`
  still only marks dirty and `RebuildPriceOrder()` is still separately
  callable/timed by `services/filter-bench/cmd/bitmap-bench` (outside this
  lane's ownership) — an eager-rebuild fix would have silently folded the
  rebuild into the harness's "apply" timing and double-counted. The cost
  model in the package docs now says the lazy rebuild is synchronized.
- Accessors return **copies**: `CollectionBitmap`, `ModelBitmap`,
  `PatternBitmap`, `BackdropBitmap`, `MarketBitmap`, `ListedBitmap` via a
  new `cloneBitset` helper; `OwnerPosting` via `slices.Clone`. Nil (missing
  key) still returns nil. Known cost, accepted for a prototype: each
  accessor call now copies the bitset (the bench harness pre-fetches facet
  bitmaps once outside its rep loops, but its per-rep Q2 accessor calls now
  include a clone — future server numbers must not be compared bit-for-bit
  against pre-fix prototype timings without noting this). The one
  documented exception kept for API compatibility is the exported
  retain-mode `Items` field itself (the retained benchmark slice);
  `bitmap-bench`'s `engine.Items != nil` check depends on it.

## 3. Test evidence (this host, exact outputs)

New file `libs/filterbench/filterbench_concurrency_test.go`:

- `TestConcurrentPriceWalksAfterDirtyMutation`: builds a 600-item engine,
  applies a lazy mutation batch + `UpdatePrice` + `SetListed`, **asserts
  the engine is dirty** and that expected results come from a naive scan
  over mutated `Items` (no engine price walk, so the engine stays dirty),
  then releases 16 reader goroutines × 100 iterations of
  `TopByPrice`+`Floors` from a barrier (plus 2 goroutines × 20 explicit
  `RebuildPriceOrder()` calls against the now-stable columns), checking
  every result against brute force.
- `TestBitmapAccessorsReturnCopies`: corrupts every accessor's returned
  bitset/posting and verifies engine storage is unchanged on re-read.

Commands and results:

```
$ gofmt -l libs/filterbench/            # (clean after gofmt -w of the two owned files)
$ go vet ./libs/filterbench/... ./services/filter-bench/...   # clean
$ go vet ./...                          # exit 0 (whole dirty tree, this run)
$ go test ./libs/filterbench/ -v -count=1
=== RUN   TestConcurrentPriceWalksAfterDirtyMutation   --- PASS (0.00s)
=== RUN   TestBitmapAccessorsReturnCopies              --- PASS (0.00s)
=== RUN   TestPropertyQueriesVsBruteForce              --- PASS (0.01s)
=== RUN   TestMutationMatchesBruteForceAfterRebuild    --- PASS (0.00s)
=== RUN   TestSyntheticGeneratorMatchesDistributions   --- PASS (0.09s)
=== RUN   TestLoadInternsAndRetains                    --- PASS (0.00s)
=== RUN   TestConcurrentReaders                        --- PASS (0.00s)
=== RUN   TestCandidatesFacetsFloorsAndPrefix          --- PASS (0.00s)
=== RUN   TestLoadRejectsMalformed                     --- PASS (0.00s)
PASS  ok github.com/lochin-app/lochin/libs/filterbench 0.943s
```

- Property suite content (unchanged): seeded 400-item engine, 300 trials of
  facet counts / floors / top-by-price / slug-prefix id sets / owner
  postings vs naive scans over `Items`, plus mutation-vs-brute-force
  (including the lazy-rebuild path) — all pass, as listed above.
- Repeats: `go test -run 'TestConcurrentPriceWalksAfterDirtyMutation|TestBitmapAccessorsReturnCopies|TestPropertyQueriesVsBruteForce' -count=5`
  — 15/15 PASS, no flakes on this host.
- **Race detector unavailable here** (as expected on Windows):
  `go test -race ./libs/filterbench/` → exit 2,
  `go: -race requires cgo; enable cgo by setting CGO_ENABLED=1` (CGO_ENABLED=0,
  no gcc). The new test is written for `-race`; the race run itself is
  **Linux-CI work and has not been executed in this lane** — do not record
  it as race-clean until CI/server evidence exists.
- Smoke that existing callers still work with copying accessors:
  `go build -o %TEMP%\opencode\bitmap-bench.exe ./services/filter-bench/cmd/bitmap-bench`
  then `-synthetic-count 200000 -seed 20261211 -reps 20 -workers 4 -mutate 1000`
  completed the full Q1–Q4 + mutation + concurrent suite (200k docs, build
  152 ms). Windows timer quantization makes sub-ms percentiles read 0/1.0 ms;
  that run is a functional smoke only, **not** a performance measurement.
  The binary and its report were deleted from temp afterwards.

## 4. Typesense 12M: not attempted — availability checked, harness verified at 100k (stub)

### 4.1 Why no real Typesense run was possible here

Checked on this host (2026-12-12), all negative:

- Windows: `docker --version` → command not found; `where.exe docker` → not
  found; `Test-Path "C:\Program Files\Docker\Docker\resources\bin\docker.exe"`
  → False (Docker Desktop leftovers exist under `%LOCALAPPDATA%\Docker` but
  no usable CLI/engine). `where.exe typesense-server` → not found.
- WSL2 Ubuntu (the only Linux here): `which docker typesense-server` → (none);
  `docker: command not found`; `free -h` → 7.6 GiB total, `nproc` → 12.

Downloading a Linux Typesense binary into WSL was considered and rejected as
a certification vehicle: the WSL RAM cap (7.6 GiB) is the same undersized
class as the test server that stalled (§4.3), and C: has 0.79 GB free for a
3.0 GB dataset plus index growth in the WSL virtual disk. A 100k/1M local
run that way would have produced co-located, undersized numbers with a
disk-full risk to the workstation — exactly the bounded-signal trap the
earlier docs warn about. It is recorded here as *considered and declined*,
not silently omitted.

Therefore: **no 12M Typesense import, query, or load number exists from this
lane, and none is claimed.** `ops/bench_typesense.py` needed no change in
this lane (the streaming import, nearest-rank percentiles, dual Q4
semantics, `--collection`/`--expected-documents` handling from the prior
completion are intact — verified below). `ops/bench_clickhouse.sh` was
audit-checked only (`bash -n` pass); it was not executed against a real
ClickHouse (none available here either).

### 4.2 Reduced-scale harness verification actually run (stub, 100k)

To verify the streaming harness end-to-end at reduced scale without faking
an engine measurement, `bench_typesense.py` was run against a minimal
in-process HTTP **stub** (ThreadingHTTPServer in a scratch runner under the
approved temp dir, deleted afterwards; the stub is not Typesense and its
latencies are meaningless — they are deliberately not reported as results):

- Dataset: `python ops/benchdata/generate.py --count 100000 --seed 20261211`
  → 25,662,617-byte NDJSON in temp (deleted after the run).
- Command: `bench_typesense.py --file <100k.ndjson> --collection bench_items_stub
  --expected-documents 100000 --reps 20 --workers 4 --per-worker 10
  --timeout 30 --import-timeout 120 --retries 1` → **exit 0**.
- Stub-observed harness evidence: import body arrived as raw
  `text/plain; charset=utf-8` (not multipart), 100,000 lines / 25,662,617
  bytes; report `failures: 0`, `documents: 100000`,
  `documents_match_expected: true`; 145 searches total (= 5 queries ×
  (1 warm-up + 20 reps) + 40 concurrency-probe tasks, matching the harness
  arithmetic); every query group `errors: 0`, concurrency probe
  `attempted: 40, errors: 0`; Q4 dual reporting intact (dataset true
  slug-prefix count for `Bench000-1` at 100k = 2,600, beside the stub's
  fake `found`).
- Also run: `python -m py_compile ops/bench_typesense.py ops/benchdata/generate.py`
  (pass), `bash -n ops/bench_clickhouse.sh` via WSL bash (exit 0),
  `python tests/contract/test_benchdata.py -v` (2 tests OK), and direct
  percentile unit checks on the imported module (n=3 p50 → 2nd sample;
  n=200 p99 → 198th; empty → 0.0). `__pycache__` artifacts from these checks
  were removed.

### 4.3 Root cause: the 1.5 GiB-cap 12M stall (from existing evidence)

Two failed 12M attempts are on record; they have *different* signatures, so
"the 1.5 GiB cap" is necessary context but not a proven sole cause:

1. **Tracked-cap attempt** (benchmark addendum, 2026-12-11): Typesense 30.1
   under the tracked compose cap `mem_limit: 1536m` (`compose.yaml:78`),
   co-located on the 2-CPU/7.6 GiB server. The 1M import had completed in
   127 s under the same cap/box, but the 12M import (3.0 GB NDJSON, 12× the
   documents, 11 fields with facet/sort indexes incl. a 200k-value owner
   facet) never completed: after ~20 min the client was still blocked on
   the import response, `/health` reported not-ready/lagging, CPU ~0.3%
   (idle, not working), and after abort the container restarted replaying
   lagging raft entries. CPU-idle + lagging health at 12× the dataset that
   fit the cap is consistent with a memory-cap stall (index working set for
   12M docs far exceeds 1.5 GiB; no swap on that host), i.e. a
   sizing failure of *this test box/compose limits*, not a production
   Typesense measurement.
2. **5 GiB-cap `ts-bench-12m` attempt** (external-completion doc): a
   parallel session's container with a 5 GiB cap instead went
   CPU-saturated (~100% of one core) with memory flat at ~127 MiB, network/
   block I/O counters byte-identical for 10+ minutes, and `/health`
   timing out while the neighbouring 1.5 GiB-capped Typesense answered
   instantly — a spinning/stall pathology, not simple OOM. That attempt
   blocks any claim that "5 GiB would have worked".

Required host for a certifying retry (§5): a dedicated, idle host where the
Typesense cgroup cap is **8 GiB** (the next step above both failed caps,
with OS/page-cache headroom in a ≥16 GiB host), monitored with abort
criteria so a repeat stall is detected in minutes (§5, step 4) instead of
20. This sizing is extrapolated, **not** measured sufficient — the runbook
is what turns it into evidence either way.

## 5. Ready-to-run 12M + load certification runbook (sized hardware)

Preconditions that gate everything below: an **idle** host (no parallel
bench/container holding RAM or a core — the external-completion abort was
caused by exactly that), correct external SSH key per `ops/server-testing.md`
with known-host verification on, loopback-only service ports retained, and
**never** `compose down -v` / volume removal/pruning (volumes are retained;
a fresh collection name avoids any partial state from stalled attempts).

Sizing: Typesense host ≥8 vCPU, ≥16 GiB RAM (8 GiB cgroup cap below),
≥100 GB free NVMe; separate load-generator host ≥4 vCPU on the same private
network (record the ping RTT; server-side percentiles are the criteria, so
record topology in the report). The load generator reaches Typesense only
via an SSH tunnel from the test host (`ssh -L 8108:127.0.0.1:8108`), keeping
ports loopback-bound on the server, per `AGENTS.md`.

Pass criteria (§9.10 + NFR-01, recorded per level, not averaged away):
query mix 60% single-collection facet browse / 20% cross-collection
attribute search / 10% owner / 10% text; levels **500, 2,000 and 5,000 rps**
(the §5.5 gate point is p99 ≤ 150 ms at 2,000 rps on 12M); at each level
**p50 ≤ 15 ms, p95 ≤ 60 ms, p99 ≤ 150 ms server-side** (NFR-01) with
error rate < 1%; sequential harness must show `documents_match_expected=true`,
`import.failures=0`, `query_error_groups=0` before any load numbers count;
sustained **≥5,000 mutations/s with query p99 degradation ≤ 20%** — note the
open precondition in step 6: no external mutation harness exists yet, so
that criterion cannot be certified until one is authored. Q4 remains two
different queries across engines (Typesense token search ≠ slug-prefix);
report both counts, never as one number.

```sh
# 0) Preflight (read-only; verification stays ON)
ssh -i <external-owner-only-key> -o BatchMode=yes -o ConnectTimeout=10 \
  -o StrictHostKeyChecking=yes -o IdentitiesOnly=yes \
  ubuntu@<test-host> 'hostname; sudo -n docker ps; free -m; df -h /'
#    Require: idle host (no ts-bench-*/parallel bench), >=13 GiB available,
#    >=100 GB free disk. If a parallel bench holds the host: STOP, record, reschedule.

# 1) On the server: untracked bench override raising ONLY the Typesense cap
cd /home/ubuntu/lochin-testing        # per ops/server-testing.md
cat > compose.bench-override.yaml <<'YAML'
services:
  typesense:
    mem_limit: 8g
YAML

# 2) Start ONLY Typesense (volumes retained), wait healthy, record the cap
sudo docker compose -p lochin-testing --profile platform \
  -f compose.yaml -f compose.bench-override.yaml up -d --wait typesense
sudo docker compose -p lochin-testing --profile platform \
  -f compose.yaml -f compose.bench-override.yaml ps

# 3) Generate the 12M dataset server-side (streaming; ~2.5 min observed previously)
python3 ops/benchdata/generate.py --count 12000000 --seed 20261211 \
  --output /tmp/bench-items-12m.ndjson
#    Derive the load-gen owner example from the dataset's first line:
python3 -c "import json;print(json.loads(open('/tmp/bench-items-12m.ndjson').readline())['owner'])"

# 4) Import + sequential queries, monitored: snapshot health/stats every 60 s
#    in a second shell; ABORT (plain compose down, no -v) and record a stall if
#    /health times out 3x consecutively or NET/BLOCK I/O + health are frozen
#    for 5 min with the import incomplete. Never extend the timebox silently.
timeout -k 10s 3600s python3 ops/bench_typesense.py \
  --file /tmp/bench-items-12m.ndjson \
  --collection bench_items_cert12m \
  --expected-documents 12000000 \
  --reps 200 --workers 20 --per-worker 20 \
  --timeout 120 --import-timeout 3600 --retries 2 \
  --json /tmp/bench-typesense-12m.json
#    Require in the JSON: documents_match_expected=true, failures=0,
#    query_error_groups=0. Q1 browse / Q1 floors (group_by) / Q2 top-50 /
#    Q3 owner nearest-rank percentiles are the sequential signal.

# 5) Load certification on the SEPARATE load-gen host (k6; tunnel first).
#    Save as load.js on the load-gen host (query shapes mirror bench_typesense.py):
#      import http from 'k6/http'; import { check } from 'k6';
#      const BASE=__ENV.BASE||'http://127.0.0.1:8108', KEY=__ENV.KEY||'lochin-local-only';
#      const H={'X-TYPESENSE-API-KEY':KEY};
#      const Q1=`q=*&query_by=slug&filter_by=collection:=${__ENV.TOP_COLLECTION||0}&facet_by=model,pattern,backdrop&per_page=0&max_facet_values=24`;
#      const Q2='q=*&query_by=slug&filter_by=listed:=true && model:[Model01,Model02] && backdrop:=Backdrop05 && price_usd_micro:>=10000000 && price_usd_micro:<=500000000&sort_by=price_usd_micro:asc&per_page=50';
#      const Q3=`q=*&query_by=slug&filter_by=owner:=${__ENV.OWNER_EXAMPLE}&per_page=50`;
#      const Q4='q=Bench000-1&query_by=slug&per_page=50&prefix=true'; // token semantics, see facets note
#      export const options={scenarios:{load:{executor:'constant-arrival-rate',
#        rate:__ENV.RATE?parseInt(__ENV.RATE):500,timeUnit:'1s',duration:__ENV.DURATION||'10m',
#        preAllocatedVUs:2000,maxVUs:20000}},
#        thresholds:{http_req_failed:['rate<0.01'],
#          http_req_duration:['p(50)<15','p(95)<60','p(99)<150'],
#          'http_req_duration{name:q1}':['p(99)<150'],'http_req_duration{name:q2}':['p(99)<150'],
#          'http_req_duration{name:q3}':['p(99)<150'],'http_req_duration{name:q4}':['p(99)<150']}};
#      export default function(){const r=Math.random(); const [n,q]=r<0.6?['q1',Q1]:r<0.8?['q2',Q2]:r<0.9?['q3',Q3]:['q4',Q4];
#        const res=http.get(`${BASE}/collections/bench_items_cert12m/documents/search?${q}`,{headers:H,tags:{name:n}});
#        check(res,{'status is 200':(x)=>x.status===200});}
ssh -i <external-owner-only-key> -o StrictHostKeyChecking=yes -L 8108:127.0.0.1:8108 \
  -N ubuntu@<test-host> &   # on the load-gen host; BASE=http://127.0.0.1:8108 via tunnel
for RATE in 500 2000 5000; do   # 2 min ramp is inside k6 arrival-rate start; 10 min steady each
  RATE=$RATE DURATION=10m OWNER_EXAMPLE=<from step 3> k6 run load.js
done
#    Record per level: achieved rps, per-query-type p50/p95/p99 vs NFR-01,
#    error rate, host spec + git rev + tunnel topology. Any level missing
#    NFR-01 fails that level; the §5.5 gate reads the 2,000-rps/12M point.

# 6) Mutation criterion — PRECONDITION GAP: author the driver first.
#    No Typesense mutation workload exists in ops/ today. Required before
#    certifying: a sustained upsert stream (>=5,000/s) concurrent with the
#    step-5 query load, reporting query p99 before vs during (pass: <=20%
#    degradation). Until that driver exists and is run, mark this criterion
#    NOT MEASURED — do not infer it from import throughput.

# 7) Optional ClickHouse 12M reference (off the interactive path, §9.6):
sudo docker compose -p lochin-testing --profile platform \
  -f compose.yaml -f compose.bench-override.yaml up -d --wait clickhouse
BENCH_TIMEOUT_S=300 BENCH_IMPORT_TIMEOUT_S=1800 BENCH_QUERY_RETRIES=1 \
  bash ops/bench_clickhouse.sh /tmp/bench-items-12m.ndjson lochin-testing 50 12000000
#    (per-rep docker-exec overhead is included in those timings; see script header.)

# 8) Cleanup WITHOUT -v (volumes retained); delete temp dataset + override note
rm -f /tmp/bench-items-12m.ndjson
sudo docker compose -p lochin-testing --profile platform \
  -f compose.yaml -f compose.bench-override.yaml down
```

## 6. ADR 0030 intact — including the 50M miss

No edit to `docs/decisions/0030-filter-engine-gate.md`. Its decision stands:
Typesense acceptable **only** as the MVP stopgap behind the Index Service
interface (narrow single-collection browse, precomputed-floor fallback);
the Hot Index build is required work. For the record, stated plainly:

- 1M sequential (prior bounded run): Typesense Q2 top-50 p99 276 ms and
  20-worker collapse to ~2.6 rps already pointed at the gate; scaling to
  12M cannot improve those numbers — but 12M/2,000 rps certification itself
  remains **open** (§5), not failed-and-closed by this lane.
- Bitmap **prototype** (plain bitsets, shared vocabulary, 2-CPU test
  server, prior local-completion evidence — not re-run here): 12M facet
  p50 27.5 ms / p99 86.4 ms sequential; **50M facet p50 112.7 ms / p99
  254.3 ms sequential, which exceeds the NFR-01 p99 ≤ 150 ms budget**.
  That is a prototype-on-an-undersized-box measurement (plain `[]uint64`
  bitsets stream ~369 MB per Q1 at 50M), not a production Hot Index
  measurement — and it is also not a pass. The §9.6 production mechanisms
  (Roaring compression, delta layer/epochs, persistence, replication) and
  §9.10 load certification remain open, unchanged by the race fix.

## 7. Spike D table (this lane)

| Item | Status | Evidence |
|---|---|---|
| filterbench reader-mutation race (lazy rebuild) | **Done (bounded)** | §2 fix + §3 tests; `-race` run pending Linux CI |
| Accessors returning internal slices | **Done (bounded)** | copies in §2; `TestBitmapAccessorsReturnCopies`; exported `Items` exception documented |
| Property test 400 items / mutations vs brute force | **Done** | `TestPropertyQueriesVsBruteForce` + `TestMutationMatchesBruteForceAfterRebuild` PASS (§3) |
| Streaming Typesense harness (import/queries/Q4 duality) | **Done (bounded)** | 100k stub smoke §4.2 — harness only, no engine numbers |
| Typesense 12M import + sequential queries | **Blocked on sized hardware** | §4.1/§4.3; runbook §5 steps 0–4 |
| 500/2,000/5,000 rps load certification (separate generator) | **Blocked on sized hardware** (+ k6 scenario to land with the run) | runbook §5 step 5 |
| Mutation throughput ≥5,000/s, p99 degradation ≤20% (external engines) | **Blocked** — no harness exists | runbook §5 step 6 precondition |
| ClickHouse 12M reference | **Blocked** (audit-only here; script `bash -n` clean) | runbook §5 step 7 |
| ADR 0030 gate decision | **Intact** | §6; 50M p99 254.3 ms > 150 ms stated |

Files changed by this lane (uncommitted): `libs/filterbench/filterbench.go`
(race fix + copying accessors), `libs/filterbench/filterbench_concurrency_test.go`
(new), and this doc. `ops/bench_typesense.py` and `ops/bench_clickhouse.sh`
are unchanged by this lane (their dirty-tree state is prior lanes' work,
verified working in §4.2). No production index was built or wired; the
filterbench package remains a labelled benchmark prototype.
