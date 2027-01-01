package gateway

import (
	"context"
	"strings"
	"testing"
)

func compiled(t *testing.T, body, exclude string) string {
	t.Helper()
	node, err := parseBoolNode([]byte(body), 0, &leafCount{})
	if err != nil {
		t.Fatal(err)
	}
	params := []any{}
	where, err := (&DBItemSource{}).compileWhere(context.Background(), nil, node, exclude, &params)
	if err != nil {
		t.Fatal(err)
	}
	return where
}

// A facet must list the alternatives to its own filter, even when that filter
// is the only clause and so arrives without a surrounding AND.
func TestFacetExcludesItsOnlyFilter(t *testing.T) {
	if got := compiled(t, `{"model":{"eq":"Gold"}}`, "model"); got != "TRUE" {
		t.Fatalf("lone filter kept in its own facet: %s", got)
	}
	if got := compiled(t, `{"model":{"eq":"Gold"}}`, "pattern"); got != "(ma.name = $1)" {
		t.Fatalf("other facet lost the filter: %s", got)
	}
}

func TestMarketAndCurrencyDescribeOneListing(t *testing.T) {
	body := `{"and":[{"market":{"eq":"getgems"}},{"listing.currency":{"eq":"STARS"}}]}`
	want := "((EXISTS (SELECT 1 FROM listings l WHERE l.item_id=i.item_id AND l.status=1 AND l.market IN (3) AND (l.currency=1))))"
	if got := compiled(t, body, ""); got != want {
		t.Fatalf("pair:\n got %s\nwant %s", got, want)
	}
	// Each side alone still stands when a facet drops the other.
	if got := compiled(t, body, "market"); strings.Contains(got, "market") {
		t.Fatalf("market facet kept the market: %s", got)
	}
}

func TestGramIncludesSecondPrice(t *testing.T) {
	if got := compiled(t, `{"listing.currency":{"eq":"GRAM"}}`, ""); !strings.Contains(got, "OR l.currency_2=2") {
		t.Fatalf("gram: %s", got)
	}
	// A TON-only gift lists Stars second and cannot be bought with them.
	if got := compiled(t, `{"listing.currency":{"eq":"STARS"}}`, ""); strings.Contains(got, "currency_2") {
		t.Fatalf("stars: %s", got)
	}
	price, has := priceBasis("best", "GRAM", false)
	if !strings.Contains(price, "ELSE best.price_native_2") || !strings.Contains(has, "best.currency_2=2") {
		t.Fatalf("gram basis: %s / %s", price, has)
	}
	if price, _ := priceBasis("best", "STARS", false); price != "best.price_native" {
		t.Fatalf("stars basis: %s", price)
	}
}
