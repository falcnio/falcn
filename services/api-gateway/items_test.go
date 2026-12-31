package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeItemSource struct {
	lastQuery  ItemQuery
	lastSearch SearchQuery
}

func (f *fakeItemSource) CollectionAttributes(_ context.Context, id string, _ string) (CollectionAttributes, error) {
	if id != "gift-5000000000000000001" {
		return CollectionAttributes{}, ErrNotFound
	}
	return CollectionAttributes{CollectionID: id, Attributes: []AttributeStat{{Kind: "model", Name: "Alpha", ItemCount: 1, ListedCount: 0, Floors: []ListingFloor{}}}}, nil
}

func (f *fakeItemSource) BatchGet(ctx context.Context, slugs []string) (BatchGetResult, error) {
	result := BatchGetResult{Requested: len(slugs), Entries: []BatchGetEntry{}}
	for _, slug := range slugs {
		item, err := f.Item(ctx, slug)
		if err != nil {
			result.Entries = append(result.Entries, BatchGetEntry{Slug: slug})
			continue
		}
		result.Found++
		copied := item
		result.Entries = append(result.Entries, BatchGetEntry{Slug: slug, Item: &copied})
	}
	return result, nil
}

func (f *fakeItemSource) History(_ context.Context, slug string, _ uint64, _ int) (HistoryPage, error) {
	if slug != "FixtureBloom-1" {
		return HistoryPage{}, ErrNotFound
	}
	return HistoryPage{Slug: slug, Events: []HistoryEvent{{Seq: 9, EventType: "item.minted"}}}, nil
}

func (f *fakeItemSource) Search(_ context.Context, q SearchQuery) (SearchResult, error) {
	f.lastSearch = q
	return SearchResult{
		Items:  []ItemSummary{{Slug: "FixtureBloom-1", ID: 7, Num: 1, GiftID: "5000000000000000001", Model: "Alpha", Pattern: "Orbit", Backdrop: "Charcoal"}},
		Total:  1,
		Facets: []FacetResult{{Field: "model", Values: []FacetValue{{Value: "Alpha", Count: 1}}}},
	}, nil
}

func (f *fakeItemSource) Ready(context.Context) error { return nil }
func (f *fakeItemSource) IndexSeq(context.Context) (uint64, error) {
	return 42, nil
}
func (f *fakeItemSource) Collection(_ context.Context, id string) (CollectionDetail, error) {
	if id != "gift-5000000000000000001" {
		return CollectionDetail{}, ErrNotFound
	}
	issued := uint32(2861)
	return CollectionDetail{ID: "gift-5000000000000000001", GiftID: "5000000000000000001", Issued: &issued}, nil
}
func (f *fakeItemSource) Collections(context.Context, *int64, int) (CollectionPage, error) {
	c, _ := f.Collection(context.Background(), "gift-5000000000000000001")
	return CollectionPage{Collections: []CollectionDetail{c}}, nil
}
func (f *fakeItemSource) Item(_ context.Context, slug string) (ItemDetail, error) {
	if slug != "FixtureBloom-1" {
		return ItemDetail{}, ErrNotFound
	}
	return ItemDetail{AssetType: "gift", Slug: slug, ID: 7, Num: 1, State: "in_telegram"}, nil
}
func (f *fakeItemSource) Items(_ context.Context, q ItemQuery) (ItemPage, error) {
	f.lastQuery = q
	return ItemPage{Items: []ItemSummary{{Slug: "FixtureBloom-1", ID: 7, Num: 1, GiftID: "5000000000000000001", Model: "Alpha", Pattern: "Orbit", Backdrop: "Charcoal"}}}, nil
}

func getItems(s http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func TestItemsHandlersWithFakeSource(t *testing.T) {
	fake := &fakeItemSource{}
	s := New(Options{Items: fake, AllowInsecureNoAuth: true})

	w := getItems(s, "/v1/collections/gift-5000000000000000001")
	if w.Code != 200 || w.Header().Get("Falcn-Index-Seq") != "42" {
		t.Fatalf("collection: %d %s", w.Code, w.Body.String())
	}
	if w := getItems(s, "/v1/collections/nope"); w.Code != 404 || !strings.Contains(w.Body.String(), "COLLECTION_NOT_FOUND") {
		t.Fatalf("missing collection: %d %s", w.Code, w.Body.String())
	}
	w = getItems(s, "/v1/items/FixtureBloom-1")
	var item ItemDetail
	if err := json.Unmarshal(w.Body.Bytes(), &item); err != nil || w.Code != 200 || item.Slug != "FixtureBloom-1" || item.State != "in_telegram" {
		t.Fatalf("item: %d %s err=%v", w.Code, w.Body.String(), err)
	}
	if w := getItems(s, "/v1/items/fixturebloom-1"); w.Code != 404 {
		t.Fatalf("case-insensitive slug accepted: %d", w.Code)
	}
	if w := getItems(s, "/v1/items?model=Alpha,Bravo&backdrop=Charcoal&limit=10"); w.Code != 200 {
		t.Fatalf("items list: %d %s", w.Code, w.Body.String())
	}
	raw := "0:" + strings.Repeat("ab", 32)
	if w := getItems(s, "/v1/items?owner_wallet="+raw); w.Code != 200 || fake.lastQuery.OwnerWallet == nil || *fake.lastQuery.OwnerWallet != raw {
		t.Fatalf("owner filter: %d %+v", w.Code, fake.lastQuery)
	}
	for _, bad := range []string{"", "nope", raw + "0"} {
		if w := getItems(s, "/v1/items?owner_wallet="+bad); w.Code != 400 {
			t.Fatalf("owner_wallet=%q accepted: %d", bad, w.Code)
		}
	}
	// Listing filters are supported now that the projection exists;
	// unknown markets are still rejected.
	if w := getItems(s, "/v1/items?listed=true&market=mrkt,telegram"); w.Code != 200 {
		t.Fatalf("listed/market filter: %d %s", w.Code, w.Body.String())
	}
	if fake.lastQuery.Listed == nil || !*fake.lastQuery.Listed || len(fake.lastQuery.MarketIDs) != 2 {
		t.Fatalf("query not captured: %+v", fake.lastQuery)
	}
	if w := getItems(s, "/v1/items?market=unknown-venue"); w.Code != 400 {
		t.Fatalf("unknown market accepted: %d %s", w.Code, w.Body.String())
	}
	if w := getItems(s, "/v1/items?listed=yes"); w.Code != 400 {
		t.Fatalf("non-boolean listed accepted: %d", w.Code)
	}
	// Unsupported params are rejected, never silently ignored.
	if w := getItems(s, "/v1/items?sort=price"); w.Code != 400 {
		t.Fatalf("unsupported param accepted: %d %s", w.Code, w.Body.String())
	}
	if w := getItems(s, "/v1/items?limit=999"); w.Code != 400 {
		t.Fatalf("oversized limit: %d", w.Code)
	}
	if w := getItems(s, "/v1/items?cursor=garbage"); w.Code != 400 {
		t.Fatalf("bad cursor: %d", w.Code)
	}
	if w := getItems(s, "/v1/items?model="); w.Code != 200 {
		// Empty value is treated as absent by URL parsing here; documented.
		t.Logf("empty model param status=%d", w.Code)
	}
	// Search DSL over the fake source.
	searchBody := `{"where":{"and":[{"model":{"in":["Alpha","Bravo"]}},{"listed":{"eq":true}}]},"facets":[{"field":"model","limit":10}],"sort":[{"field":"listing.price.stars","dir":"asc"}],"page":{"limit":10}}`
	searchReq := httptest.NewRequest(http.MethodPost, "/v1/items:search", strings.NewReader(searchBody))
	searchReq.Header.Set("Content-Type", "application/json")
	searchW := httptest.NewRecorder()
	s.ServeHTTP(searchW, searchReq)
	if searchW.Code != 200 || !strings.Contains(searchW.Body.String(), "FixtureBloom-1") {
		t.Fatalf("search: %d %s", searchW.Code, searchW.Body.String())
	}
	if fake.lastSearch.SortField != "price" || fake.lastSearch.SortCurrency != "STARS" || len(fake.lastSearch.Facets) != 1 {
		t.Fatalf("search query not captured: %+v", fake.lastSearch)
	}
	badReq := httptest.NewRequest(http.MethodPost, "/v1/items:search", strings.NewReader(`{"where":{"bogus":{"eq":"x"}}}`))
	badW := httptest.NewRecorder()
	s.ServeHTTP(badW, badReq)
	if badW.Code != 400 {
		t.Fatalf("bad search field: %d %s", badW.Code, badW.Body.String())
	}

	// Extra endpoints over the fake source.
	if w := getItems(s, "/v1/collections/gift-5000000000000000001/attributes?kind=model"); w.Code != 200 || !strings.Contains(w.Body.String(), "Alpha") {
		t.Fatalf("attributes: %d %s", w.Code, w.Body.String())
	}
	if w := getItems(s, "/v1/collections/gift-5000000000000000001/attributes?kind=bogus"); w.Code != 400 {
		t.Fatalf("bad kind: %d", w.Code)
	}
	batchReq := httptest.NewRequest(http.MethodPost, "/v1/items:batchGet", strings.NewReader(`{"slugs":["FixtureBloom-1","Nope-9"]}`))
	batchW := httptest.NewRecorder()
	s.ServeHTTP(batchW, batchReq)
	if batchW.Code != 200 || !strings.Contains(batchW.Body.String(), `"found":1`) {
		t.Fatalf("batchGet: %d %s", batchW.Code, batchW.Body.String())
	}
	if w := getItems(s, "/v1/items/FixtureBloom-1/history"); w.Code != 200 || !strings.Contains(w.Body.String(), "item.minted") {
		t.Fatalf("history: %d %s", w.Code, w.Body.String())
	}
	if w := getItems(s, "/v1/items/Nope-9/history"); w.Code != 404 {
		t.Fatalf("missing history item: %d", w.Code)
	}

	// Market filter applies standalone, without listed=true.
	if w := getItems(s, "/v1/items?market=mrkt"); w.Code != 200 {
		t.Fatalf("market-alone filter: %d %s", w.Code, w.Body.String())
	}
	if fake.lastQuery.Listed != nil || len(fake.lastQuery.MarketIDs) != 1 || fake.lastQuery.MarketIDs[0] != 4 {
		t.Fatalf("market-alone query not captured: %+v", fake.lastQuery)
	}

	// No source connected: honest 503.
	plain := New(Options{AllowInsecureNoAuth: true})
	for _, path := range []string{"/v1/collections", "/v1/collections/x", "/v1/items", "/v1/items/X-1"} {
		if w := getItems(plain, path); w.Code != 503 {
			t.Fatalf("%s without source: %d %s", path, w.Code, w.Body.String())
		}
	}
}

func TestSearchPriceSortRequiresSingleCurrencyBasis(t *testing.T) {
	fake := &fakeItemSource{}
	s := New(Options{Items: fake, AllowInsecureNoAuth: true})
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/items:search", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		return w
	}
	cases := []struct {
		name       string
		body       string
		wantStatus int
		wantCurr   string
	}{
		{"usd field selects USD basis", `{"sort":[{"field":"listing.price_usd","dir":"asc"}]}`, 200, "USD"},
		{"usd dotted field selects USD basis", `{"sort":[{"field":"listing.price.usd","dir":"desc"}]}`, 200, "USD"},
		{"usd sort currency selects USD basis", `{"sort":[{"field":"price","dir":"asc","currency":"USD"}]}`, 200, "USD"},
		{"usd field with USD currency", `{"sort":[{"field":"listing.price.usd","dir":"asc","currency":"USD"}]}`, 200, "USD"},
		{"usd field conflicts with native currency", `{"sort":[{"field":"listing.price.usd","dir":"asc","currency":"STARS"}]}`, 400, ""},
		{"native without currency rejected", `{"sort":[{"field":"listing.price_native","dir":"asc"}]}`, 400, ""},
		{"bare price without currency rejected", `{"sort":[{"field":"price","dir":"desc"}]}`, 400, ""},
		{"native with STARS currency", `{"sort":[{"field":"listing.price_native","dir":"asc","currency":"STARS"}]}`, 200, "STARS"},
		{"stars field selects STARS", `{"sort":[{"field":"listing.price.stars","dir":"asc"}]}`, 200, "STARS"},
		{"gram field selects GRAM", `{"sort":[{"field":"listing.price.gram","dir":"desc"}]}`, 200, "GRAM"},
		{"derived from single currency filter", `{"where":{"listing.currency":{"eq":"GRAM"}},"sort":[{"field":"price","dir":"asc"}]}`, 200, "GRAM"},
		{"derived from TON alias", `{"where":{"and":[{"listing.currency":{"eq":"TON"}},{"listed":{"eq":true}}]},"sort":[{"field":"price","dir":"asc"}]}`, 200, "GRAM"},
		{"ambiguous multi-currency filter rejected", `{"where":{"listing.currency":{"in":["STARS","GRAM"]}},"sort":[{"field":"price","dir":"asc"}]}`, 400, ""},
		{"currency under OR does not derive", `{"where":{"or":[{"listing.currency":{"eq":"STARS"}}]},"sort":[{"field":"price","dir":"asc"}]}`, 400, ""},
		{"conflicting field and currency rejected", `{"sort":[{"field":"listing.price.stars","dir":"asc","currency":"GRAM"}]}`, 400, ""},
		{"unknown currency rejected", `{"sort":[{"field":"price","dir":"asc","currency":"EUR"}]}`, 400, ""},
		{"currency on num sort rejected", `{"sort":[{"field":"num","dir":"asc","currency":"STARS"}]}`, 400, ""},
	}
	for _, tc := range cases {
		fake.lastSearch = SearchQuery{}
		w := post(tc.body)
		if w.Code != tc.wantStatus {
			t.Fatalf("%s: %d %s", tc.name, w.Code, w.Body.String())
		}
		if tc.wantStatus == 200 && fake.lastSearch.SortCurrency != tc.wantCurr {
			t.Fatalf("%s: currency %q want %q (query %+v)", tc.name, fake.lastSearch.SortCurrency, tc.wantCurr, fake.lastSearch)
		}
	}
}
