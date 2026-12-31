package gateway

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
