package filterbench

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"unsafe"
)

// Brute-force reference checks (§18.4 correctness completion): a small
// seeded random engine is queried through the bitmap/price-walk paths and
// every result is compared against a naive scan over Engine.Items. The
// brute-force helpers below share no code with the engine query paths.

var (
	propModels    = []string{"Model00", "Model01", "Model02", "Model03", "Model04"}
	propPatterns  = []string{"Pattern00", "Pattern01", "Pattern02"}
	propBackdrops = []string{"Backdrop00", "Backdrop01", "Backdrop02", "Backdrop03"}
	propMarkets   = []string{"mrkt", "portals", "none"}
	propOwners    = func() []string {
		s := make([]string, 12)
		for i := range s {
			s[i] = fmt.Sprintf("0:owner%02d", i)
		}
		return s
	}()
)

func buildRandomEngine(t *testing.T, seed int64, n int) *Engine {
	t.Helper()
	rng := rand.New(rand.NewSource(seed))
	b := NewBuilder() // retain items + slug index, like Load
	for i := 0; i < n; i++ {
		collection := rng.Intn(5)
		listed := rng.Float64() < 0.35
		price := int64(0)
		if listed {
			price = int64(rng.Intn(2000))*1000 + 500
		}
		it := Item{
			ID:            fmt.Sprint(i),
			Slug:          fmt.Sprintf("Bench%03d-%d", collection, i+1),
			Collection:    collection,
			Num:           i + 1,
			Model:         propModels[rng.Intn(len(propModels))],
			Pattern:       propPatterns[rng.Intn(len(propPatterns))],
			Backdrop:      propBackdrops[rng.Intn(len(propBackdrops))],
			PriceUSDMicro: price,
			Listed:        listed,
			Market:        propMarkets[rng.Intn(len(propMarkets))],
			Owner:         propOwners[rng.Intn(len(propOwners))],
		}
		if err := b.Add(it); err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}
	e, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func bruteFacetCounts(items []Item, collection int, listedOnly bool, field func(Item) string, values []string) map[string]int {
	out := make(map[string]int, len(values))
	for _, v := range values {
		out[v] = 0
	}
	for _, it := range items {
		if it.Collection != collection || (listedOnly && !it.Listed) {
			continue
		}
		if _, ok := out[field(it)]; ok {
			out[field(it)]++
		}
	}
	return out
}

func bruteFloors(items []Item, collection int, wanted map[string]bool) map[string]int64 {
	out := make(map[string]int64)
	for _, it := range items {
		if it.Collection != collection || !it.Listed || !wanted[it.Model] {
			continue
		}
		if cur, ok := out[it.Model]; !ok || it.PriceUSDMicro < cur {
			out[it.Model] = it.PriceUSDMicro
		}
	}
	return out
}

func bruteTopByPrice(items []Item, match func(Item) bool, k int, minP, maxP int64) []uint32 {
	var ids []uint32
	for i, it := range items {
		if !it.Listed || !match(it) {
			continue
		}
		if minP > 0 && it.PriceUSDMicro < minP {
			continue
		}
		if maxP > 0 && it.PriceUSDMicro > maxP {
			continue
		}
		ids = append(ids, uint32(i))
	}
	sort.Slice(ids, func(a, b int) bool {
		pa, pb := items[ids[a]].PriceUSDMicro, items[ids[b]].PriceUSDMicro
		if pa != pb {
			return pa < pb
		}
		return ids[a] < ids[b]
	})
	if len(ids) > k {
		ids = ids[:k]
	}
	return ids
}

func TestPropertyQueriesVsBruteForce(t *testing.T) {
	e := buildRandomEngine(t, 20261211, 400)
	if !e.compact && len(e.Items) != 400 {
		t.Fatalf("retained items = %d, want 400", len(e.Items))
	}
	words := (e.Len() + 63) / 64
	rng := rand.New(rand.NewSource(99))

	modelValues := make(map[string]Bitset, len(propModels))
	for _, m := range propModels {
		modelValues[m] = e.ModelBitmap(m)
	}
	patternValues := make(map[string]Bitset, len(propPatterns))
	for _, p := range propPatterns {
		patternValues[p] = e.PatternBitmap(p)
	}
	backdropValues := make(map[string]Bitset, len(propBackdrops))
	for _, bd := range propBackdrops {
		backdropValues[bd] = e.BackdropBitmap(bd)
	}

	for trial := 0; trial < 300; trial++ {
		collection := rng.Intn(6) // 5 may be empty
		listedOnly := rng.Float64() < 0.5

		// Facet counts: collection (∧ listed) ∩ each model/pattern/backdrop.
		var candInputs []Bitset
		candInputs = append(candInputs, e.CollectionBitmap(collection))
		if listedOnly {
			candInputs = append(candInputs, e.ListedBitmap())
		}
		cand := IntersectAND(candInputs, words)
		for fieldName, check := range map[string]struct {
			values map[string]Bitset
			names  []string
			field  func(Item) string
		}{
			"model":    {modelValues, propModels, func(it Item) string { return it.Model }},
			"pattern":  {patternValues, propPatterns, func(it Item) string { return it.Pattern }},
			"backdrop": {backdropValues, propBackdrops, func(it Item) string { return it.Backdrop }},
		} {
			got := FacetCounts(cand, check.values)
			want := bruteFacetCounts(e.Items, collection, listedOnly, check.field, check.names)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("trial %d facet %s coll=%d listedOnly=%v:\n got %v\nwant %v", trial, fieldName, collection, listedOnly, got, want)
			}
		}

		// Floors: cheapest listed price per wanted model in the collection.
		wanted := map[string]bool{}
		for _, m := range propModels {
			if rng.Float64() < 0.7 {
				wanted[m] = true
			}
		}
		floorCand := IntersectAND([]Bitset{e.CollectionBitmap(collection), e.ListedBitmap()}, words)
		gotFloors, _ := e.Floors(floorCand, func(it Item) string { return it.Model }, wanted)
		wantFloors := bruteFloors(e.Items, collection, wanted)
		if !reflect.DeepEqual(gotFloors, wantFloors) {
			t.Fatalf("trial %d floors coll=%d wanted=%v:\n got %v\nwant %v", trial, collection, wanted, gotFloors, wantFloors)
		}

		// Top-by-price: (model in set) ∧ backdrop ∧ listed, price bounds.
		modelSet := map[string]bool{}
		var modelUnionInputs []Bitset
		for _, m := range propModels {
			if rng.Float64() < 0.5 {
				modelSet[m] = true
				modelUnionInputs = append(modelUnionInputs, e.ModelBitmap(m))
			}
		}
		backdrop := propBackdrops[rng.Intn(len(propBackdrops))]
		k := 1 + rng.Intn(10)
		var minP, maxP int64
		if rng.Float64() < 0.5 {
			minP = int64(rng.Intn(1500)) * 1000
		}
		if rng.Float64() < 0.5 {
			maxP = minP + int64(rng.Intn(1500))*1000
			if maxP == 0 {
				maxP = 1
			}
		}
		var topCand Bitset
		if len(modelUnionInputs) > 0 {
			topCand = IntersectAND([]Bitset{
				UnionOR(modelUnionInputs, words),
				e.BackdropBitmap(backdrop),
				e.ListedBitmap(),
			}, words)
		} else {
			topCand = e.ListedBitmap()
		}
		gotTop, _ := e.TopByPrice(topCand, k, minP, maxP)
		_ = collection // cross-collection query: collection filter not applied
		wantTop := bruteTopByPrice(e.Items, func(it Item) bool {
			if len(modelSet) > 0 && !modelSet[it.Model] {
				return false
			}
			if len(modelUnionInputs) > 0 && it.Backdrop != backdrop {
				return false
			}
			return true
		}, k, minP, maxP)
		if len(gotTop) == 0 && len(wantTop) == 0 {
			// both empty: fine
		} else if !reflect.DeepEqual(append([]uint32{}, gotTop...), append([]uint32{}, wantTop...)) {
			t.Fatalf("trial %d top k=%d backdrop=%s models=%v min=%d max=%d:\n got %v\nwant %v",
				trial, k, backdrop, modelSet, minP, maxP, gotTop, wantTop)
		}

		// Slug prefix: exact id sets, both real and synthetic prefixes.
		prefix := ""
		switch rng.Intn(3) {
		case 0:
			src := e.Items[rng.Intn(len(e.Items))].Slug
			prefix = src[:1+rng.Intn(len(src))]
		case 1:
			prefix = "Bench00" + fmt.Sprint(rng.Intn(6)) + "-"
		default:
			prefix = "NoSuchPrefix"
		}
		gotPrefix := e.SlugPrefixBitmap(prefix)
		var wantIDs []uint32
		for i, it := range e.Items {
			if strings.HasPrefix(it.Slug, prefix) {
				wantIDs = append(wantIDs, uint32(i))
			}
		}
		if gotPrefix.Count() != len(wantIDs) {
			t.Fatalf("trial %d slug prefix %q count=%d want %d", trial, prefix, gotPrefix.Count(), len(wantIDs))
		}
		for _, id := range wantIDs {
			if !gotPrefix.Has(int(id)) {
				t.Fatalf("trial %d slug prefix %q missing id %d", trial, prefix, id)
			}
		}

		// Owner posting: exact ordered ids.
		owner := propOwners[rng.Intn(len(propOwners))]
		if trial%17 == 0 {
			owner = "0:nonexistent"
		}
		gotPosting := e.OwnerPosting(owner)
		var wantPosting []uint32
		for i, it := range e.Items {
			if it.Owner == owner {
				wantPosting = append(wantPosting, uint32(i))
			}
		}
		if len(gotPosting) != len(wantPosting) {
			t.Fatalf("trial %d owner %q posting len=%d want %d", trial, owner, len(gotPosting), len(wantPosting))
		}
		for i := range wantPosting {
			if gotPosting[i] != wantPosting[i] {
				t.Fatalf("trial %d owner %q posting[%d]=%d want %d", trial, owner, i, gotPosting[i], wantPosting[i])
			}
		}
	}
}

func TestMutationMatchesBruteForceAfterRebuild(t *testing.T) {
	e := buildRandomEngine(t, 4242, 300)
	words := (e.Len() + 63) / 64
	rng := rand.New(rand.NewSource(7))

	var muts []Mutation
	for i := 0; i < 120; i++ {
		id := uint32(rng.Intn(e.Len()))
		switch rng.Intn(3) {
		case 0:
			muts = append(muts, Mutation{ID: id, PriceUSDMicro: int64(rng.Intn(3000)) * 1000, HasPrice: true})
		case 1:
			muts = append(muts, Mutation{ID: id, Listed: !e.Items[id].Listed, HasListed: true,
				PriceUSDMicro: int64(rng.Intn(3000)) * 1000, HasPrice: true})
		default:
			muts = append(muts, Mutation{ID: id, PriceUSDMicro: int64(rng.Intn(3000)) * 1000, HasPrice: true, Listed: rng.Float64() < 0.5, HasListed: true})
		}
	}
	// Apply without rebuild: the next price walk must rebuild lazily and
	// still agree with the brute-force scan over the mutated Items.
	if err := e.ApplyMutations(muts, false); err != nil {
		t.Fatal(err)
	}
	cand := IntersectAND([]Bitset{e.CollectionBitmap(2), e.ListedBitmap()}, words)
	gotTop, _ := e.TopByPrice(cand, 9, 0, 0)
	wantTop := bruteTopByPrice(e.Items, func(it Item) bool { return it.Collection == 2 }, 9, 0, 0)
	if !reflect.DeepEqual(append([]uint32{}, gotTop...), append([]uint32{}, wantTop...)) {
		t.Fatalf("after lazy rebuild top:\n got %v\nwant %v", gotTop, wantTop)
	}
	// Out-of-range ids are rejected atomically.
	if err := e.ApplyMutations([]Mutation{{ID: uint32(e.Len()) + 100, HasPrice: true, PriceUSDMicro: 1}}, true); err == nil {
		t.Fatal("out-of-range mutation accepted")
	}
	// Single-item APIs.
	id := uint32(3)
	before, _ := e.PriceOf(id)
	if !e.UpdatePrice(id, before+12345) {
		t.Fatal("UpdatePrice failed")
	}
	if p, _ := e.PriceOf(id); p != before+12345 {
		t.Fatalf("price after UpdatePrice = %d, want %d", p, before+12345)
	}
	if !e.SetListed(id, true) || !e.IsListed(id) {
		t.Fatal("SetListed(true) not reflected")
	}
	e.RebuildPriceOrder()
	if !e.SetListed(id, false) || e.IsListed(id) {
		t.Fatal("SetListed(false) not reflected")
	}
}

func TestSyntheticGeneratorMatchesDistributions(t *testing.T) {
	e, err := GenerateSynthetic(SyntheticOptions{Count: 20000, Seed: 20261211})
	if err != nil {
		t.Fatal(err)
	}
	if e.Len() != 20000 {
		t.Fatalf("len=%d", e.Len())
	}
	if e.compact == false {
		t.Fatal("synthetic default should be compact")
	}
	if e.Items != nil {
		t.Fatal("compact engine must not retain Items")
	}
	if !e.HasSlugIndex() {
		t.Fatal("slug index should be built by default")
	}
	if e.DistinctCollections() != 125 {
		t.Fatalf("collections=%d, want 125", e.DistinctCollections())
	}
	if e.DistinctModels() != 20 {
		t.Fatalf("models=%d, want 20", e.DistinctModels())
	}
	listed := 0
	for id := range e.Len() {
		it, ok := e.ItemAt(uint32(id))
		if !ok {
			t.Fatalf("ItemAt(%d) missing", id)
		}
		if it.Model == "" || it.Pattern == "" || it.Backdrop == "" || it.Owner == "" || it.Market == "" {
			t.Fatalf("item %d incomplete: %+v", id, it)
		}
		if it.Listed {
			listed++
			if it.PriceUSDMicro <= 0 {
				t.Fatalf("listed item %d has price %d", id, it.PriceUSDMicro)
			}
		}
	}
	pct := float64(listed) / float64(e.Len()) * 100
	if pct < 6 || pct > 10 {
		t.Fatalf("listed %%=%.2f outside 6..10 (seeded expectation ~8)", pct)
	}
	// Catalog counts via accessors must agree with a manual ItemAt scan.
	counts := e.CollectionCounts()
	total := 0
	for _, c := range counts {
		total += c
	}
	if total != e.Len() {
		t.Fatalf("collection counts sum=%d len=%d", total, e.Len())
	}
	if got := e.SlugPrefixBitmap("Bench000-1").Count(); got == 0 {
		t.Fatal("Bench000-1 slug prefix empty on synthetic engine")
	}

	// SkipSlugIndex: no index retained, prefix queries are empty.
	e2, err := GenerateSynthetic(SyntheticOptions{Count: 2000, Seed: 1, SkipSlugIndex: true})
	if err != nil {
		t.Fatal(err)
	}
	if e2.HasSlugIndex() {
		t.Fatal("slug index built despite SkipSlugIndex")
	}
	if got := e2.SlugPrefixBitmap("Bench000-1").Count(); got != 0 {
		t.Fatalf("slug prefix with skipped index = %d, want 0", got)
	}

	// Same seed reproduces the same listed count (deterministic).
	e3, err := GenerateSynthetic(SyntheticOptions{Count: 20000, Seed: 20261211, SkipSlugIndex: true})
	if err != nil {
		t.Fatal(err)
	}
	listed3 := 0
	for id := range e3.Len() {
		if e3.IsListed(uint32(id)) {
			listed3++
		}
	}
	if listed3 != listed {
		t.Fatalf("same-seed listed count differs: %d vs %d", listed3, listed)
	}
}

func TestLoadInternsAndRetains(t *testing.T) {
	e := fixture(t)
	// Interning: repeated categorical values share one backing string.
	p0, p1 := e.Items[0].Pattern, e.Items[1].Pattern
	if p0 != p1 {
		t.Fatalf("patterns differ unexpectedly")
	}
	// Cheap identity check: interned strings share one backing array.
	if unsafe.StringData(e.Items[0].Model) != unsafe.StringData(e.Items[2].Model) {
		t.Fatal("Model01 strings not interned across items 0 and 2")
	}
	if unsafe.StringData(e.Items[0].Owner) != unsafe.StringData(e.Items[2].Owner) {
		t.Fatal("owner strings not interned across items 0 and 2")
	}
}

func TestConcurrentReaders(t *testing.T) {
	e := buildRandomEngine(t, 777, 600)
	words := (e.Len() + 63) / 64
	// Reference results computed single-threaded.
	refCand := IntersectAND([]Bitset{e.CollectionBitmap(1), e.ListedBitmap()}, words)
	refTop, _ := e.TopByPrice(refCand, 10, 0, 0)
	refPrefix := e.SlugPrefixBitmap("Bench001-2").Count()

	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				cand := IntersectAND([]Bitset{
					UnionOR([]Bitset{e.ModelBitmap("Model01"), e.ModelBitmap("Model02")}, words),
					e.BackdropBitmap("Backdrop01"), e.ListedBitmap(),
				}, words)
				top, _ := e.TopByPrice(cand, 10, 0, 0)
				if len(top) == 0 {
					t.Error("concurrent top-by-price returned no results")
					return
				}
				floors, _ := e.Floors(refCand, func(it Item) string { return it.Model },
					map[string]bool{"Model00": true, "Model01": true})
				if len(floors) == 0 {
					t.Error("concurrent floors returned nothing")
					return
				}
				_ = FacetCounts(e.CollectionBitmap(0), map[string]Bitset{"Model01": e.ModelBitmap("Model01")})
				if e.SlugPrefixBitmap("Bench001-2").Count() != refPrefix {
					t.Error("concurrent slug prefix count drifted")
					return
				}
				_ = top
			}
		}()
	}
	wg.Wait()
	// Engine state unchanged by reads: reference top still matches.
	gotTop, _ := e.TopByPrice(refCand, 10, 0, 0)
	if !reflect.DeepEqual(append([]uint32{}, gotTop...), append([]uint32{}, refTop...)) {
		t.Fatalf("top changed after concurrent reads: %v vs %v", gotTop, refTop)
	}
}
