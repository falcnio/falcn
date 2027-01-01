package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fragmentFixtureRow(name, class, label, bid string) string {
	value := `<div class="table-cell-value tm-value">Unknown</div>`
	if bid != "" {
		value = `<div class="table-cell-value tm-value icon-before icon-ton">` + bid + `</div>`
	}
	return `<tr class="tm-row-selectable` + class + `" data-username="@` + name + `"><td><div class="table-cell-value tm-value">@` + name + `</div></td><td>` + value +
		`</td><td><div class="table-cell-value tm-value tm-status-x">` + label + `</div></td></tr>`
}

func TestParseFragmentSearchKeepsOnlyNamesThatAreNotNFTs(t *testing.T) {
	page := "<h2>Search Results</h2><table>" +
		fragmentFixtureRow("Freename", "", "Available", "1,000,000") +
		fragmentFixtureRow("heldname", "", "Taken", "") +
		fragmentFixtureRow("oddname9", " js-auction-unavail", "Unavailable", "") +
		fragmentFixtureRow("lotname", "", "On auction", "11") +
		fragmentFixtureRow("salename", "", "For sale", "333") + "</table>"
	names, err := parseFragmentSearch(page)
	if err != nil || len(names) != 3 {
		t.Fatalf("names=%+v err=%v", names, err)
	}
	if names[0].Username != "freename" || names[0].Status != "available" || names[0].MinimumBid.Decimal() != "1000000.000000000" {
		t.Fatalf("available: %+v", names[0])
	}
	if names[1].Status != "taken" || names[1].MinimumBid != nil || names[2].Status != "unavailable" {
		t.Fatalf("held: %+v %+v", names[1], names[2])
	}
	if empty, err := parseFragmentSearch("<h2>Search Results</h2>"); err != nil || len(empty) != 0 {
		t.Fatalf("empty results: %v %v", empty, err)
	}
	for _, changed := range []string{"<html>maintenance</html>", `Search Results<tr class="tm-row-selectable"><td>new layout</td></tr>`} {
		if _, err := parseFragmentSearch(changed); err == nil {
			t.Fatalf("a changed layout read as results: %q", changed)
		}
	}
}

func TestFragmentSearchCachesAndLimits(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("query") == "moved" {
			http.Redirect(w, r, "https://example.invalid/", http.StatusFound)
			return
		}
		w.Write([]byte("Search Results" + fragmentFixtureRow(r.URL.Query().Get("query"), "", "Available", "228")))
	}))
	defer server.Close()
	search := NewFragmentSearch()
	search.base = server.URL + "/"
	now := time.Now()
	for i := 0; i < 2; i++ {
		if result, err := search.search(context.Background(), "freename", now); err != nil || len(result.Results) != 1 {
			t.Fatalf("result=%+v err=%v", result, err)
		}
	}
	if calls != 1 {
		t.Fatalf("a repeated search was fetched again: %d calls", calls)
	}
	if _, err := search.search(context.Background(), "moved", now); err == nil {
		t.Fatal("followed a redirect")
	}
	var last error
	for i := 0; i < fragmentPerMinute; i++ {
		_, last = search.search(context.Background(), "name"+string(rune('a'+i)), now)
	}
	if !errors.Is(last, errLookupBusy) {
		t.Fatalf("no limit: %v", last)
	}
}

func TestParseFragmentRowsReadsEveryState(t *testing.T) {
	timed := func(name, label, price, at string) string {
		return fragmentFixtureRow(name, "", label, price+`<time datetime="`+at+`">`)
	}
	page := "Search Results<table>" +
		timed("lotname", "On auction", "11", "2027-01-07T15:47:32+00:00") +
		timed("salename", "For sale", "4,000", "2027-01-02T10:08:54+00:00") +
		timed("soldname", "Sold", "7.010473778", "2023-02-18T01:20:15+00:00") +
		fragmentFixtureRow("heldname", "", "Taken", "") +
		`<tr class="tm-row-selectable"><td><a class="js-load-more">Show more</a></td></tr></table>`
	names, err := parseFragmentRows(page, "Search Results")
	if err != nil || len(names) != 4 {
		t.Fatalf("names=%+v err=%v", names, err)
	}
	if names[0].Status != "auction" || names[0].Price.Decimal() != "11.000000000" || names[0].EndsAt == nil || names[0].SoldAt != nil {
		t.Fatalf("auction: %+v", names[0])
	}
	if names[1].Status != "for_sale" || names[1].Price.Decimal() != "4000.000000000" || names[1].EndsAt == nil {
		t.Fatalf("for sale: %+v", names[1])
	}
	if names[2].Status != "sold" || names[2].Price.Decimal() != "7.010473778" || names[2].SoldAt == nil || names[2].EndsAt != nil {
		t.Fatalf("sold: %+v", names[2])
	}
	if names[3].Status != "taken" || names[3].Price != nil {
		t.Fatalf("taken: %+v", names[3])
	}
}

func TestParseFragmentRowsReadsTheAuctionTable(t *testing.T) {
	page := `<th>Username</th><th>Minimum bid</th><th>Auction ends in</th><tr class="tm-row-selectable"><td><div class="table-cell-value tm-value">@Lotname</div>` +
		`<div class="table-cell-status-thin">Resale</div></td><td><div class="table-cell-value tm-value icon-before icon-ton">199</div>` +
		`<time datetime="2027-01-01T05:23:54+00:00">soon</time></td></tr>`
	names, err := parseFragmentRows(page, ">Username</th>")
	if err != nil || len(names) != 1 {
		t.Fatalf("names=%+v err=%v", names, err)
	}
	if got := names[0]; got.Username != "lotname" || got.Status != "auction" || !got.Resale || got.EndsAt == nil || got.Price.Decimal() != "199.000000000" {
		t.Fatalf("auction row: %+v", got)
	}
}

func TestMarketUsernamesValidatesAndFilters(t *testing.T) {
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RawQuery)
		w.Write([]byte("Search Results <th>Username</th>" + fragmentFixtureRow("lotname", "", "On auction", "11") + fragmentFixtureRow("heldname", "", "Taken", "")))
	}))
	defer server.Close()
	search := NewFragmentSearch()
	search.base = server.URL + "/"
	gateway := New(Options{Fragment: search, APIKeys: []string{"test-key-0123456789abcdef0123456789"}})
	call := func(query string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/v1/usernames:search?"+query, nil)
		r.Header.Set("X-API-Key", "test-key-0123456789abcdef0123456789")
		w := httptest.NewRecorder()
		gateway.ServeHTTP(w, r)
		return w
	}
	for _, bad := range []string{"", "status=taken", "status=owned&q=lotname", "q=ab"} {
		if w := call(bad); w.Code != 400 {
			t.Fatalf("%q: %d %s", bad, w.Code, w.Body)
		}
	}
	all := call("q=LotName")
	if all.Code != 200 || !strings.Contains(all.Body.String(), `"status":"auction"`) || !strings.Contains(all.Body.String(), `"status":"taken"`) {
		t.Fatalf("all states: %d %s", all.Code, all.Body)
	}
	if w := call("q=lotname&status=taken"); w.Code != 200 || strings.Contains(w.Body.String(), `"status":"auction"`) {
		t.Fatalf("filtered: %d %s", w.Code, w.Body)
	}
	if w := call("q=lotname"); w.Code != 200 || !strings.Contains(w.Body.String(), `"status":"auction"`) {
		t.Fatalf("filtering changed the cached page: %s", w.Body)
	}
	call("status=sold")
	call("status=for_sale")
	want := []string{"query=lotname", "filter=sold&sort=ending", "filter=sale"}
	if strings.Join(asked, " ") != strings.Join(want, " ") {
		t.Fatalf("asked %v", asked)
	}
}

const walletFixture = "EQDx-3VRDlJ_q1MUaqvudwoXrW9ymdHEUWHtFm-2r0iu_cm6"

func usernamePageFixture() string {
	wallet := func(inner string) string {
		return `<a href="https://gram.org/address/` + walletFixture + `" class="tm-wallet" target="_blank">` + inner + `</a>`
	}
	row := func(price, at, who string) string {
		return `<tr><td><div class="table-cell-value tm-value icon-before icon-ton">` + price + `</div></td><td><time datetime="` + at + `">x</time></td><td>` + who + `</td></tr>`
	}
	return `<span class="subdomain">lotname</span><span class="tm-section-header-status tm-status-avail">On auction</span>` +
		`<div class="tm-section-box tm-section-bid-info"><table><thead><tr><th style="x">Highest Bid</th><th>Bid Step</th><th>Minimum Bid</th></tr></thead><tbody>` +
		`<td><div class="icon-ton">10</div></td><td><div class="icon-ton">1</div></td><td><div class="icon-ton">11</div></td></tbody></table></div>` +
		`<time class="tm-countdown-timer" datetime="2027-01-07T15:47:32+00:00">soon</time>` +
		`<h3 class="tm-section-header-text">Bid History</h3><table><thead><tr><th>Price</th></tr></thead><tfoot><tr><td colspan="3"><a class="js-load-more-orders">Show more</a></td></tr></tfoot><tbody>` +
		row("10", "2026-12-31T15:47:32+00:00", wallet(`<span class="head">UQDx</span><span class="tail">cm6</span>`)) +
		row("7.010473778", "2026-12-30T10:00:00+00:00", wallet(`<span class="short">dope.ton</span>`)) + `</tbody></table>` +
		`<h3 class="tm-section-header-text">Ownership History</h3><table><tbody><tr><td><div class="tm-value">Transferred</div></td><td><time datetime="2026-12-03T14:49:32+00:00">x</time></td><td>` +
		wallet(`<span class="short">someone.t.me</span>`) + `</td></tr></tbody></table>`
}

func TestParseFragmentUsername(t *testing.T) {
	page, err := parseFragmentPage(usernamePageFixture(), "username", "lotname")
	if err != nil {
		t.Fatal(err)
	}
	if page.Status != "auction" || page.HighestBid.Decimal() != "10.000000000" || page.BidStep.Decimal() != "1.000000000" || page.MinimumBid.Decimal() != "11.000000000" || page.EndsAt == nil {
		t.Fatalf("summary: %+v", page)
	}
	if len(page.Bids) != 2 || !page.MoreBids || page.Bids[0].Wallet.Address != walletFixture || page.Bids[0].Wallet.Name != "" || page.Bids[1].Wallet.Name != "dope.ton" || page.Bids[1].Price.Decimal() != "7.010473778" {
		t.Fatalf("bids: %+v", page.Bids)
	}
	if len(page.Ownership) != 1 || !page.Ownership[0].Transferred || page.Ownership[0].Price != nil || page.MoreOwnership || len(page.Offers) != 0 {
		t.Fatalf("ownership: %+v", page.Ownership)
	}
	broken := strings.Replace(usernamePageFixture(), "<time datetime", "<span data-at", -1)
	for name, changed := range map[string]string{"othername": usernamePageFixture(), "lotname": broken} {
		if _, err := parseFragmentPage(changed, "username", name); err == nil {
			t.Fatalf("%s: a wrong or changed page was read", name)
		}
	}
}

func TestUsernameFragmentRoute(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/username/lotname" {
			http.Redirect(w, r, "/?query=missing", http.StatusFound)
			return
		}
		w.Write([]byte(usernamePageFixture()))
	}))
	defer server.Close()
	search := NewFragmentSearch()
	search.base = server.URL + "/"
	gateway := New(Options{Fragment: search, APIKeys: []string{"test-key-0123456789abcdef0123456789"}})
	for name, want := range map[string]int{"LotName": 200, "missing": 404, "ab": 400} {
		r := httptest.NewRequest(http.MethodGet, "/v1/usernames/"+name+"/fragment", nil)
		r.Header.Set("X-API-Key", "test-key-0123456789abcdef0123456789")
		w := httptest.NewRecorder()
		gateway.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

// memoryStore keeps just enough to follow what the reader does with a store.
type memoryStore struct {
	names []MarketName
	pages map[string]FragmentPage
	gifts map[string]FragmentGift
	due   []string
	tried []string
}

func (m *memoryStore) SaveGift(_ context.Context, gift FragmentGift) error {
	m.gifts[gift.Slug] = gift
	return nil
}
func (m *memoryStore) Gift(_ context.Context, slug string) (FragmentGift, error) {
	gift, ok := m.gifts[slug]
	if !ok {
		return FragmentGift{}, ErrNotFound
	}
	return gift, nil
}

func (m *memoryStore) SaveNames(_ context.Context, _ string, names []MarketName, _ time.Time) error {
	m.names = append(m.names, names...)
	return nil
}
func (m *memoryStore) SavePage(_ context.Context, page FragmentPage) error {
	_, value := page.name()
	if old, ok := m.pages[value]; ok {
		page.Bids = append(page.Bids, old.Bids...)
	}
	m.pages[value] = page
	return nil
}
func (m *memoryStore) Page(_ context.Context, _, name string) (FragmentPage, error) {
	page, ok := m.pages[name]
	if !ok {
		return FragmentPage{}, ErrNotFound
	}
	return page, nil
}
func (m *memoryStore) Stored(context.Context, string, string, string, int) ([]StoredName, error) {
	return []StoredName{{Username: "first", Status: "sold"}, {Username: "second", Status: "sold"}}, nil
}
func (m *memoryStore) NextDue(context.Context, time.Time) (string, string, error) {
	if len(m.due) == 0 {
		return "", "", ErrNotFound
	}
	return "username", m.due[0], nil
}
func (m *memoryStore) Tried(_ context.Context, _, name string, _ time.Time) error {
	m.tried = append(m.tried, name)
	return nil
}

func TestFragmentReadsAreStoredAndOutliveFragment(t *testing.T) {
	down := false
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+"?"+r.URL.RawQuery)
		switch {
		case down:
			w.WriteHeader(500)
		case r.URL.Path == "/username/lotname":
			w.Write([]byte(usernamePageFixture()))
		default:
			w.Write([]byte("<th>Username</th>" + fragmentFixtureRow("lotname", "", "On auction", "11")))
		}
	}))
	defer server.Close()
	store := &memoryStore{pages: map[string]FragmentPage{}, due: []string{"lotname"}}
	search := NewFragmentSearch()
	search.base, search.Store = server.URL+"/", store
	ctx, now := context.Background(), time.Now()

	// The first step reads the auction list, a later one the page due.
	if err := search.collectStep(ctx, 0, now); err != nil || len(store.names) != 1 {
		t.Fatalf("list step: %v %+v", err, store.names)
	}
	if err := search.collectStep(ctx, 1, now); err != nil || len(store.pages["lotname"].Bids) != 2 || len(store.tried) != 1 {
		t.Fatalf("page step: %v %+v", err, store)
	}
	// A later read adds to what is held rather than replacing it.
	if page, err := search.page(ctx, "username", "lotname", now.Add(2*time.Minute)); err != nil || len(page.Bids) != 4 {
		t.Fatalf("history: %v %d", err, len(page.Bids))
	}
	down = true
	page, err := search.page(ctx, "username", "lotname", now.Add(4*time.Minute))
	if err == nil || !page.Stored || len(page.Bids) != 4 {
		t.Fatalf("stored answer: %v %+v", err, page)
	}
	if want := "/?filter=auction&sort=ending"; asked[0] != want {
		t.Fatalf("asked %v", asked)
	}

	gateway := New(Options{Fragment: search, APIKeys: []string{"test-key-0123456789abcdef0123456789"}})
	call := func(target string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		r.Header.Set("X-API-Key", "test-key-0123456789abcdef0123456789")
		w := httptest.NewRecorder()
		gateway.ServeHTTP(w, r)
		return w
	}
	if w := call("/v1/usernames:stored?status=sold&limit=1"); w.Code != 200 || !strings.Contains(w.Body.String(), `"next":"first"`) || strings.Contains(w.Body.String(), "second") {
		t.Fatalf("stored list: %d %s", w.Code, w.Body)
	}
}

func numberRow(number, label, price string) string {
	status := ""
	if label != "" {
		status = `<div class="table-cell-value tm-value tm-status-x">` + label + `</div>`
	}
	return `<tr class="tm-row-selectable"><td><a href="/number/` + number + `"><div class="table-cell-value tm-value">+888 0000</div></a></td><td><div class="icon-ton">` + price + `</div></td><td>` + status + `</td></tr>`
}

func TestNumbersSearchListsAndPages(t *testing.T) {
	var asked []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path+"?"+r.URL.RawQuery)
		if r.URL.Path == "/number/88801920168" {
			w.Write([]byte(`<span class="tm-section-header-domain">+888 0192 0168</span><span class="tm-section-header-status tm-status-avail">On auction</span>`))
			return
		}
		w.Write([]byte("Search Results <th>Collectible Number</th>" + numberRow("88801920168", "For sale", "4,640")))
	}))
	defer server.Close()
	store := &memoryStore{pages: map[string]FragmentPage{}}
	search := NewFragmentSearch()
	search.base, search.Store = server.URL+"/", store
	gateway := New(Options{Fragment: search, APIKeys: []string{"test-key-0123456789abcdef0123456789"}})
	call := func(target string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, target, nil)
		r.Header.Set("X-API-Key", "test-key-0123456789abcdef0123456789")
		w := httptest.NewRecorder()
		gateway.ServeHTTP(w, r)
		return w
	}
	for _, bad := range []string{"", "?status=taken", "?q=12", "?q=5327", "?q=abcd&status=sold"} {
		if w := call("/v1/numbers:search" + bad); w.Code != 400 {
			t.Fatalf("%q: %d %s", bad, w.Code, w.Body)
		}
	}
	whole := call("/v1/numbers:search?q=%2B888+0192+0168")
	if whole.Code != 200 || !strings.Contains(whole.Body.String(), `"number":"88801920168"`) || strings.Contains(whole.Body.String(), "username") {
		t.Fatalf("whole number: %d %s", whole.Code, whole.Body)
	}
	call("/v1/numbers:search?q=5327&status=for_sale")
	call("/v1/numbers:search?status=auction")
	want := []string{"/numbers?query=88801920168", "/numbers?filter=sale&query=5327", "/numbers?filter=auction&sort=ending"}
	if strings.Join(asked, " ") != strings.Join(want, " ") {
		t.Fatalf("asked %v", asked)
	}
	page := call("/v1/numbers/88801920168/fragment")
	if page.Code != 200 || !strings.Contains(page.Body.String(), `"number":"88801920168"`) || store.pages["88801920168"].Status != "auction" {
		t.Fatalf("page: %d %s", page.Code, page.Body)
	}
	if _, err := parseFragmentPage(`<span class="tm-section-header-domain">+888 1111 2222</span><span class="tm-section-header-status tm-status-avail">Sold</span>`, "number", "88801920168"); err == nil {
		t.Fatal("another number's page was read")
	}
}
