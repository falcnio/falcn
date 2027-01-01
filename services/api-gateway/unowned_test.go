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
