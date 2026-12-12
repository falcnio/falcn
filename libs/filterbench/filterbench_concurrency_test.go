package filterbench

import (
	"math/rand"
	"reflect"
	"sync"
	"testing"
)

// Regression test for the reader-mutation race in the lazy price-order
// rebuild: mutations with rebuild=false leave the engine dirty, and the
// first TopByPrice/Floors calls used to rebuild priceOrder in place
// (priceOrder[:0] reuse + sort + priceDirty write) with no
// synchronization, so concurrent readers after a mutation batch raced
// on the slice header, its backing array, and the dirty flag. The fix
// synchronizes the rebuild and publishes a fresh slice; this test
// hammers exactly that path. It passes (without -race) by correctness
// of every result; under `go test -race` on Linux CI it is the race
// detector that proves the absence of the data race (-race is
// unavailable on Windows).
func TestConcurrentPriceWalksAfterDirtyMutation(t *testing.T) {
	e := buildRandomEngine(t, 31337, 600)
	words := (e.Len() + 63) / 64

	// Candidate built from accessor copies only: building it must not
	// itself trigger a price walk / lazy rebuild.
	cand := IntersectAND([]Bitset{e.CollectionBitmap(2), e.ListedBitmap()}, words)

	// Dirty the price order without rebuilding (batch + single-item APIs).
	rng := rand.New(rand.NewSource(5))
	var muts []Mutation
	for i := 0; i < 60; i++ {
		id := uint32(rng.Intn(e.Len()))
		muts = append(muts, Mutation{
			ID:            id,
			PriceUSDMicro: int64(rng.Intn(3000)) * 1000,
			HasPrice:      true,
			Listed:        rng.Float64() < 0.5,
			HasListed:     rng.Float64() < 0.5,
		})
	}
	if err := e.ApplyMutations(muts, false); err != nil {
		t.Fatal(err)
	}
	if !e.UpdatePrice(3, 424242) {
		t.Fatal("UpdatePrice failed")
	}
	if !e.SetListed(4, true) {
		t.Fatal("SetListed failed")
	}
	e.priceMu.RLock()
	dirtyBefore := e.priceDirty
	e.priceMu.RUnlock()
	if !dirtyBefore {
		t.Fatal("test setup: price order not dirty after lazy mutations; regression path not exercised")
	}

	// Expected results from the naive scan over mutated Items (no engine
	// price walk involved, so the engine is still dirty here).
	wantTop := bruteTopByPrice(e.Items, func(it Item) bool { return it.Collection == 2 }, 10, 0, 0)
	wanted := map[string]bool{"Model00": true, "Model01": true, "Model02": true}
	wantFloors := bruteFloors(e.Items, 2, wanted)

	const readers = 16
	const iters = 100
	start := make(chan struct{})
	var wg sync.WaitGroup
	for w := 0; w < readers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := 0; i < iters; i++ {
				top, _ := e.TopByPrice(cand, 10, 0, 0)
				if !reflect.DeepEqual(append([]uint32{}, top...), append([]uint32{}, wantTop...)) {
					t.Errorf("concurrent TopByPrice after dirty mutation:\n got %v\nwant %v", top, wantTop)
					return
				}
				floors, _ := e.Floors(cand, func(it Item) string { return it.Model }, wanted)
				if !reflect.DeepEqual(floors, wantFloors) {
					t.Errorf("concurrent Floors after dirty mutation:\n got %v\nwant %v", floors, wantFloors)
					return
				}
			}
		}()
	}
	// Concurrent explicit rebuilds publish fresh snapshots while the
	// readers above walk theirs. Rebuilds only read the (now stable)
	// price/listed columns during this phase, so this is race-free by
	// design; mutations writing those columns still must not overlap.
	for w := 0; w < 2; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := 0; i < 20; i++ {
				e.RebuildPriceOrder()
			}
		}()
	}
	close(start)
	wg.Wait()

	e.priceMu.RLock()
	dirtyAfter := e.priceDirty
	e.priceMu.RUnlock()
	if dirtyAfter {
		t.Fatal("price order still dirty after concurrent walks/rebuilds")
	}
	gotTop, _ := e.TopByPrice(cand, 10, 0, 0)
	if !reflect.DeepEqual(append([]uint32{}, gotTop...), append([]uint32{}, wantTop...)) {
		t.Fatalf("top after concurrent phase:\n got %v\nwant %v", gotTop, wantTop)
	}
}

// The bitmap/posting accessors must return copies: corrupting a returned
// value must not change engine storage (and therefore must not race or
// poison other readers).
func TestBitmapAccessorsReturnCopies(t *testing.T) {
	e := buildRandomEngine(t, 999, 200)

	corrupt := func(b Bitset) {
		for i := range b {
			b[i] = ^b[i]
		}
	}
	sameBitset := func(a, b Bitset) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}

	bitsetAccessors := map[string]func() Bitset{
		"collection": func() Bitset { return e.CollectionBitmap(1) },
		"model":      func() Bitset { return e.ModelBitmap("Model01") },
		"pattern":    func() Bitset { return e.PatternBitmap("Pattern01") },
		"backdrop":   func() Bitset { return e.BackdropBitmap("Backdrop01") },
		"market":     func() Bitset { return e.MarketBitmap("mrkt") },
		"listed":     func() Bitset { return e.ListedBitmap() },
	}
	for name, get := range bitsetAccessors {
		want := get()
		if len(want) == 0 {
			t.Fatalf("%s accessor returned empty bitset for a present value", name)
		}
		got := get()
		corrupt(got)
		if after := get(); !sameBitset(after, want) {
			t.Errorf("%s accessor: corrupting returned copy changed engine storage", name)
		}
	}

	// Owner posting: find an owner that occurs, corrupt a copy, re-read.
	owner := ""
	for _, o := range propOwners {
		if len(e.OwnerPosting(o)) > 0 {
			owner = o
			break
		}
	}
	if owner == "" {
		t.Fatal("no owner with a non-empty posting in fixture")
	}
	wantPosting := e.OwnerPosting(owner)
	corrupted := e.OwnerPosting(owner)
	for i := range corrupted {
		corrupted[i] = ^uint32(0)
	}
	if after := e.OwnerPosting(owner); !reflect.DeepEqual(after, wantPosting) {
		t.Errorf("owner posting accessor: corrupting returned copy changed engine storage (%v vs %v)", after, wantPosting)
	}
}
