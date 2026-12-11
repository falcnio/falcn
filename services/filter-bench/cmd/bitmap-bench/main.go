// Command bitmap-bench runs the Spike D query suite against the in-memory
// bitmap prototype over a generated NDJSON dataset and prints a JSON report.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"runtime"
	"sort"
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
	sort.Float64s(samples)
	sum := 0.0
	for _, s := range samples {
		sum += s
	}
	return name, stats{
		Reps: reps, P50MS: percentile(samples, 0.50), P95MS: percentile(samples, 0.95),
		P99MS: percentile(samples, 0.99), MaxMS: samples[len(samples)-1],
		MeanMS: sum / float64(len(samples)), Results: results, Extra: extra,
	}
}

func main() {
	file := flag.String("file", "", "NDJSON benchmark dataset")
	reps := flag.Int("reps", 200, "measured repetitions per query after warmup")
	jsonOut := flag.String("json", "", "optional report output path (default stdout)")
	flag.Parse()
	if *file == "" || *reps < 10 {
		fmt.Fprintln(os.Stderr, "bitmap-bench: -file required and -reps >= 10")
		os.Exit(2)
	}
	f, err := os.Open(*file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bitmap-bench: open failed")
		os.Exit(2)
	}
	buildStart := time.Now()
	engine, err := filterbench.Load(f)
	f.Close()
	if err != nil {
		fmt.Fprintln(os.Stderr, "bitmap-bench: load failed")
		os.Exit(2)
	}
	buildMS := float64(time.Since(buildStart).Microseconds()) / 1000.0

	// Largest collection and a mid-size owner posting for the suite.
	collectionCounts := make(map[int]int)
	for _, it := range engine.Items {
		collectionCounts[it.Collection]++
	}
	topCollection, topSize := 0, 0
	for c, n := range collectionCounts {
		if n > topSize {
			topCollection, topSize = c, n
		}
	}
	ownerCounts := make(map[string]int)
	for _, item := range engine.Items {
		ownerCounts[item.Owner]++
	}
	ownerExample, ownerSize := "", 0
	for owner, n := range ownerCounts {
		if n >= 3 && n <= 10 {
			ownerExample, ownerSize = owner, n
			break
		}
	}
	if ownerExample == "" {
		for owner, n := range ownerCounts {
			if n > ownerSize {
				ownerExample, ownerSize = owner, n
			}
		}
	}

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

	queries := make(map[string]stats)
	_, queries["q1_facet_browse"] = run("q1_facet_browse", *reps, func() (int, any) {
		cand := engine.CollectionBitmap(topCollection)
		mc := filterbench.FacetCounts(cand, modelValues)
		pc := filterbench.FacetCounts(cand, patternValues)
		bc := filterbench.FacetCounts(cand, backdropValues)
		return mc["Model01"] + pc["Pattern01"] + bc["Backdrop01"], map[string]int{"candidate": cand.Count()}
	})
	_, queries["q1_floors"] = run("q1_floors", *reps, func() (int, any) {
		cand := filterbench.IntersectAND([]filterbench.Bitset{engine.CollectionBitmap(topCollection), engine.ListedBitmap()}, words)
		floors, scanned := engine.Floors(cand, func(it filterbench.Item) string { return it.Model }, wantedModels)
		return len(floors), map[string]int{"scanned": scanned}
	})
	_, queries["q2_cross_attribute_top50"] = run("q2", *reps, func() (int, any) {
		cand := filterbench.IntersectAND([]filterbench.Bitset{
			filterbench.UnionOR([]filterbench.Bitset{engine.ModelBitmap("Model01"), engine.ModelBitmap("Model02")}, words),
			engine.BackdropBitmap("Backdrop05"), engine.ListedBitmap(),
		}, words)
		top, scanned := engine.TopByPrice(cand, 50, 10_000_000, 500_000_000)
		return len(top), map[string]int{"candidates": cand.Count(), "scanned": scanned}
	})
	_, queries["q3_owner_posting"] = run("q3", *reps, func() (int, any) {
		posting := engine.OwnerPosting(ownerExample)
		return len(posting), map[string]int{"owner_items": len(posting)}
	})
	_, queries["q4_slug_prefix"] = run("q4", *reps, func() (int, any) {
		b := engine.SlugPrefixBitmap("Bench000-1")
		return b.Count(), nil
	})

	runtime.GC()
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	report := map[string]any{
		"engine":              "bitmap-prototype-go",
		"documents":           engine.Len(),
		"build_ms":            buildMS,
		"heap_alloc_mb":       float64(mem.HeapAlloc) / 1e6,
		"bitmaps":             engine.MemoryBits(),
		"distinct":            map[string]int{"models": engine.DistinctModels(), "owners": engine.DistinctOwners()},
		"top_collection":      map[string]int{"collection": topCollection, "items": topSize},
		"owner_example_items": ownerSize,
		"queries":             queries,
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
