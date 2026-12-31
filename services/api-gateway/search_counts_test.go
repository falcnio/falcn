package gateway

import (
	"testing"

	"github.com/lib/pq"
)

func TestCountCacheDropsTotalsWhenProjectionMoves(t *testing.T) {
	var cache countCache
	cache.put("1", "a", 7)
	if total, ok := cache.get("1", "a"); !ok || total != 7 {
		t.Fatalf("same checkpoint: %d %v", total, ok)
	}
	if _, ok := cache.get("2", "a"); ok {
		t.Fatal("total survived a new checkpoint")
	}
	cache.put("2", "b", 1)
	if _, ok := cache.get("2", "a"); ok {
		t.Fatal("old total carried into the new checkpoint")
	}
}

func TestCountKeyUsesParameterValues(t *testing.T) {
	key := func(values ...string) string {
		k, err := countKey("q", []any{pq.Array(values)})
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	if key("a") != key("a") || key("a") == key("b") || key("a b") == key("a", "b") {
		t.Fatalf("keys: %q %q %q", key("a"), key("a b"), key("a", "b"))
	}
}

func TestCountFromJoinsOnlyReferencedTables(t *testing.T) {
	if got := countFrom("(i.gift_id = ANY($1))"); got != "FROM items i" {
		t.Fatal(got)
	}
	if got := countFrom("(pa.name = $1)"); got != "FROM items i JOIN attributes pa ON pa.attr_id=i.pattern_id" {
		t.Fatal(got)
	}
}

func TestListingOnlyRejectsItemFilters(t *testing.T) {
	leaf := func(field, op, value string) *BoolNode {
		return &BoolNode{Op: "leaf", Leaf: &Leaf{Field: field, Op: op, Values: []string{value}}}
	}
	for name, c := range map[string]struct {
		node *BoolNode
		want bool
	}{
		"none":        {nil, true},
		"for sale":    {leaf("listed", "eq", "true"), true},
		"not listed":  {leaf("listed", "eq", "false"), false},
		"currency":    {&BoolNode{Op: "and", Nodes: []*BoolNode{leaf("listing.currency", "eq", "STARS")}}, true},
		"collection":  {leaf("collection", "eq", "x"), false},
		"model":       {&BoolNode{Op: "and", Nodes: []*BoolNode{leaf("model", "eq", "x")}}, false},
		"price range": {leaf("listing.price_native", "gte", "5"), false},
	} {
		if got := listingOnly(c.node); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
