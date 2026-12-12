package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// --- fakes -----------------------------------------------------------------

type tsRecordedRequest struct {
	Method string
	Path   string
	Query  url.Values
	APIKey string
}

type tsFakeTypesense struct {
	t    *testing.T
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []tsRecordedRequest
	// respond, when set, fully controls the response; otherwise status/body
	// are served for every request.
	respond func(w http.ResponseWriter, r *http.Request)
	status  int
	body    string
	delay   time.Duration
}

func newTSFake(t *testing.T, status int, body string) *tsFakeTypesense {
	t.Helper()
	f := &tsFakeTypesense{t: t, status: status, body: body}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.reqs = append(f.reqs, tsRecordedRequest{
			Method: r.Method,
			Path:   r.URL.Path,
			Query:  r.URL.Query(),
			APIKey: r.Header.Get("X-TYPESENSE-API-KEY"),
		})
		f.mu.Unlock()
		if f.respond != nil {
			f.respond(w, r)
			return
		}
		if f.delay > 0 {
			time.Sleep(f.delay)
		}
		w.Header().Set("Content-Type", "application/json")
		if f.status != 0 {
			w.WriteHeader(f.status)
		}
		fmt.Fprint(w, f.body)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *tsFakeTypesense) url() string { return f.srv.URL }

func (f *tsFakeTypesense) requests() []tsRecordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]tsRecordedRequest{}, f.reqs...)
}

func (f *tsFakeTypesense) mainSearch() tsRecordedRequest {
	for _, r := range f.requests() {
		if r.Query.Get("facet_by") == "" && strings.HasSuffix(r.Path, "/documents/search") {
			return r
		}
	}
	return tsRecordedRequest{}
}

func tsHitsBody(found int, slugs ...string) string {
	hits := []any{}
	for _, slug := range slugs {
		hits = append(hits, map[string]any{"document": map[string]any{"id": slug, "slug": slug}})
	}
	body, _ := json.Marshal(map[string]any{"found": found, "hits": hits})
	return string(body)
}

type tsStubSource struct {
	ItemSource // underlying fake for delegated methods not overridden below
	readyErr   error

	collections   map[string]CollectionDetail // input id -> detail; absent => ErrNotFound
	collectionErr error

	batchItems map[string]ItemDetail
	batchErr   error
	batchCalls int
	batchSlug  []string
}

func newTSStub() *tsStubSource {
	return &tsStubSource{
		ItemSource: &fakeItemSource{},
		collections: map[string]CollectionDetail{
			"example-gift":             {ID: "gift-5000000000000000001", GiftID: "5000000000000000001"},
			"5000000000000000001":      {ID: "gift-5000000000000000001", GiftID: "5000000000000000001"},
			"gift-5000000000000000001": {ID: "gift-5000000000000000001", GiftID: "5000000000000000001"},
		},
		batchItems: map[string]ItemDetail{},
	}
}

func (s *tsStubSource) Ready(context.Context) error { return s.readyErr }

func (s *tsStubSource) Collection(_ context.Context, id string) (CollectionDetail, error) {
	if s.collectionErr != nil {
		return CollectionDetail{}, s.collectionErr
	}
	if detail, ok := s.collections[id]; ok {
		return detail, nil
	}
	return CollectionDetail{}, ErrNotFound
}

func (s *tsStubSource) BatchGet(_ context.Context, slugs []string) (BatchGetResult, error) {
	s.batchCalls++
	s.batchSlug = append([]string{}, slugs...)
	if s.batchErr != nil {
		return BatchGetResult{}, s.batchErr
	}
	// Entries deliberately in reverse request order: the adapter must map
	// hits in hit order, not entry order.
	result := BatchGetResult{Requested: len(slugs), Entries: []BatchGetEntry{}}
	for i := len(slugs) - 1; i >= 0; i-- {
		slug := slugs[i]
		if item, ok := s.batchItems[slug]; ok {
			copied := item
			result.Found++
			result.Entries = append(result.Entries, BatchGetEntry{Slug: slug, Item: &copied})
		} else {
			result.Entries = append(result.Entries, BatchGetEntry{Slug: slug})
		}
	}
	return result, nil
}

func tsDetail(id uint32, slug string, giftID string, num uint32, model, pattern, backdrop string) ItemDetail {
	return ItemDetail{
		Slug: slug, ID: id, Num: num,
		Collection: CollectionDetail{ID: "gift-" + giftID, GiftID: giftID},
		Attributes: ItemAttributes{
			Model:    AttributeDetail{Name: model},
			Pattern:  AttributeDetail{Name: pattern},
			Backdrop: AttributeDetail{Name: backdrop},
		},
	}
}

func newTSAdapterForTest(t *testing.T, baseURL string, wrapped ItemSource) *TypesenseItemSource {
	t.Helper()
	src, err := NewTypesenseItemSource(wrapped, TypesenseConfig{
		BaseURL: baseURL, APIKey: "test-key", Collection: "items",
	})
	if err != nil {
		t.Fatalf("NewTypesenseItemSource: %v", err)
	}
	return src
}

func tsLeaf(field, op string, values ...string) *BoolNode {
	return &BoolNode{Op: "leaf", Leaf: &Leaf{Field: field, Op: op, Values: values}}
}

func tsAnd(nodes ...*BoolNode) *BoolNode { return &BoolNode{Op: "and", Nodes: nodes} }

func tsOr(nodes ...*BoolNode) *BoolNode { return &BoolNode{Op: "or", Nodes: nodes} }

// --- client config -----------------------------------------------------------

func TestTypesenseClientConfigValidation(t *testing.T) {
	valid := TypesenseConfig{BaseURL: "http://127.0.0.1:8108", APIKey: "k"}
	cases := []struct {
		name    string
		mutate  func(*TypesenseConfig)
		wantErr bool
	}{
		{"valid", func(c *TypesenseConfig) {}, false},
		{"https with path prefix", func(c *TypesenseConfig) { c.BaseURL = "https://ts.example:8108/prefix/" }, false},
		{"empty key", func(c *TypesenseConfig) { c.APIKey = "" }, true},
		{"blank key", func(c *TypesenseConfig) { c.APIKey = "  " }, true},
		{"no scheme", func(c *TypesenseConfig) { c.BaseURL = "127.0.0.1:8108" }, true},
		{"ftp scheme", func(c *TypesenseConfig) { c.BaseURL = "ftp://127.0.0.1:8108" }, true},
		{"userinfo rejected", func(c *TypesenseConfig) { c.BaseURL = "http://user:pass@127.0.0.1:8108" }, true},
		{"query rejected", func(c *TypesenseConfig) { c.BaseURL = "http://127.0.0.1:8108?x=1" }, true},
		{"no host", func(c *TypesenseConfig) { c.BaseURL = "http://" }, true},
		{"collection slash", func(c *TypesenseConfig) { c.Collection = "a/b" }, true},
		{"collection space", func(c *TypesenseConfig) { c.Collection = "a b" }, true},
	}
	for _, tc := range cases {
		cfg := valid
		tc.mutate(&cfg)
		client, err := NewTypesenseClient(cfg)
		if tc.wantErr && err == nil {
			t.Fatalf("%s: expected error, got client %+v", tc.name, client)
		}
		if !tc.wantErr && err != nil {
			t.Fatalf("%s: unexpected error %v", tc.name, err)
		}
	}
	client, err := NewTypesenseClient(valid)
	if err != nil {
		t.Fatal(err)
	}
	if client.collection != "items" {
		t.Fatalf("default collection = %q, want items", client.collection)
	}
	if client.timeout != typesenseDefaultTimeout {
		t.Fatalf("default timeout = %v, want %v", client.timeout, typesenseDefaultTimeout)
	}
	if _, err := NewTypesenseItemSource(nil, valid); err == nil {
		t.Fatal("nil wrapped source accepted")
	}
}

// --- translation + hydration -------------------------------------------------

func TestTypesenseSearchTranslationAndHydration(t *testing.T) {
	stub := newTSStub()
	stub.batchItems["FixtureBloom-1"] = tsDetail(7, "FixtureBloom-1", "5000000000000000001", 1, "Alpha", "Orbit", "Charcoal")
	stub.batchItems["FixtureBloom-2"] = tsDetail(8, "FixtureBloom-2", "5000000000000000001", 2, "Bravo", "Orbit", "Charcoal")
	fake := newTSFake(t, 200, "")
	fake.respond = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("facet_by") == "model" {
			body, _ := json.Marshal(map[string]any{
				"found": 5, "hits": []any{},
				"facet_counts": []any{map[string]any{
					"field_name": "model",
					"counts": []any{
						map[string]any{"value": "Alpha", "count": 3},
						map[string]any{"value": "Bravo", "count": 2},
					},
				}},
			})
			fmt.Fprint(w, string(body))
			return
		}
		fmt.Fprint(w, tsHitsBody(2, "FixtureBloom-2", "FixtureBloom-1"))
	}
	src := newTSAdapterForTest(t, fake.url(), stub)
	result, err := src.Search(context.Background(), SearchQuery{
		Where: tsAnd(
			tsLeaf("collection", "in", "example-gift"),
			tsLeaf("model", "in", "Alpha", "Bravo"),
			tsLeaf("listed", "eq", "true"),
			tsLeaf("num", "between", "1", "5000"),
		),
		Facets:    []FacetRequest{{Field: "model", Limit: 10}},
		SortField: "num",
		Limit:     10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	main := fake.mainSearch()
	if main.Path != "/collections/items/documents/search" || main.Method != http.MethodGet {
		t.Fatalf("main request = %s %s", main.Method, main.Path)
	}
	if main.APIKey != "test-key" {
		t.Fatal("API key header missing/incorrect on request")
	}
	if main.Query.Get("q") != "*" || main.Query.Get("query_by") != "slug" {
		t.Fatalf("q/query_by = %q/%q", main.Query.Get("q"), main.Query.Get("query_by"))
	}
	wantFilter := "collection:=5000000000000000001 && model:[Alpha,Bravo] && listed:=true && num:>=1 && num:<=5000"
	if got := main.Query.Get("filter_by"); got != wantFilter {
		t.Fatalf("filter_by:\n got %q\nwant %q", got, wantFilter)
	}
	if got := main.Query.Get("sort_by"); got != "num:asc,collection:asc" {
		t.Fatalf("sort_by = %q", got)
	}
	if got := main.Query.Get("per_page"); got != "10" {
		t.Fatalf("per_page = %q", got)
	}
	if result.Total != 2 || len(result.Items) != 2 {
		t.Fatalf("result = %+v", result)
	}
	// Hit order preserved (2 before 1) even though BatchGet returned reverse.
	if result.Items[0].Slug != "FixtureBloom-2" || result.Items[1].Slug != "FixtureBloom-1" {
		t.Fatalf("item order = %+v", result.Items)
	}
	first := result.Items[1]
	if first.ID != 7 || first.Num != 1 || first.GiftID != "5000000000000000001" || first.Model != "Alpha" || first.Pattern != "Orbit" || first.Backdrop != "Charcoal" {
		t.Fatalf("hydrated summary = %+v", first)
	}
	if result.NextCursor != nil {
		t.Fatalf("NextCursor = %q, want nil (no keyset equivalence)", *result.NextCursor)
	}
	if stub.batchCalls != 1 || strings.Join(stub.batchSlug, ",") != "FixtureBloom-2,FixtureBloom-1" {
		t.Fatalf("BatchGet calls=%d slugs=%v", stub.batchCalls, stub.batchSlug)
	}
	// Facet: disjunctive (model leaf excluded), per_page=0 facet browse shape.
	var facetReq *tsRecordedRequest
	for i, r := range fake.requests() {
		if r.Query.Get("facet_by") == "model" {
			facetReq = &fake.requests()[i]
		}
	}
	if facetReq == nil {
		t.Fatal("no facet request recorded")
	}
	wantFacetFilter := "collection:=5000000000000000001 && listed:=true && num:>=1 && num:<=5000"
	if got := facetReq.Query.Get("filter_by"); got != wantFacetFilter {
		t.Fatalf("facet filter_by:\n got %q\nwant %q", got, wantFacetFilter)
	}
	if facetReq.Query.Get("per_page") != "0" || facetReq.Query.Get("max_facet_values") != "10" {
		t.Fatalf("facet per_page/max_facet_values = %q/%q", facetReq.Query.Get("per_page"), facetReq.Query.Get("max_facet_values"))
	}
	if len(result.Facets) != 1 || result.Facets[0].Field != "model" || len(result.Facets[0].Values) != 2 {
		t.Fatalf("facets = %+v", result.Facets)
	}
	values := result.Facets[0].Values
	if values[0].Value != "Alpha" || values[0].Count != 3 || values[1].Value != "Bravo" || values[1].Count != 2 {
		t.Fatalf("facet values = %+v", values)
	}
	for _, v := range values {
		if v.Floors == nil || len(v.Floors) != 0 {
			t.Fatalf("facet floors must be empty non-nil (documented), got %#v", v.Floors)
		}
	}
}

func TestTypesenseTranslationTable(t *testing.T) {
	cases := []struct {
		name       string
		query      SearchQuery
		wantFilter string // "" means filter_by must be absent
		wantSort   string
		wantErr    error // nil => success expected
	}{
		{
			name:     "nil where keeps default DB order",
			query:    SearchQuery{Limit: 50},
			wantSort: "collection:asc,num:asc",
		},
		{
			name:       "single string eq",
			query:      SearchQuery{Limit: 10, Where: tsLeaf("model", "eq", "Alpha")},
			wantFilter: "model:=Alpha",
			wantSort:   "collection:asc,num:asc",
		},
		{
			name:       "spaced string value backtick-quoted",
			query:      SearchQuery{Limit: 10, Where: tsLeaf("model", "eq", "Precious Peach")},
			wantFilter: "model:=`Precious Peach`",
			wantSort:   "collection:asc,num:asc",
		},
		{
			name:       "listed ne flips to opposite bool",
			query:      SearchQuery{Limit: 10, Where: tsLeaf("listed", "ne", "true")},
			wantFilter: "listed:=false",
			wantSort:   "collection:asc,num:asc",
		},
		{
			name:       "num gte and lte",
			query:      SearchQuery{Limit: 10, Where: tsAnd(tsLeaf("num", "gte", "100"), tsLeaf("num", "lte", "200"))},
			wantFilter: "num:>=100 && num:<=200",
			wantSort:   "collection:asc,num:asc",
		},
		{
			name:       "num in dedupes",
			query:      SearchQuery{Limit: 10, Where: tsLeaf("num", "in", "5", "5", "2")},
			wantFilter: "num:[5,2]",
			wantSort:   "collection:asc,num:asc",
		},
		{
			name:       "collection decimal resolves via wrapped source",
			query:      SearchQuery{Limit: 10, Where: tsLeaf("collection", "eq", "5000000000000000001")},
			wantFilter: "collection:=5000000000000000001",
			wantSort:   "collection:asc,num:asc",
		},
		{
			name:       "collection slug-prefix resolves via wrapped source",
			query:      SearchQuery{Limit: 10, Where: tsLeaf("collection", "eq", "example-gift")},
			wantFilter: "collection:=5000000000000000001",
			wantSort:   "collection:asc,num:asc",
		},
		{
			name:       "or of same-field eq leaves merges to in",
			query:      SearchQuery{Limit: 10, Where: tsOr(tsLeaf("model", "eq", "Alpha"), tsLeaf("model", "eq", "Bravo"))},
			wantFilter: "model:[Alpha,Bravo]",
			wantSort:   "collection:asc,num:asc",
		},
		{
			name:       "nested and under and flattens",
			query:      SearchQuery{Limit: 10, Where: tsAnd(tsLeaf("listed", "eq", "true"), tsAnd(tsLeaf("backdrop", "eq", "Charcoal")))},
			wantFilter: "listed:=true && backdrop:=Charcoal",
			wantSort:   "collection:asc,num:asc",
		},
		{
			name:     "num desc sort",
			query:    SearchQuery{Limit: 10, SortField: "num", SortDesc: true},
			wantSort: "num:desc,collection:asc",
		},
		{
			name:       "usd price desc sort adds non-negative filter",
			query:      SearchQuery{Limit: 10, SortField: "price", SortDesc: true, SortCurrency: "USD"},
			wantFilter: "price_usd_micro:>=0",
			wantSort:   "price_usd_micro:desc,collection:asc,num:asc",
		},
		// Rejections: same validation error kind as the DB path (400), and no
		// Typesense call may be made.
		{name: "or mixed fields", query: SearchQuery{Limit: 10, Where: tsOr(tsLeaf("model", "eq", "A"), tsLeaf("backdrop", "eq", "B"))}, wantErr: errSearchValidation},
		{name: "not node", query: SearchQuery{Limit: 10, Where: &BoolNode{Op: "not", Nodes: []*BoolNode{tsLeaf("model", "eq", "A")}}}, wantErr: errSearchValidation},
		{name: "string ne", query: SearchQuery{Limit: 10, Where: tsLeaf("model", "ne", "Alpha")}, wantErr: errSearchValidation},
		{name: "string not_in", query: SearchQuery{Limit: 10, Where: tsLeaf("backdrop", "not_in", "Charcoal")}, wantErr: errSearchValidation},
		{name: "num ne", query: SearchQuery{Limit: 10, Where: tsLeaf("num", "ne", "5")}, wantErr: errSearchValidation},
		{name: "exists op", query: SearchQuery{Limit: 10, Where: tsLeaf("model", "exists", "true")}, wantErr: errSearchValidation},
		{name: "market leaf (best-listing population mismatch)", query: SearchQuery{Limit: 10, Where: tsLeaf("market", "eq", "mrkt")}, wantErr: errSearchValidation},
		{name: "listing currency leaf (no evidenced field)", query: SearchQuery{Limit: 10, Where: tsLeaf("listing.currency", "eq", "STARS")}, wantErr: errSearchValidation},
		{name: "price_native leaf (no evidenced field)", query: SearchQuery{Limit: 10, Where: tsLeaf("listing.price_native", "gte", "100")}, wantErr: errSearchValidation},
		{name: "unknown field", query: SearchQuery{Limit: 10, Where: tsLeaf("rarity", "eq", "x")}, wantErr: errSearchValidation},
		{name: "empty string value", query: SearchQuery{Limit: 10, Where: tsLeaf("model", "eq", "")}, wantErr: errSearchValidation},
		{name: "filter-syntax value comma", query: SearchQuery{Limit: 10, Where: tsLeaf("model", "eq", "a,b")}, wantErr: errSearchValidation},
		{name: "filter-syntax value injection", query: SearchQuery{Limit: 10, Where: tsLeaf("model", "eq", "x && listed:=true")}, wantErr: errSearchValidation},
		{name: "native STARS price sort", query: SearchQuery{Limit: 10, SortField: "price", SortCurrency: "STARS"}, wantErr: errSearchValidation},
		{name: "native GRAM price sort", query: SearchQuery{Limit: 10, SortField: "price", SortCurrency: "GRAM"}, wantErr: errSearchValidation},
		{name: "price sort without basis", query: SearchQuery{Limit: 10, SortField: "price"}, wantErr: errSearchValidation},
		{name: "price sort derived native basis", query: SearchQuery{Limit: 10, SortField: "price", Where: tsLeaf("listing.currency", "eq", "STARS")}, wantErr: errSearchValidation},
		{name: "unknown sort field", query: SearchQuery{Limit: 10, SortField: "rarity"}, wantErr: errSearchValidation},
		{name: "cursor rejected (no keyset equivalence)", query: SearchQuery{Limit: 10, Cursor: &SearchCursor{GiftID: 9, Num: 3}}, wantErr: errSearchValidation},
		{name: "limit zero", query: SearchQuery{Limit: 0}, wantErr: errSearchValidation},
		{name: "limit too large", query: SearchQuery{Limit: 201}, wantErr: errSearchValidation},
		{name: "market facet rejected", query: SearchQuery{Limit: 10, Facets: []FacetRequest{{Field: "market", Limit: 10}}}, wantErr: errSearchValidation},
		{name: "facet limit zero", query: SearchQuery{Limit: 10, Facets: []FacetRequest{{Field: "model", Limit: 0}}}, wantErr: errSearchValidation},
		{name: "collection unknown is ErrNotFound", query: SearchQuery{Limit: 10, Where: tsLeaf("collection", "eq", "no-such-collection")}, wantErr: ErrNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newTSFake(t, 200, tsHitsBody(0))
			src := newTSAdapterForTest(t, fake.url(), newTSStub())
			result, err := src.Search(context.Background(), tc.query)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
				if n := len(fake.requests()); n != 0 {
					t.Fatalf("Typesense called %d times on rejection, want 0", n)
				}
				return
			}
			if err != nil {
				t.Fatalf("Search: %v", err)
			}
			main := fake.mainSearch()
			if got := main.Query.Get("filter_by"); got != tc.wantFilter {
				t.Fatalf("filter_by = %q, want %q", got, tc.wantFilter)
			}
			if got := main.Query.Get("sort_by"); got != tc.wantSort {
				t.Fatalf("sort_by = %q, want %q", got, tc.wantSort)
			}
			if result.Items == nil || result.Facets == nil || result.NextCursor != nil {
				t.Fatalf("result = %+v", result)
			}
		})
	}
}

func TestTypesenseHydrationSkipsStaleIndexDocuments(t *testing.T) {
	stub := newTSStub()
	stub.batchItems["A-1"] = tsDetail(1, "A-1", "5000000000000000001", 1, "Alpha", "Orbit", "Charcoal")
	stub.batchItems["B-2"] = tsDetail(2, "B-2", "5000000000000000001", 2, "Bravo", "Orbit", "Charcoal")
	fake := newTSFake(t, 200, tsHitsBody(3, "A-1", "Stale-9", "B-2"))
	src := newTSAdapterForTest(t, fake.url(), stub)
	result, err := src.Search(context.Background(), SearchQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 3 {
		t.Fatalf("Total = %d, want Typesense found=3", result.Total)
	}
	if len(result.Items) != 2 || result.Items[0].Slug != "A-1" || result.Items[1].Slug != "B-2" {
		t.Fatalf("Items = %+v, stale doc must be skipped in hit order", result.Items)
	}
}

func TestTypesenseCollectionFacetResolution(t *testing.T) {
	stub := newTSStub()
	stub.collections["5000000000000000001"] = CollectionDetail{ID: "example-gift", GiftID: "5000000000000000001"}
	fake := newTSFake(t, 200, "")
	fake.respond = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("facet_by") == "collection" {
			body, _ := json.Marshal(map[string]any{
				"found": 4, "hits": []any{},
				"facet_counts": []any{map[string]any{
					"field_name": "collection",
					"counts": []any{
						map[string]any{"value": 5000000000000000001, "count": 3},
						map[string]any{"value": 999, "count": 1},
					},
				}},
			})
			fmt.Fprint(w, string(body))
			return
		}
		fmt.Fprint(w, tsHitsBody(0))
	}
	src := newTSAdapterForTest(t, fake.url(), stub)
	result, err := src.Search(context.Background(), SearchQuery{
		Limit: 10, Facets: []FacetRequest{{Field: "collection", Limit: 10}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Facets) != 1 || len(result.Facets[0].Values) != 2 {
		t.Fatalf("facets = %+v", result.Facets)
	}
	values := result.Facets[0].Values
	if values[0].Value != "example-gift" || values[0].Count != 3 {
		t.Fatalf("resolved collection facet = %+v", values[0])
	}
	if values[1].Value != "gift-999" {
		t.Fatalf("unresolved collection facet fallback = %+v, want gift-999", values[1])
	}
}

func TestTypesenseFacetExclusionKeepsMergedORAndOmitsPriceClause(t *testing.T) {
	// DB facet candidate sets exclude only direct AND leaves on the facet
	// field (a merged OR clause stays), and do not apply the price-sort
	// population exclusion. The adapter mirrors both.
	fake := newTSFake(t, 200, "")
	fake.respond = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("facet_by") != "" {
			fmt.Fprint(w, `{"found":0,"hits":[],"facet_counts":[]}`)
			return
		}
		fmt.Fprint(w, tsHitsBody(0))
	}
	src := newTSAdapterForTest(t, fake.url(), newTSStub())
	_, err := src.Search(context.Background(), SearchQuery{
		Limit:        10,
		Where:        tsAnd(tsOr(tsLeaf("model", "eq", "Alpha"), tsLeaf("model", "eq", "Bravo")), tsLeaf("listed", "eq", "true")),
		Facets:       []FacetRequest{{Field: "model", Limit: 5}},
		SortField:    "price",
		SortCurrency: "USD",
	})
	if err != nil {
		t.Fatal(err)
	}
	wantMain := "model:[Alpha,Bravo] && listed:=true && price_usd_micro:>=0"
	if got := fake.mainSearch().Query.Get("filter_by"); got != wantMain {
		t.Fatalf("main filter_by = %q, want %q", got, wantMain)
	}
	var facetReq *tsRecordedRequest
	for _, r := range fake.requests() {
		if r.Query.Get("facet_by") == "model" {
			rec := r
			facetReq = &rec
		}
	}
	if facetReq == nil {
		t.Fatal("no facet request recorded")
	}
	wantFacet := "model:[Alpha,Bravo] && listed:=true"
	if got := facetReq.Query.Get("filter_by"); got != wantFacet {
		t.Fatalf("facet filter_by = %q, want %q (merged OR retained, price clause omitted)", got, wantFacet)
	}
}

// --- error kinds -------------------------------------------------------------

func TestTypesenseErrorKinds(t *testing.T) {
	search := func(src *TypesenseItemSource) error {
		_, err := src.Search(context.Background(), SearchQuery{Limit: 10})
		return err
	}
	assertKind := func(t *testing.T, err error, kind TypesenseErrorKind, status int) {
		t.Helper()
		var tsErr *TypesenseError
		if !errors.As(err, &tsErr) {
			t.Fatalf("err = %v (%T), want *TypesenseError kind %q", err, err, kind)
		}
		if tsErr.Kind != kind || tsErr.StatusCode != status {
			t.Fatalf("kind/status = %q/%d, want %q/%d", tsErr.Kind, tsErr.StatusCode, kind, status)
		}
		if strings.Contains(err.Error(), "test-key") {
			t.Fatalf("error leaks API key: %v", err)
		}
	}

	t.Run("429", func(t *testing.T) {
		fake := newTSFake(t, 429, `{"message":"rate limited"}`)
		assertKind(t, search(newTSAdapterForTest(t, fake.url(), newTSStub())), TypesenseErrHTTPStatus, 429)
	})
	t.Run("500", func(t *testing.T) {
		fake := newTSFake(t, 500, `{"message":"boom"}`)
		assertKind(t, search(newTSAdapterForTest(t, fake.url(), newTSStub())), TypesenseErrHTTPStatus, 500)
	})
	t.Run("timeout", func(t *testing.T) {
		fake := newTSFake(t, 200, tsHitsBody(0))
		fake.delay = 400 * time.Millisecond
		src, err := NewTypesenseItemSource(newTSStub(), TypesenseConfig{
			BaseURL: fake.url(), APIKey: "test-key", Collection: "items", Timeout: 50 * time.Millisecond,
		})
		if err != nil {
			t.Fatal(err)
		}
		assertKind(t, search(src), TypesenseErrTimeout, 0)
	})
	t.Run("decode invalid json", func(t *testing.T) {
		fake := newTSFake(t, 200, "not json")
		assertKind(t, search(newTSAdapterForTest(t, fake.url(), newTSStub())), TypesenseErrDecode, 0)
	})
	t.Run("decode missing found", func(t *testing.T) {
		fake := newTSFake(t, 200, `{"hits":[]}`)
		assertKind(t, search(newTSAdapterForTest(t, fake.url(), newTSStub())), TypesenseErrDecode, 0)
	})
	t.Run("decode hit missing slug", func(t *testing.T) {
		fake := newTSFake(t, 200, `{"found":1,"hits":[{"document":{"id":"1"}}]}`)
		assertKind(t, search(newTSAdapterForTest(t, fake.url(), newTSStub())), TypesenseErrDecode, 0)
	})
	t.Run("unavailable closed server", func(t *testing.T) {
		fake := newTSFake(t, 200, tsHitsBody(0))
		deadURL := fake.url()
		fake.srv.Close()
		assertKind(t, search(newTSAdapterForTest(t, deadURL, newTSStub())), TypesenseErrUnavailable, 0)
	})
	t.Run("redirect not followed", func(t *testing.T) {
		fake := newTSFake(t, 302, "")
		fake.respond = func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(http.StatusFound)
		}
		assertKind(t, search(newTSAdapterForTest(t, fake.url(), newTSStub())), TypesenseErrHTTPStatus, 302)
		if n := len(fake.requests()); n != 1 {
			t.Fatalf("requests = %d, redirect must not be followed", n)
		}
	})
}

// --- delegation + Ready ------------------------------------------------------

func TestTypesenseItemSourceDelegationAndReady(t *testing.T) {
	ctx := context.Background()
	fake := newTSFake(t, 200, `{"name":"items","num_documents":3}`)
	stub := newTSStub()
	src := newTSAdapterForTest(t, fake.url(), stub)

	if err := src.Ready(ctx); err != nil {
		t.Fatalf("Ready with both backends up: %v", err)
	}
	if item, err := src.Item(ctx, "FixtureBloom-1"); err != nil || item.Slug != "FixtureBloom-1" {
		t.Fatalf("Item delegation: %+v %v", item, err)
	}
	if page, err := src.Items(ctx, ItemQuery{Limit: 1}); err != nil || len(page.Items) != 1 {
		t.Fatalf("Items delegation: %+v %v", page, err)
	}
	if seq, err := src.IndexSeq(ctx); err != nil || seq != 42 {
		t.Fatalf("IndexSeq delegation: %d %v", seq, err)
	}
	if page, err := src.Collections(ctx, nil, 10); err != nil || len(page.Collections) != 1 {
		t.Fatalf("Collections delegation: %+v %v", page, err)
	}
	if attrs, err := src.CollectionAttributes(ctx, "gift-5000000000000000001", "model"); err != nil || len(attrs.Attributes) != 1 {
		t.Fatalf("CollectionAttributes delegation: %+v %v", attrs, err)
	}
	if history, err := src.History(ctx, "FixtureBloom-1", 0, 10); err != nil || len(history.Events) != 1 {
		t.Fatalf("History delegation: %+v %v", history, err)
	}
	if detail, err := src.Collection(ctx, "example-gift"); err != nil || detail.GiftID != "5000000000000000001" {
		t.Fatalf("Collection delegation: %+v %v", detail, err)
	}
	if _, err := src.Collection(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Collection delegation ErrNotFound: %v", err)
	}

	// Wrapped-unready surfaces before any Typesense ping.
	sentinel := errors.New("wrapped down")
	stub.readyErr = sentinel
	if err := src.Ready(ctx); !errors.Is(err, sentinel) {
		t.Fatalf("Ready wrapped error = %v, want sentinel", err)
	}
	stub.readyErr = nil

	// Typesense down at ping time fails Ready (status features.search=false).
	down := newTSFake(t, 503, `{}`)
	srcDown := newTSAdapterForTest(t, down.url(), stub)
	var tsErr *TypesenseError
	if err := srcDown.Ready(ctx); !errors.As(err, &tsErr) || tsErr.Kind != TypesenseErrHTTPStatus || tsErr.StatusCode != 503 {
		t.Fatalf("Ready typesense error = %v", err)
	}
}

// --- handler-level semantics ---------------------------------------------------

func TestTypesenseSearchThroughHandler(t *testing.T) {
	stub := newTSStub()
	stub.batchItems["FixtureBloom-1"] = tsDetail(7, "FixtureBloom-1", "5000000000000000001", 1, "Alpha", "Orbit", "Charcoal")
	fake := newTSFake(t, 200, tsHitsBody(1, "FixtureBloom-1"))
	src := newTSAdapterForTest(t, fake.url(), stub)
	server := New(Options{Items: src, AllowInsecureNoAuth: true})

	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/v1/items:search", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		server.ServeHTTP(w, req)
		return w
	}
	w := post(`{"where":{"model":{"eq":"Alpha"}},"sort":[{"field":"listing.price.usd","dir":"asc"}],"page":{"limit":10}}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "FixtureBloom-1") || !strings.Contains(w.Body.String(), `"total":1`) {
		t.Fatalf("search via handler: %d %s", w.Code, w.Body.String())
	}
	if got := fake.mainSearch().Query.Get("sort_by"); got != "price_usd_micro:asc,collection:asc,num:asc" {
		t.Fatalf("handler USD sort_by = %q", got)
	}
	// Unsupported construct keeps the existing 400 semantics.
	if w := post(`{"where":{"model":{"ne":"Alpha"}}}`); w.Code != 400 || !strings.Contains(w.Body.String(), "VALIDATION_FAILED") {
		t.Fatalf("unsupported via handler: %d %s", w.Code, w.Body.String())
	}
	// A DB-format keyset cursor is honestly rejected, not offset-translated.
	cursor := encodeSearchCursor("", 5000000000000000001, 1)
	if w := post(fmt.Sprintf(`{"page":{"limit":10,"cursor":%q}}`, cursor)); w.Code != 400 {
		t.Fatalf("cursor via handler: %d %s", w.Code, w.Body.String())
	}
	// Typesense unavailable keeps the existing 503 semantics.
	dead := newTSFake(t, 200, tsHitsBody(0))
	deadURL := dead.url()
	dead.srv.Close()
	serverDown := New(Options{Items: newTSAdapterForTest(t, deadURL, newTSStub()), AllowInsecureNoAuth: true})
	req := httptest.NewRequest(http.MethodPost, "/v1/items:search", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	serverDown.ServeHTTP(w, req)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "SOURCE_UNAVAILABLE") {
		t.Fatalf("down via handler: %d %s", w.Code, w.Body.String())
	}
}
