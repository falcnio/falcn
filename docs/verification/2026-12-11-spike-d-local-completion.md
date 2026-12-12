# Spike D Hot Index prototype completion — code locally, 12M/50M runs on the dedicated test server — 2026-12-11

Scope: completion of the benchmark-prototype side of Spike D only
(`libs/filterbench`, `services/filter-bench/cmd/bitmap-bench`, plus this
doc). This is **not** a production Hot Index and does not change the
gateway, production search path, migrations, plan, or compose. Per
[ADR 0030](../decisions/0030-filter-engine-gate.md), Typesense is the MVP
stopgap and the Hot Index is required target work; nothing here claims
12M/50M acceptance, 500/2,000/5,000 rps certification, or production
latency (plan §9.10). Percentiles are nearest-rank, as in the existing
bench harness.

Machines (honest labels):

- **Bench numbers below are from the dedicated test server**
  (`ubuntu@18.192.122.16`, the current host in `ops/server-testing.md`):
  hostname `ip-172-26-2-78`, Linux 7.0.0-1014-aws x86_64, Intel Xeon
  Platinum 8259CL @ 2.50 GHz, **2 CPUs, 7.6 GiB RAM** (6.5 GiB available at
  preflight), 154 GB root disk (144 GB free), Go 1.26.11, gcc 13.3.
  Client and generation are co-located on this 2-CPU box, which depresses
  concurrency figures — a bounded signal, not certification.
- The workstation (Windows, 15.8 GB RAM, 12 logical CPUs, Go 1.26.12) was
  used for code, unit/property tests, and ≤1M sanity runs only. Its C:
  drive had 1.9 GB free at preflight, so **no multi-GB NDJSON was written
  locally**; generation is in-process. Per owner correction, no 12M/50M or
  load-probe runs were executed on the workstation.

## Code changes

`libs/filterbench/filterbench.go` (rewritten storage internals; exported
API preserved: `Load`, `Item`, `Bitset`, `IntersectAND`, `UnionOR`,
`FacetCounts`, `TopByPrice`, `Floors`, `SlugPrefixBitmap`, bitmap
accessors — all existing callers verified by grep, only
`services/filter-bench/cmd/bitmap-bench` uses the package):

- **Interning + compact columns.** `Load` now interns
  Model/Pattern/Backdrop/Market/Owner strings (repeated values share one
  backing string). New additive API: `LoadWithOptions`
  (`RetainItems`, `SkipSlugIndex`), `Builder`/`NewBuilder`/
  `NewBuilderWithOptions`/`Builder.Add`/`Builder.Build`, `ItemAt`,
  `PriceOf`, `IsListed`, `HasSlugIndex`, `CollectionCounts`,
  `DistinctCollections`, `ExampleOwnerPosting`. `Load` defaults remain
  retain-items + slug index. With `RetainItems=false` the engine is
  compact: `Items == nil`, categorical columns are dictionary codes
  (`[]uint16` model/pattern/backdrop/market, `[]uint32` collection-index
  and owner), prices `[]int64`; slug strings live only in the sorted slug
  index, and with `SkipSlugIndex` they are never retained (prefix queries
  then return empty — Q4 is measurable only where the index is built).
  Owner postings are built by counting sort into one flat array. In
  compact mode `ItemAt` leaves ID/Slug empty and Num zero (documented).
- **In-process synthetic generation** (`GenerateSynthetic` +
  `SyntheticOptions{Count, Seed, Collections=125, RetainItems,
  SkipSlugIndex}`): distribution-equivalent to
  `ops/benchdata/generate.py` — 125 collections with Zipf-0.8 sizes, ~8%
  listed, lognormal-ish prices (median 50 USD micro, clipped), Zipf
  shared vocabularies (20 `ModelNN`, 15 `PatternNN`, 24 `BackdropNN` so
  existing bench query names still work), weighted markets, cubed-uniform
  200k owner pool (`0:` + 64 hex digits). The Go RNG stream differs from
  Python's: distribution-equivalent, **not** byte-identical. No NDJSON
  file is written or read. `Load(NDJSON)` keeps working unchanged
  (verified locally at 200k, see below).
- **Mutations** (`Mutation`, `ApplyMutations(muts, rebuild)`,
  `UpdatePrice`, `SetListed`, `RebuildPriceOrder`): prototype cost model
  is O(1) per mutation (price column and/or listed bitmap) plus, for a
  batch, one price-order rebuild O(L log L); with `rebuild=false` the
  rebuild is lazy on the next price walk. All ids are validated before
  any change. This is **not** the §9.6 delta-layer/immutable-epoch design:
  mutations are single-writer and must run between query phases, never
  concurrently with reads. Read methods are concurrent-safe after Build
  provided callers don't mutate returned bitmaps/postings (shared views)
  and no dirty price order exists (rebuild first).

`services/filter-bench/cmd/bitmap-bench/main.go` (backward compatible:
with no new flags it runs the historical sequential Q1–Q4 suite over
`-file`; report keys are only added to):

- `-synthetic-count/-seed/-skip-slug-index/-retain-items/
  -no-retain-items`: in-process generation path and storage switches.
- `-workers N`: N concurrent read-only workers, each running `-reps`
  iterations of (Q1 facet browse + Q2 top-50); reports achieved aggregate
  rps (both query types) and per-query nearest-rank percentiles.
- `-mutate N`: deterministic pseudo-random batch (half price changes,
  half list/unlist flips), apply timed separately from the price-order
  rebuild (mutations/sec both ways), then Q1-floors/Q2 re-measured.

`libs/filterbench/filterbench_property_test.go` (new): deterministic
brute-force property test — a seeded random 400-item engine, 300 trials
comparing facet counts, floors, top-by-price, slug-prefix id sets, and
owner postings against naive scans over `Items`; plus mutation-vs-brute
force (including lazy rebuild), synthetic-distribution checks (seeded
listed share, 125 collections, skip-slug behavior, same-seed
reproducibility), `Load` interning identity, and a concurrent-readers
test (8 goroutines, race-clean on the server).

## Verification (light, local + server tests)

- Local (Windows, Go 1.26.12): `gofmt -l` clean,
  `go vet ./libs/filterbench/... ./services/filter-bench/...` clean,
  `go test ./libs/filterbench/...` pass (7 tests incl. property suite).
  No gcc locally, so no local `-race`; server `-race` below covers it.
- Server (Go 1.26.11, isolated temp source dir, see commands):
  `go vet` clean, `go test -race -count=1 ./libs/filterbench/...` pass.
- Local sanity only (not substitutes for the server numbers): 200k
  synthetic and 200k NDJSON (`-file`, 49 MB temp file, deleted after)
  both run the full suite incl. workers/mutation; a 1M synthetic local
  run (seed 20261211, reps 50) built in 527 ms with 124 MB heap, Q4
  prefix hits 25,979 — identical to the original 1M spike record.
  Small-batch local mutation apply times fall under Windows timer
  resolution and read 0; server figures at 100k batches are the evidence.

## Server results — 12M (slug index built, seed 20261211, reps 200)

Command: `GOMEMLIMIT=6000MiB ./bitmap-bench -synthetic-count 12000000
-seed 20261211 -reps 200 -workers 4 -mutate 100000 -json report-12m.json`
(wall 63.9 s total). Build **18.4 s**, heap **1,139 MB** (compact mode
with slug index; the earlier retained-Items NDJSON build on this server
recorded 165 s / 4.4 GB — different storage mode and no NDJSON parse).

| Query (sequential) | p50 ms | p95 ms | p99 ms | max ms | results |
|---|---:|---:|---:|---:|---:|
| Q1 facet browse | 27.5 | 59.0 | 86.4 | 119.3 | 472,749 (candidate 1,378,431) |
| Q1 floors | 3.05 | 3.30 | 3.40 | 5.57 | 20 floors, 715 scanned |
| Q2 cross-attr top-50 | 6.68 | 17.3 | 24.4 | 79.0 | 50 (10,124 candidates, 74,481 scanned) |
| Q3 owner posting | ~0.0003 | 0.0006 | 0.0023 | 0.016 | 10 items |
| Q4 slug prefix `Bench000-1` | 6.84 | 20.3 | 101.6 | 181.1 | 489,543 |

Concurrent (4 workers × 200 iterations × (Q1+Q2) = 1,600 queries,
28.7 s, **55.8 aggregate rps** on 2 CPUs): Q1 p50 115.3 / p99 264.6 ms
(mean 118.6), Q2 p50 14.5 / p99 105.6 ms (mean 23.6). Four workers on two
cores saturate CPU and memory bandwidth (each Q1 walks 59 bitmaps ×
1.5 MB); treat as a box-bound observation, not a throughput claim.

Mutation batch (100,000): apply-only **4.56 ms (21.9M/s)**, price-order
rebuild (960k listed) **890 ms**, inclusive **111,793/s**. After-mutation
Q1 floors p50 2.13 ms and Q2 p50 4.86 ms vs 3.05/6.68 ms before — within
server noise; candidate counts moved consistently with the list flips
(Q2 candidates 10,124 → 10,554).

## Server results — 50M (slug index SKIPPED, seed 20261211, reps 100)

Attempted because the 12M gate projected ~2.6 GB live heap and the box
had 6.5 GiB available. Command: `GOMEMLIMIT=5500MiB ./bitmap-bench
-synthetic-count 50000000 -seed 20261211 -skip-slug-index -reps 100
-workers 4 -mutate 100000 -json report-50m.json` (wall 126.7 s).
Build **27.6 s**, heap **2,637 MB**. **Q4 was not measured at 50M** (slug
index skipped by design; `q4_skipped` recorded in the report).

| Query (sequential) | p50 ms | p95 ms | p99 ms | max ms | results |
|---|---:|---:|---:|---:|---:|
| Q1 facet browse | 112.7 | 181.7 | 254.3 | 406.5 | 1,969,981 (candidate 5,743,432) |
| Q1 floors | 12.8 | 16.7 | 53.6 | 55.3 | 20 floors, 542 scanned |
| Q2 cross-attr top-50 | 26.4 | 43.0 | 116.4 | 120.4 | 50 (42,854 candidates, 291,867 scanned) |
| Q3 owner posting | ~0.0003 | 0.0006 | 0.011 | 0.023 | 855,656 items (see caveat) |

Concurrent (4 × 100 × (Q1+Q2) = 800 queries, 69.4 s, **11.5 aggregate
rps**): Q1 p50 520.8 / p99 1,079.5 ms, Q2 p50 118.9 / p99 474.1 ms —
2-core saturation with plain bitsets (each Q1 streams ~369 MB of
bitmaps), not a load certification.

Mutation batch (100,000): apply-only **6.11 ms (16.4M/s)**, rebuild
(4.0M listed) **5.22 s**, inclusive **19,133/s**. After-mutation floors
p50 9.13 ms, Q2 p50 36.1 ms (vs 26.4 before; noise-level differences, no
degradation conclusion either way from one batch).

Caveat on Q3 at 50M: with 50M cubed-uniform draws every owner in the
200k pool occurs many times, so the bench's "owner with 3–10 items"
fixture falls back to the largest posting (855,656 items, owner index
0). The number measured is posting-length return, as at other scales.

## Exact server commands used (reproducible)

SSH preflight was read-only (Git OpenSSH, hybrid KEX per
`ops/server-testing.md`, `StrictHostKeyChecking=yes`, the
workstation-external PEM for this host — its contents were never read,
printed, or copied; the `~/.ssh/*.pem` candidate was already known from
the parallel external-contender record to be unauthorized for this host,
and `Downloads\lochin-test.pem` matched the same-day verification).
Source was synced as an explicit file allow-list into an **isolated**
server temp dir (never into `/home/ubuntu/lochin-testing`, no Docker, no
volume operations of any kind):

```sh
ssh -i <external-pem> -o BatchMode=yes -o IdentitiesOnly=yes \
  -o StrictHostKeyChecking=yes -o ConnectTimeout=15 \
  -o KexAlgorithms=mlkem768x25519-sha256,sntrup761x25519-sha512,sntrup761x25519-sha512@openssh.com \
  ubuntu@18.192.122.16 'hostname; uname -srm; nproc; free -h; df -h /home/ubuntu'
mkdir -p /home/ubuntu/spike-d-bench-20261211/src/libs/filterbench \
         /home/ubuntu/spike-d-bench-20261211/src/services/filter-bench/cmd/bitmap-bench
# scp (same options): libs/filterbench/{filterbench.go,filterbench_property_test.go,filterbench_test.go},
# services/filter-bench/cmd/bitmap-bench/main.go, go.mod, go.sum
# (temp-copy go.mod only: go directive 1.26.12 -> 1.26.11 for the server toolchain)
cd /home/ubuntu/spike-d-bench-20261211/src
PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local go vet ./libs/filterbench/... ./services/filter-bench/...
PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local go test -race -count=1 ./libs/filterbench/...
PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local go build -o ../bitmap-bench ./services/filter-bench/cmd/bitmap-bench
cd /home/ubuntu/spike-d-bench-20261211
GOMEMLIMIT=6000MiB ./bitmap-bench -synthetic-count 12000000 -seed 20261211 -reps 200 -workers 4 -mutate 100000 -json report-12m.json
GOMEMLIMIT=5500MiB ./bitmap-bench -synthetic-count 50000000 -seed 20261211 -skip-slug-index -reps 100 -workers 4 -mutate 100000 -json report-50m.json
# cleanup: rm -rf /home/ubuntu/spike-d-bench-20261211   (verified removed)
```

Cleanup confirmation: the server temp dir was deleted after both runs
(`ls /home/ubuntu` shows only pre-existing entries); Docker was never
invoked and no volume was reset, deleted, or pruned. Locally, the only
dataset file ever created was a 49 MB NDJSON in the workstation temp dir
for the `-file` path check, deleted immediately; no >100 MB local files
were created (all large generation was in-process, on the server).

## Prototype limitations remaining vs §9.6/§9.10

- Plain `[]uint64` bitsets, no Roaring compression; **shared vocabulary**
  (20 models) vs. real per-collection vocabularies (~7,940 models per
  collection in reality) — absolute memory/latency overstates a
  compressed per-collection design, as already caveated in the 1M spike.
- No delta layer, immutable epochs, background compaction, checkpoint/
  restore, replication, or sharding; mutations are single-writer between
  phases with batch (or lazy-first-read) price-order rebuilds. The
  inclusive batch rates above are **not** sustained-stream §9.10 evidence
  (≥5,000 mutations/s with p99 degradation ≤20%): at 50M one rebuild
  alone costs 5.2 s, which the §9.6 delta/compaction design exists to
  avoid. Batch flips also don't update market (newly listed keep
  `none`) — a bench-only simplification.
- No load certification: concurrency was 4 workers on a co-located
  2-CPU box with a Q1+Q2-only mix, not the §9.10 60/20/10/10 mix at
  500/2,000/5,000 rps with a separate load generator; no NFR-01 claim.
- Q4/slug-prefix unmeasured at 50M by design (index skipped to fit the
  box); slug-index memory at 50M remains unmeasured and needs sized
  hardware. At 12M the index is included in the 1,139 MB heap.
- Synthetic data is distribution-equivalent only (different RNG stream
  from `generate.py`, no real items); bench flips/mutations are
  synthetic too.
- Compact-mode `ItemAt` omits ID/Slug/Num; returned bitmaps and owner
  postings are shared read-only views — caller mutation corrupts engine
  state (documented on the package).
- Heap figures are post-GC `HeapAlloc` at this prototype's retention
  choices; production Hot Index memory (§9.6: ~1–2 GB @12M, ~4–8 GB
  @50M) is a different design point and is neither confirmed nor denied
  by these numbers.

Bottom line: the *operations* (bitmap facet popcounts, price-order
floors/top-K walks, owner postings, slug-prefix range) remain cheap at
12M and, except Q4 and the deliberately heavy plain-bitset facet scan,
at 50M on this small box; the §9.6 production mechanisms (compression,
delta/epochs/compaction, persistence, replication) and §9.10 load
certification remain open work, unchanged by this prototype completion.
