// Command bitmap-bench runs the Spike D query suite against the in-memory
// bitmap prototype and prints a JSON report.
//
// Data source is either an NDJSON dataset (-file, historical behavior) or
// an in-process distribution-equivalent synthetic generation
// (-synthetic-count; mirrors ops/benchdata/generate.py distributions with
// a recorded seed, no dataset file is written). Optional phases, all off
// by default so the historical sequential suite is unchanged when the new
// flags are unused:
//
//	-mutate N    apply N price/list mutations (apply timed separately from
//	  the price-order rebuild), then re-run the floor/top queries.
//	-workers N   run the Q1/Q2 mix on N concurrent read-only workers and
//	  report achieved aggregate rps plus per-query percentiles. Mutations
//	  never run concurrently with reads (prototype limitation vs. plan
//	  section 9.6 delta/epoch design); when both are set, mutation runs
//	  first and its rebuild completes before workers start.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/lochin-app/lochin/libs/filterbench"
)

type stats struct {
	Reps    int     `json:"reps"`
	P50MS   float64 `json:"p50_ms"`
	P95MS   float64 `json:"p95_ms"`
	P99MS   float64 `json:"p99_ms"`
	MaxMS   float64 `json:"max_ms"`
	MeanMS  float64 `json:"mean_ms"`
	Results int     `json:"results"`
	Extra   any     `json:"extra,omitempty"`
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(p*float64(len(sorted))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func summarise(samples []float64, results int, extra any) stats {
	sort.Float64s(samples)
	sum := 0.0
	for _, s := range samples {
		sum += s
	}
	return stats{
		Reps: len(samples), P50MS: percentile(samples, 0.50), P95MS: percentile(samples, 0.95),
		P99MS: percentile(samples, 0.99), MaxMS: samples[len(samples)-1],
		MeanMS: sum / float64(len(samples)), Results: results, Extra: extra,
	}
}

func run(name string, reps int, fn func() (int, any)) (string, stats) {
	fn() // warmup
	samples := make([]float64, 0, reps)
	var results int
	var extra any
	for i := 0; i < reps; i++ {
		start := time.Now()
		results, extra = fn()
		samples = append(samples, float64(time.Since(start).Nanoseconds())/1e6)
	}
	return name, summarise(samples, results, extra)
}

func heapMB() float64 {
	runtime.GC()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	return float64(mem.HeapAlloc) / 1e6
}

type workerSamples struct {
	q1    []float64
	q2    []float64
	q1Res int
	q2Res int
	q1Ext any
	q2Ext any
}

func main() {
	file := flag.String("file", "", "NDJSON benchmark dataset")
	reps := flag.Int("reps", 200, "measured repetitions per query after warmup")
	jsonOut := flag.String("json", "", "optional report output path (default stdout)")
	syntheticCount := flag.Int("synthetic-count", 0, "generate this many items in-process (distribution-equivalent to ops/benchdata/generate.py); overrides -file when > 0")
	seed := flag.Int64("seed", 20261211, "synthetic generation seed (recorded in the report)")
	skipSlugIndex := flag.Bool("skip-slug-index", false, "skip the sorted slug index (Q4 then skipped; slug strings are not retained)")
	retainItems := flag.Bool("retain-items", false, "synthetic mode: retain full Items (default: compact coded columns, no Items)")
	noRetainItems := flag.Bool("no-retain-items", false, "-file mode: use compact coded columns instead of retaining Items (historical default retains)")
	workers := flag.Int("workers", 0, "concurrent Q1/Q2 read workers (0 = off); each worker runs -reps iterations")
	mutate := flag.Int("mutate", 0, "mutation batch size applied between query phases (0 = off)")
	flag.Parse()
	if *reps < 10 || (*file == "" && *syntheticCount <= 0) || *workers < 0 || *mutate < 0 {
		fmt.Fprintln(os.Stderr, "bitmap-bench: -file or -synthetic-count required, -reps >= 10, -workers/-mutate >= 0")
		os.Exit(2)
	}

	var engine *filterbench.Engine
	var err error
	source := "ndjson"
	buildStart := time.Now()
	if *syntheticCount > 0 {
		source = "synthetic-distribution-equivalent"
		engine, err = filterbench.GenerateSynthetic(filterbench.SyntheticOptions{
			Count:         *syntheticCount,
			Seed:          *seed,
			RetainItems:   *retainItems,
			SkipSlugIndex: *skipSlugIndex,
		})
	} else {
		var f *os.File
		f, err = os.Open(*file)
		if err != nil {
			fmt.Fprintln(os.Stderr, "bitmap-bench: open failed")
			os.Exit(2)
		}
		engine, err = filterbench.LoadWithOptions(f, filterbench.LoadOptions{
			RetainItems:   !*noRetainItems,
			SkipSlugIndex: *skipSlugIndex,
		})
		f.Close()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "bitmap-bench: load failed:", err)
		os.Exit(2)
	}
	// Keep the engine reachable until main returns so heapMB's forced
	// GC cannot collect it mid-report (it would read ~0 after the last
	// query phase otherwise).
	defer runtime.KeepAlive(engine)
	buildMS := float64(time.Since(buildStart).Nanoseconds()) / 1e6

	// Largest collection and a mid-size owner posting for the suite.
	topCollection, topSize := 0, 0
	for c, n := range engine.CollectionCounts() {
		if n > topSize || (n == topSize && c < topCollection) {
			topCollection, topSize = c, n
		}
	}
	ownerExample, ownerSize := engine.ExampleOwnerPosting()

	words := (engine.Len() + 63) / 64
	modelValues := make(map[string]filterbench.Bitset)
	patternValues := make(map[string]filterbench.Bitset)
	backdropValues := make(map[string]filterbench.Bitset)
	for i := 0; i < 20; i++ {
		name := fmt.Sprintf("Model%02d", i)
		modelValues[name] = engine.ModelBitmap(name)
	}
	for i := 0; i < 15; i++ {
		name := fmt.Sprintf("Pattern%02d", i)
		patternValues[name] = engine.PatternBitmap(name)
	}
	for i := 0; i < 24; i++ {
		name := fmt.Sprintf("Backdrop%02d", i)
		backdropValues[name] = engine.BackdropBitmap(name)
	}
	wantedModels := make(map[string]bool, len(modelValues))
	for name := range modelValues {
		wantedModels[name] = true
	}

	q1Facet := func() (int, any) {
		cand := engine.CollectionBitmap(topCollection)
		mc := filterbench.FacetCounts(cand, modelValues)
		pc := filterbench.FacetCounts(cand, patternValues)
		bc := filterbench.FacetCounts(cand, backdropValues)
		return mc["Model01"] + pc["Pattern01"] + bc["Backdrop01"], map[string]int{"candidate": cand.Count()}
	}
	q1Floors := func() (int, any) {
		cand := filterbench.IntersectAND([]filterbench.Bitset{engine.CollectionBitmap(topCollection), engine.ListedBitmap()}, words)
		floors, scanned := engine.Floors(cand, func(it filterbench.Item) string { return it.Model }, wantedModels)
		return len(floors), map[string]int{"scanned": scanned}
	}
	q2Top := func() (int, any) {
		cand := filterbench.IntersectAND([]filterbench.Bitset{
			filterbench.UnionOR([]filterbench.Bitset{engine.ModelBitmap("Model01"), engine.ModelBitmap("Model02")}, words),
			engine.BackdropBitmap("Backdrop05"), engine.ListedBitmap(),
		}, words)
		top, scanned := engine.TopByPrice(cand, 50, 10_000_000, 500_000_000)
		return len(top), map[string]int{"candidates": cand.Count(), "scanned": scanned}
	}
	q3Owner := func() (int, any) {
		posting := engine.OwnerPosting(ownerExample)
		return len(posting), map[string]int{"owner_items": len(posting)}
	}
	q4Slug := func() (int, any) {
		b := engine.SlugPrefixBitmap("Bench000-1")
		return b.Count(), nil
	}

	queries := make(map[string]stats)
	_, queries["q1_facet_browse"] = run("q1_facet_browse", *reps, q1Facet)
	_, queries["q1_floors"] = run("q1_floors", *reps, q1Floors)
	_, queries["q2_cross_attribute_top50"] = run("q2", *reps, q2Top)
	_, queries["q3_owner_posting"] = run("q3", *reps, q3Owner)
	hasSlugIndex := engine.HasSlugIndex()
	if hasSlugIndex {
		_, queries["q4_slug_prefix"] = run("q4", *reps, q4Slug)
	}
	heapAfterSequentialMB := heapMB()

	report := map[string]any{
		"engine":              "bitmap-prototype-go",
		"source":              source,
		"documents":           engine.Len(),
		"build_ms":            buildMS,
		"heap_alloc_mb":       heapAfterSequentialMB,
		"bitmaps":             engine.MemoryBits(),
		"distinct":            map[string]int{"models": engine.DistinctModels(), "owners": engine.DistinctOwners(), "collections": engine.DistinctCollections()},
		"top_collection":      map[string]int{"collection": topCollection, "items": topSize},
		"owner_example_items": ownerSize,
		"queries":             queries,
	}
	if *syntheticCount > 0 {
		report["seed"] = *seed
	}
	report["skip_slug_index"] = *skipSlugIndex
	report["retain_items"] = engine.Items != nil
	if v := os.Getenv("GOMEMLIMIT"); v != "" {
		report["gomemlimit_env"] = v
	}
	if !hasSlugIndex {
		report["q4_skipped"] = "slug index not built (-skip-slug-index or compact skip); prefix query not measurable at this scale"
	}

	// Mutation phase (single-writer, between query phases): apply the
	// batch without rebuilding, time the rebuild separately, then
	// re-measure the price-sensitive queries.
	if *mutate > 0 {
		muts := make([]filterbench.Mutation, 0, *mutate)
		rng := rand.New(rand.NewSource(*seed ^ 0x4d7574))
		seen := make(map[uint32]struct{}, *mutate)
		for len(muts) < *mutate {
			id := uint32(rng.Intn(engine.Len()))
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			if len(muts)%2 == 0 {
				// Price change only (listed or not).
				muts = append(muts, filterbench.Mutation{
					ID:            id,
					PriceUSDMicro: int64(1000 + rng.Intn(1_000_000_000)),
					HasPrice:      true,
				})
			} else {
				// List/unlist flip; newly listed items get a price.
				m := filterbench.Mutation{ID: id, Listed: !engine.IsListed(id), HasListed: true}
				if m.Listed {
					m.HasPrice = true
					m.PriceUSDMicro = int64(1000 + rng.Intn(1_000_000_000))
				}
				muts = append(muts, m)
			}
		}
		applyStart := time.Now()
		if err := engine.ApplyMutations(muts, false); err != nil {
			fmt.Fprintln(os.Stderr, "bitmap-bench: mutation failed:", err)
			os.Exit(2)
		}
		applyMS := float64(time.Since(applyStart).Nanoseconds()) / 1e6
		rebuildStart := time.Now()
		engine.RebuildPriceOrder()
		rebuildMS := float64(time.Since(rebuildStart).Nanoseconds()) / 1e6
		totalMS := applyMS + rebuildMS
		_, floorsAfter := run("q1_floors_after_mutation", *reps, q1Floors)
		_, topAfter := run("q2_after_mutation", *reps, q2Top)
		perSec := func(ms float64) float64 {
			if ms <= 0 {
				return 0
			}
			return float64(len(muts)) / (ms / 1000.0)
		}
		report["mutation"] = map[string]any{
			"requested":                      *mutate,
			"applied":                        len(muts),
			"apply_ms":                       applyMS,
			"rebuild_price_order_ms":         rebuildMS,
			"total_ms":                       totalMS,
			"mutations_per_sec_apply_only":   perSec(applyMS),
			"mutations_per_sec_incl_rebuild": perSec(totalMS),
			"cost_model":                     "prototype: O(1) per mutation (price column / listed bitmap) plus one batch price-order rebuild O(L log L); no delta layer or epochs (plan 9.6 target)",
			"q1_floors_after_mutation":       floorsAfter,
			"q2_cross_attribute_top50_after_mutation": topAfter,
		}
		report["heap_alloc_mb_after_mutation"] = heapMB()
	}

	// Concurrent read-only phase: N workers, each running -reps
	// iterations of (Q1 facet browse, Q2 top-50). Reports achieved
	// aggregate queries/sec over both query types and per-query
	// nearest-rank percentiles across all workers.
	if *workers > 0 {
		perWorker := make([]workerSamples, *workers)
		startBarrier := make(chan struct{})
		var wg sync.WaitGroup
		for w := 0; w < *workers; w++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				<-startBarrier
				s := workerSamples{
					q1: make([]float64, 0, *reps),
					q2: make([]float64, 0, *reps),
				}
				for i := 0; i < *reps; i++ {
					t0 := time.Now()
					s.q1Res, s.q1Ext = q1Facet()
					s.q1 = append(s.q1, float64(time.Since(t0).Nanoseconds())/1e6)
					t1 := time.Now()
					s.q2Res, s.q2Ext = q2Top()
					s.q2 = append(s.q2, float64(time.Since(t1).Nanoseconds())/1e6)
				}
				perWorker[w] = s
			}(w)
		}
		concStart := time.Now()
		close(startBarrier)
		wg.Wait()
		elapsedMS := float64(time.Since(concStart).Nanoseconds()) / 1e6
		q1Samples := make([]float64, 0, *workers**reps)
		q2Samples := make([]float64, 0, *workers**reps)
		var q1Res, q2Res int
		var q1Ext, q2Ext any
		for _, s := range perWorker {
			q1Samples = append(q1Samples, s.q1...)
			q2Samples = append(q2Samples, s.q2...)
			q1Res, q2Res, q1Ext, q2Ext = s.q1Res, s.q2Res, s.q1Ext, s.q2Ext
		}
		totalQueries := *workers * *reps * 2
		report["concurrent"] = map[string]any{
			"workers":         *workers,
			"reps_per_worker": *reps,
			"total_queries":   totalQueries,
			"elapsed_ms":      elapsedMS,
			"aggregate_rps":   float64(totalQueries) / (elapsedMS / 1000.0),
			"mix":             "per iteration: 1x q1_facet_browse + 1x q2_cross_attribute_top50",
			"queries": map[string]stats{
				"q1_facet_browse":          summarise(q1Samples, q1Res, q1Ext),
				"q2_cross_attribute_top50": summarise(q2Samples, q2Res, q2Ext),
			},
		}
		report["heap_alloc_mb_after_concurrent"] = heapMB()
	}

	data, _ := json.MarshalIndent(report, "", "  ")
	if *jsonOut != "" {
		if err := os.WriteFile(*jsonOut, append(data, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "bitmap-bench: write failed")
			os.Exit(2)
		}
	} else {
		fmt.Println(string(data))
	}
}
