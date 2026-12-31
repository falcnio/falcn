package gateway

import (
	"strings"
	"testing"
)

// The DESC price regression: ORDER BY price DESC, gift_id ASC, num ASC with
// the old single tuple comparison "(p,gift,num) < cursor" skipped every
// later row sharing the cursor price. The clause must compare the primary
// key with "<" but keep tiebreak keys with ">".
func TestBuildKeysetClauseDescPrimaryAscTiebreaks(t *testing.T) {
	got := buildKeysetClause([]keysetKey{
		{Expr: "best.p", Desc: true, Param: "$1::numeric"},
		{Expr: "i.gift_id", Param: "$2"},
		{Expr: "i.num", Param: "$3"},
	})
	want := "((best.p < $1::numeric) OR (best.p = $1::numeric AND i.gift_id > $2) OR (best.p = $1::numeric AND i.gift_id = $2 AND i.num > $3))"
	if got != want {
		t.Fatalf("desc clause:\n got %s\nwant %s", got, want)
	}
}

func TestBuildKeysetClauseAsc(t *testing.T) {
	got := buildKeysetClause([]keysetKey{
		{Expr: "best.p", Param: "$1::numeric"},
		{Expr: "i.gift_id", Param: "$2"},
		{Expr: "i.num", Param: "$3"},
	})
	want := "((best.p > $1::numeric) OR (best.p = $1::numeric AND i.gift_id > $2) OR (best.p = $1::numeric AND i.gift_id = $2 AND i.num > $3))"
	if got != want {
		t.Fatalf("asc clause:\n got %s\nwant %s", got, want)
	}
}

func TestBuildKeysetClauseNumDesc(t *testing.T) {
	got := buildKeysetClause([]keysetKey{
		{Expr: "i.num", Desc: true, Param: "$1"},
		{Expr: "i.gift_id", Param: "$2"},
	})
	want := "((i.num < $1) OR (i.num = $1 AND i.gift_id > $2))"
	if got != want {
		t.Fatalf("num desc clause:\n got %s\nwant %s", got, want)
	}
}

func TestSearchOrderDescPriceCursorKeepsAscTiebreaks(t *testing.T) {
	src := &DBItemSource{}
	params := []any{7} // currency placeholder $1 already bound by Search
	q := SearchQuery{
		SortField:    "price",
		SortDesc:     true,
		SortCurrency: "STARS",
		Cursor:       &SearchCursor{SortKey: "100", GiftID: 5000000000000000001, Num: 2},
	}
	order, cursor := src.searchOrder(q, "$1", "best.p", &params)
	if order != "best.p DESC, i.gift_id ASC, i.num ASC" {
		t.Fatalf("order: %s", order)
	}
	for _, fragment := range []string{"best.p < $2::numeric", "i.gift_id > $3", "i.num > $4"} {
		if !strings.Contains(cursor, fragment) {
			t.Fatalf("cursor missing %q: %s", fragment, cursor)
		}
	}
	if strings.Contains(cursor, "i.gift_id <") || strings.Contains(cursor, "i.num <") {
		t.Fatalf("tiebreak flipped to DESC comparison: %s", cursor)
	}
	// Params: currency (existing), sort key, gift id, num.
	if len(params) != 4 {
		t.Fatalf("params: %v", params)
	}
}

func TestSearchOrderAscPriceAndNumDescCursors(t *testing.T) {
	src := &DBItemSource{}
	params := []any{}
	order, cursor := src.searchOrder(SearchQuery{
		SortField: "price",
		Cursor:    &SearchCursor{SortKey: "100", GiftID: 9, Num: 3},
	}, "$8", "best.p", &params)
	if !strings.Contains(order, "best.p ASC") || !strings.Contains(cursor, "best.p > $1::numeric") {
		t.Fatalf("asc price: order=%q cursor=%q", order, cursor)
	}

	params = []any{}
	order, cursor = src.searchOrder(SearchQuery{
		SortField: "num",
		SortDesc:  true,
		Cursor:    &SearchCursor{GiftID: 9, Num: 3},
	}, "", "best.p", &params)
	if !strings.Contains(order, "i.num DESC") || !strings.Contains(cursor, "i.num < $1") || !strings.Contains(cursor, "i.gift_id > $2") {
		t.Fatalf("num desc: order=%q cursor=%q", order, cursor)
	}
}

func TestSearchOrderPriceWalkBreaksTiesOnListings(t *testing.T) {
	src := &DBItemSource{}
	params := []any{}
	order, cursor := src.searchOrder(SearchQuery{
		SortField: "price",
		SortDesc:  true,
		Cursor:    &SearchCursor{SortKey: "100", GiftID: 9, Num: 3},
	}, "$1", "best.price_native", &params)
	if order != "best.price_native DESC, best.gift_id ASC, best.num ASC" {
		t.Fatalf("order: %s", order)
	}
	if !strings.Contains(cursor, "best.gift_id > $2") || strings.Contains(cursor, "i.gift_id") {
		t.Fatalf("cursor: %s", cursor)
	}
}

func TestDeriveSortCurrency(t *testing.T) {
	leaf := func(op string, values ...string) *BoolNode {
		return &BoolNode{Op: "leaf", Leaf: &Leaf{Field: "listing.currency", Op: op, Values: values}}
	}
	cases := []struct {
		name string
		node *BoolNode
		want string
		ok   bool
	}{
		{"nil where", nil, "", false},
		{"eq", leaf("eq", "STARS"), "STARS", true},
		{"in single", leaf("in", "GRAM"), "GRAM", true},
		{"in both ambiguous", leaf("in", "STARS", "GRAM"), "", false},
		{"ne does not select", leaf("ne", "STARS"), "", false},
		{"and nested", &BoolNode{Op: "and", Nodes: []*BoolNode{{Op: "and", Nodes: []*BoolNode{leaf("eq", "STARS")}}}}, "STARS", true},
		{"or does not guarantee", &BoolNode{Op: "or", Nodes: []*BoolNode{leaf("eq", "STARS")}}, "", false},
		{"not does not guarantee", &BoolNode{Op: "not", Nodes: []*BoolNode{leaf("eq", "STARS")}}, "", false},
		{"conflicting leaves ambiguous", &BoolNode{Op: "and", Nodes: []*BoolNode{leaf("eq", "STARS"), leaf("eq", "GRAM")}}, "", false},
		{"usd leaf ambiguous", leaf("eq", "USD"), "", false},
		{"ton alias", leaf("eq", "TON"), "GRAM", true},
	}
	for _, tc := range cases {
		got, ok := deriveSortCurrency(tc.node)
		if ok != tc.ok || got != tc.want {
			t.Fatalf("%s: got (%q,%v) want (%q,%v)", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

// Regression for MEDIUM-6: the market predicate must be its own EXISTS
// clause, not nested inside the listed predicate where listed=NULL made
// the whole clause true.
func TestItemsListQueryMarketAppliesStandalone(t *testing.T) {
	if !strings.Contains(itemsListQuery, "($9::int[] IS NULL OR EXISTS (") {
		t.Fatalf("market clause not standalone:\n%s", itemsListQuery)
	}
	if !strings.Contains(itemsListQuery, "($8::boolean IS NULL OR (($8) = EXISTS (") {
		t.Fatalf("listed clause missing:\n%s", itemsListQuery)
	}
	if strings.Contains(itemsListQuery, "AND ($9::int[] IS NULL OR l.market") {
		t.Fatalf("market still coupled to listed EXISTS:\n%s", itemsListQuery)
	}
}

func TestResolvePriceCurrency(t *testing.T) {
	// USD is a valid sort basis (projected price_usd_micro) with no native
	// currency ID.
	currency, id, err := resolvePriceCurrency(SearchQuery{SortCurrency: "USD"})
	if err != nil || currency != "USD" || id != 0 {
		t.Fatalf("usd resolve: %q %d %v, want USD/0/nil", currency, id, err)
	}
	currency, id, err = resolvePriceCurrency(SearchQuery{SortCurrency: "usd"})
	if err != nil || currency != "USD" || id != 0 {
		t.Fatalf("lowercase usd resolve: %q %d %v, want USD/0/nil", currency, id, err)
	}
	if _, _, err := resolvePriceCurrency(SearchQuery{SortCurrency: "EUR"}); err == nil {
		t.Fatal("unknown sort currency accepted")
	}
	if _, _, err := resolvePriceCurrency(SearchQuery{}); err == nil {
		t.Fatal("ambiguous price currency accepted")
	}
	currency, id, err = resolvePriceCurrency(SearchQuery{SortCurrency: "gram"})
	if err != nil || currency != "GRAM" || id != 2 {
		t.Fatalf("gram resolve: %q %d %v", currency, id, err)
	}
	currency, id, err = resolvePriceCurrency(SearchQuery{
		Where: &BoolNode{Op: "leaf", Leaf: &Leaf{Field: "listing.currency", Op: "eq", Values: []string{"STARS"}}},
	})
	if err != nil || currency != "STARS" || id != 1 {
		t.Fatalf("derived resolve: %q %d %v", currency, id, err)
	}
}
