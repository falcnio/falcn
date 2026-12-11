package filterbench

import (
	"strings"
	"testing"
)

func fixture(t *testing.T) *Engine {
	t.Helper()
	data := strings.Join([]string{
		`{"id":"0","slug":"Bench000-1","collection":0,"num":1,"model":"Model01","pattern":"Pattern01","backdrop":"Backdrop01","price_usd_micro":500,"listed":true,"market":"mrkt","owner":"0:aaa"}`,
		`{"id":"1","slug":"Bench000-2","collection":0,"num":2,"model":"Model02","pattern":"Pattern01","backdrop":"Backdrop02","price_usd_micro":300,"listed":true,"market":"portals","owner":"0:bbb"}`,
		`{"id":"2","slug":"Bench000-3","collection":0,"num":3,"model":"Model01","pattern":"Pattern02","backdrop":"Backdrop01","price_usd_micro":0,"listed":false,"market":"none","owner":"0:aaa"}`,
		`{"id":"3","slug":"Bench001-1","collection":1,"num":1,"model":"Model01","pattern":"Pattern01","backdrop":"Backdrop01","price_usd_micro":100,"listed":true,"market":"mrkt","owner":"0:ccc"}`,
		`{"id":"4","slug":"Bench001-2","collection":1,"num":2,"model":"Model03","pattern":"Pattern03","backdrop":"Backdrop03","price_usd_micro":900,"listed":true,"market":"telegram","owner":"0:aaa"}`,
	}, "\n")
	engine, err := Load(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return engine
}

func TestCandidatesFacetsFloorsAndPrefix(t *testing.T) {
	e := fixture(t)
	if e.Len() != 5 {
		t.Fatalf("len=%d", e.Len())
	}
	// collection 0 AND model01, listed only.
	cand := IntersectAND([]Bitset{e.CollectionBitmap(0), e.ModelBitmap("Model01"), e.ListedBitmap()}, e.words)
	if cand.Count() != 1 || !cand.Has(0) {
		t.Fatalf("candidates count=%d has0=%v", cand.Count(), cand.Has(0))
	}
	// Disjunctive facet: within collection 0 (model filter excluded), count models.
	within := IntersectAND([]Bitset{e.CollectionBitmap(0)}, e.words)
	counts := FacetCounts(within, map[string]Bitset{"Model01": e.ModelBitmap("Model01"), "Model02": e.ModelBitmap("Model02"), "Model03": e.ModelBitmap("Model03")})
	if counts["Model01"] != 2 || counts["Model02"] != 1 || counts["Model03"] != 0 {
		t.Fatalf("facet counts=%v", counts)
	}
	// Floors for models among listed in collection 0: Model01=500, Model02=300.
	floors, scanned := e.Floors(candUniverse(e), func(it Item) string { return it.Model }, map[string]bool{"Model01": true, "Model02": true, "Model03": true})
	_ = scanned
	// Restrict by collection via candidate:
	floors, _ = e.Floors(within, func(it Item) string { return it.Model }, map[string]bool{"Model01": true, "Model02": true, "Model03": true})
	if floors["Model01"] != 500 || floors["Model02"] != 300 {
		t.Fatalf("floors=%v", floors)
	}
	if _, ok := floors["Model03"]; ok {
		t.Fatalf("unlisted/foreign model floor fabricated: %v", floors)
	}
	// Top by price within collection 1 listed: 100 then 900.
	top, _ := e.TopByPrice(e.CollectionBitmap(1), 2, 0, 0)
	if len(top) != 2 || top[0] != 3 || top[1] != 4 {
		t.Fatalf("top=%v", top)
	}
	// Owner posting.
	if got := e.OwnerPosting("0:aaa"); len(got) != 3 {
		t.Fatalf("owner posting len=%d", len(got))
	}
	// Slug prefix.
	prefix := e.SlugPrefixBitmap("Bench001-")
	if prefix.Count() != 2 {
		t.Fatalf("prefix count=%d", prefix.Count())
	}
}

func candUniverse(e *Engine) Bitset { return e.Universe() }

func TestLoadRejectsMalformed(t *testing.T) {
	if _, err := Load(strings.NewReader(`{"slug":""}`)); err == nil {
		t.Fatal("malformed item accepted")
	}
	if _, err := Load(strings.NewReader(``)); err == nil {
		t.Fatal("empty input accepted")
	}
}
