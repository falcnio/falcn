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
	s := New(Options{Items: fake})

	w := getItems(s, "/v1/collections/gift-5000000000000000001")
	if w.Code != 200 || w.Header().Get("Lochin-Index-Seq") != "42" {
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
	searchBody := `{"where":{"and":[{"model":{"in":["Alpha","Bravo"]}},{"listed":{"eq":true}}]},"facets":[{"field":"model","limit":10}],"sort":[{"field":"listing.price_usd","dir":"asc"}],"page":{"limit":10}}`
	searchReq := httptest.NewRequest(http.MethodPost, "/v1/items:search", strings.NewReader(searchBody))
	searchReq.Header.Set("Content-Type", "application/json")
	searchW := httptest.NewRecorder()
	s.ServeHTTP(searchW, searchReq)
	if searchW.Code != 200 || !strings.Contains(searchW.Body.String(), "FixtureBloom-1") {
		t.Fatalf("search: %d %s", searchW.Code, searchW.Body.String())
	}
	if fake.lastSearch.SortField != "price" || len(fake.lastSearch.Facets) != 1 {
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

	// No source connected: honest 503.
	plain := New(Options{})
	for _, path := range []string{"/v1/collections", "/v1/collections/x", "/v1/items", "/v1/items/X-1"} {
		if w := getItems(plain, path); w.Code != 503 {
			t.Fatalf("%s without source: %d %s", path, w.Code, w.Body.String())
		}
	}
}
