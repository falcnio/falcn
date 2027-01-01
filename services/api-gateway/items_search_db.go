package gateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/lib/pq"

	"github.com/falcnio/falcn/libs/money"
)

// resolvePriceCurrency returns the single currency basis and, for native
// bases, its projected listings.currency ID for a price sort. An explicit
// SortCurrency wins; otherwise a single listing.currency filter under AND
// clauses is derived. Anything else is a validation error rather than a
// cross-currency comparison. The USD basis has no native currency ID: it
// returns ("USD", 0, nil) and sorts by listings.price_usd_micro instead.
func resolvePriceCurrency(q SearchQuery) (string, int, error) {
	currency := q.SortCurrency
	if currency == "" {
		derived, ok := deriveSortCurrency(q.Where)
		if !ok {
			return "", 0, errSearchValidation
		}
		currency = derived
	} else {
		normalized, err := normalizePriceSortCurrency(currency)
		if err != nil {
			return "", 0, err
		}
		currency = normalized
	}
	if currency == "USD" {
		return "USD", 0, nil
	}
	id, ok := currencyIDByName(currency)
	if !ok {
		return "", 0, errSearchValidation
	}
	return currency, id, nil
}

// Search implements ItemSource over projected Postgres state. The boolean
// AST is compiled to parameterized SQL (request values are never interpolated).
// Facets are disjunctive for the root and direct AND leaves: a facet field's own leaf
// clauses are excluded from its candidate set. Checkpoint, total, page and
// facets all read from one repeatable-read transaction.
func (s *DBItemSource) Search(ctx context.Context, q SearchQuery) (SearchResult, error) {
	ctx, cancel := dbSearchCtx(ctx)
	defer cancel()

	priceSort := q.SortField == "price"
	currencyID := 0
	usdSort := false
	if priceSort {
		currency, id, err := resolvePriceCurrency(q)
		if err != nil {
			return SearchResult{}, err
		}
		currencyID = id
		usdSort = currency == "USD"
	}

	// One repeatable-read snapshot for checkpoint, total, page and facets
	// (the coverage_db.go pattern), so a single response cannot mix totals
	// from before a projection write with a page from after it, and the
	// Falcn-Index-Seq header describes the snapshot actually read.
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return SearchResult{}, err
	}
	defer tx.Rollback() //nolint:errcheck // read-only snapshot

	var indexSeq uint64
	var indexAt string
	err = tx.QueryRowContext(ctx, `
		SELECT last_seq, updated_at::text FROM projection_checkpoints
		WHERE projection='catalog-items' AND version=1 AND partition_key='all'`).Scan(&indexSeq, &indexAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return SearchResult{}, err
	}

	baseFrom := `FROM items i
		JOIN attributes ma ON ma.attr_id=i.model_id
		JOIN attributes pa ON pa.attr_id=i.pattern_id
		JOIN attributes ba ON ba.attr_id=i.backdrop_id
		JOIN collections c ON c.gift_id=i.gift_id`

	compile := func(node *BoolNode, exclude string) (string, []any, error) {
		params := []any{}
		where, err := s.compileWhere(ctx, tx, node, exclude, &params)
		return where, params, err
	}

	where, params, err := compile(q.Where, "")
	if err != nil {
		return SearchResult{}, err
	}

	// Total must use the same population as the page. A price-sorted page
	// excludes items with no listing in the sort basis among the listings the
	// search chose (market, currency), so the total applies the identical
	// EXISTS filter instead of counting every item matching the where clause.
	markets, currencies := chosenListing(q.Where)
	totalWhere := where
	if priceSort {
		_, has := priceBasis("lc", currencyName(currencyID), usdSort)
		totalWhere = "(" + where + ") AND EXISTS (SELECT 1 FROM listings lc WHERE lc.item_id=i.item_id AND lc.status=1 AND " + has + listingScope("lc", markets, currencies) + ")"
	}
	countQuery := `SELECT count(*) ` + countFrom(totalWhere) + ` WHERE ` + totalWhere
	key, err := countKey(countQuery, params)
	if err != nil {
		return SearchResult{}, err
	}
	checkpoint := fmt.Sprint(indexSeq, "@", indexAt)
	total, cached := s.counts.get(checkpoint, key)
	if !cached {
		if err := tx.QueryRowContext(ctx, countQuery, params...).Scan(&total); err != nil {
			return SearchResult{}, err
		}
		if indexAt != "" {
			s.counts.put(checkpoint, key, total)
		}
	}

	// A broad price sort reads listings in price order and stops at the page
	// limit. A narrow one prices its own matches first.
	priceColumn := "best.p"
	priceWalk := priceSort && total >= priceWalkMinTotal && listingOnly(q.Where)
	var bestPrice, bestHas string
	if priceSort {
		bestPrice, bestHas = priceBasis("best", currencyName(currencyID), usdSort)
		if priceWalk {
			priceColumn = bestPrice
		}
	}

	// Items page with sort-aware keyset cursor.
	order, cursorClause := s.searchOrder(q, priceColumn, &params)
	itemsWhere := where
	if cursorClause != "" {
		itemsWhere = where + " AND " + cursorClause
	}
	extraJoin := ""
	pageFrom := baseFrom
	if priceWalk {
		// best is each item's cheapest chosen listing in the sort basis.
		cheaperPrice, cheaperHas := priceBasis("cheaper", currencyName(currencyID), usdSort)
		pageFrom = `FROM listings best JOIN items i ON i.item_id=best.item_id` + strings.TrimPrefix(baseFrom, `FROM items i`)
		itemsWhere = "(" + itemsWhere + ") AND best.status=1 AND " + bestHas + listingScope("best", markets, currencies) +
			" AND NOT EXISTS (SELECT 1 FROM listings cheaper WHERE cheaper.item_id=best.item_id AND cheaper.status=1 AND " + cheaperHas + listingScope("cheaper", markets, currencies) +
			" AND (" + cheaperPrice + ",cheaper.listing_id) < (" + bestPrice + ",best.listing_id))"
		if q.Cursor != nil {
			// Redundant with the keyset clause, but lets the index seek.
			op := ">="
			if q.SortDesc {
				op = "<="
			}
			params = append(params, q.Cursor.SortKey)
			itemsWhere += " AND " + priceColumn + " " + op + " $" + strconv.Itoa(len(params)) + "::numeric"
		}
	} else if priceSort {
		// An item with no chosen listing in the basis has no price here, so
		// it leaves the page exactly as it leaves the total.
		extraJoin = ` LEFT JOIN LATERAL (SELECT min(` + bestPrice + `) AS p FROM listings best WHERE best.item_id=i.item_id AND best.status=1 AND ` + bestHas + listingScope("best", markets, currencies) + `) best ON true`
		itemsWhere = "(" + itemsWhere + ") AND best.p IS NOT NULL"
	}
	priceSelect := ""
	if priceSort {
		priceSelect = ", (" + priceColumn + ")::text"
	}
	page := SearchResult{Items: []ItemSummary{}, Total: total, Facets: []FacetResult{}}
	rows, err := tx.QueryContext(ctx,
		`SELECT i.item_id, i.gift_id, i.num, i.slug, ma.name, pa.name, ba.name`+priceSelect+` `+pageFrom+extraJoin+` WHERE `+itemsWhere+` ORDER BY `+order+` LIMIT $`+strconv.Itoa(len(params)+1),
		append(params, q.Limit+1)...)
	if err != nil {
		return SearchResult{}, err
	}
	defer rows.Close()
	var lastPrice string
	var lastGiftID int64
	var lastNum uint32
	count := 0
	for rows.Next() {
		var summary ItemSummary
		var itemID int32
		var giftID int64
		var num int32
		var priceText *string
		dest := []any{&itemID, &giftID, &num, &summary.Slug, &summary.Model, &summary.Pattern, &summary.Backdrop}
		if priceSort {
			dest = append(dest, &priceText)
		}
		if err := rows.Scan(dest...); err != nil {
			return SearchResult{}, err
		}
		count++
		if count > q.Limit {
			cursor := encodeSearchCursor(lastPrice, lastGiftID, lastNum)
			page.NextCursor = &cursor
			break
		}
		lastGiftID, lastNum = giftID, uint32(num)
		if priceSort && priceText != nil {
			lastPrice = *priceText
		}
		summary.ID, summary.Num, summary.GiftID = uint32(itemID), uint32(num), fmt.Sprint(giftID)
		page.Items = append(page.Items, summary)
	}
	if err := rows.Err(); err != nil {
		return SearchResult{}, err
	}
	rows.Close()

	if q.IncludeOffers && len(page.Items) > 0 {
		if err := s.attachOffers(ctx, tx, page.Items); err != nil {
			return SearchResult{}, err
		}
	}
	for _, facet := range q.Facets {
		result, err := s.facet(ctx, tx, baseFrom, facet, q, compile)
		if err != nil {
			return SearchResult{}, err
		}
		page.Facets = append(page.Facets, result)
	}
	page.indexSeq = &indexSeq
	return page, nil
}

// keysetKey is one ORDER BY key plus the cursor placeholder for its last
// seen value. Desc flips only that key's comparison; tiebreak keys keep
// their own direction (plan section 9.5: ties broken by item identity).
type keysetKey struct {
	Expr  string
	Desc  bool
	Param string
}

// buildKeysetClause renders "rows strictly after the cursor row" for a
// mixed-direction ordering as a disjunction over the first key that
// differs: (k1 <op1> $1) OR (k1 = $1 AND k2 <op2> $2) OR ..., where <opi>
// is ">" for ASC keys and "<" for DESC keys. Using one tuple comparison
// operator for every key (the old price/num cursor) contradicts ASC
// tiebreaks under a DESC primary key and skips rows whose primary key
// equals the cursor's but whose tiebreak sorts after it.
func buildKeysetClause(keys []keysetKey) string {
	terms := make([]string, 0, len(keys))
	for i, key := range keys {
		op := ">"
		if key.Desc {
			op = "<"
		}
		parts := make([]string, 0, i+1)
		for _, prev := range keys[:i] {
			parts = append(parts, prev.Expr+" = "+prev.Param)
		}
		parts = append(parts, key.Expr+" "+op+" "+key.Param)
		terms = append(terms, "("+strings.Join(parts, " AND ")+")")
	}
	return "(" + strings.Join(terms, " OR ") + ")"
}

func (s *DBItemSource) searchOrder(q SearchQuery, priceColumn string, params *[]any) (order string, cursor string) {
	add := func(v any) string {
		*params = append(*params, v)
		return "$" + strconv.Itoa(len(*params))
	}
	switch q.SortField {
	case "price":
		// A native price walk reads listings, which carry their item's key, so
		// the price index delivers the tie order too.
		gift, num := "i.gift_id", "i.num"
		if strings.Contains(priceColumn, "price_native") {
			gift, num = "best.gift_id", "best.num"
		}
		dir := "ASC"
		if q.SortDesc {
			dir = "DESC"
		}
		// NULL prices are filtered out, so the default NULL position suffices
		// and matches the price index in both directions.
		order = fmt.Sprintf("%s %s, %s ASC, %s ASC", priceColumn, dir, gift, num)
		if q.Cursor != nil {
			p := add(q.Cursor.SortKey) + "::numeric"
			g := add(q.Cursor.GiftID)
			n := add(q.Cursor.Num)
			cursor = buildKeysetClause([]keysetKey{
				{Expr: priceColumn, Desc: q.SortDesc, Param: p},
				{Expr: gift, Param: g},
				{Expr: num, Param: n},
			})
		}
		return order, cursor
	case "num":
		dir := "ASC"
		if q.SortDesc {
			dir = "DESC"
		}
		order = fmt.Sprintf("i.num %s, i.gift_id ASC, i.num ASC", dir)
		if q.Cursor != nil {
			n := add(q.Cursor.Num)
			g := add(q.Cursor.GiftID)
			// (num, gift_id) is unique per item; the trailing num ASC in
			// ORDER BY never distinguishes further rows.
			cursor = buildKeysetClause([]keysetKey{
				{Expr: "i.num", Desc: q.SortDesc, Param: n},
				{Expr: "i.gift_id", Param: g},
			})
		}
		return order, cursor
	default:
		order = "i.gift_id ASC, i.num ASC"
		if q.Cursor != nil {
			g := add(q.Cursor.GiftID)
			n := add(q.Cursor.Num)
			cursor = buildKeysetClause([]keysetKey{
				{Expr: "i.gift_id", Param: g},
				{Expr: "i.num", Param: n},
			})
		}
		return order, cursor
	}
}

// priceBasis names one listing's price in a sort basis and the condition for
// having one. A dual-currency listing carries its GRAM price second; Stars
// counts only as the main price, because a TON-only gift cannot be bought with
// Stars. The GRAM expression is the one migration 021 indexes.
func priceBasis(alias, currency string, usd bool) (price, has string) {
	switch {
	case usd:
		price = alias + ".price_usd_micro"
		return price, price + " IS NOT NULL"
	case currency == "GRAM":
		return "(CASE WHEN " + alias + ".currency=2 THEN " + alias + ".price_native ELSE " + alias + ".price_native_2 END)",
			"(" + alias + ".currency=2 OR " + alias + ".currency_2=2)"
	default:
		return alias + ".price_native", alias + ".currency=1"
	}
}

// chosenListing returns the market and currency leaves that describe the
// listing a search is about: one eq/in leaf of each, at the root or directly
// under a root AND.
func chosenListing(node *BoolNode) (market, currency *Leaf) {
	if node == nil {
		return nil, nil
	}
	children := []*BoolNode{node}
	if node.Op == "and" {
		children = node.Nodes
	}
	markets, currencies := 0, 0
	for _, child := range children {
		if child.Op != "leaf" || (child.Leaf.Op != "eq" && child.Leaf.Op != "in") {
			continue
		}
		switch child.Leaf.Field {
		case "market":
			market, markets = child.Leaf, markets+1
		case "listing.currency":
			currency, currencies = child.Leaf, currencies+1
		}
	}
	if markets != 1 {
		market = nil
	}
	if currencies != 1 {
		currency = nil
	}
	return market, currency
}

// listingScope narrows one listing row to the chosen market and currency. The
// IDs come from fixed tables, never from request text, and are written as
// literals so the count and page queries need no extra parameters.
func listingScope(alias string, market, currency *Leaf) string {
	scope := ""
	if market != nil {
		ids := []string{}
		for _, v := range market.Values {
			ids = append(ids, strconv.Itoa(marketIDsByName[v]))
		}
		if len(ids) == 0 {
			return " AND FALSE"
		}
		scope += " AND " + alias + ".market IN (" + strings.Join(ids, ",") + ")"
	}
	if currency != nil {
		matches := []string{}
		for _, v := range currency.Values {
			normalized, err := normalizeSortCurrency(v)
			if err != nil {
				return " AND FALSE"
			}
			id, _ := currencyIDByName(normalized)
			matches = append(matches, alias+".currency="+strconv.Itoa(id))
			if normalized == "GRAM" {
				matches = append(matches, alias+".currency_2=2")
			}
		}
		if len(matches) == 0 {
			return " AND FALSE"
		}
		scope += " AND (" + strings.Join(matches, " OR ") + ")"
	}
	return scope
}

// compileWhere renders the AST to a WHERE fragment. excludeField drops the
// root leaf or direct AND-leaf children for that field (disjunctive faceting,
// v0 scope). A market and a currency named together under one AND must be met
// by the same listing.
func (s *DBItemSource) compileWhere(ctx context.Context, q dbQuerier, node *BoolNode, excludeField string, params *[]any) (string, error) {
	if node == nil {
		return "TRUE", nil
	}
	add := func(v any) string {
		*params = append(*params, v)
		return "$" + strconv.Itoa(len(*params))
	}
	excluded := func(n *BoolNode) bool {
		return excludeField != "" && n.Op == "leaf" && n.Leaf.Field == excludeField
	}
	switch node.Op {
	case "and":
		children := []*BoolNode{}
		for _, child := range node.Nodes {
			if !excluded(child) {
				children = append(children, child)
			}
		}
		market, currency := chosenListing(&BoolNode{Op: "and", Nodes: children})
		paired := market != nil && currency != nil
		parts := []string{}
		for _, child := range children {
			if paired && child.Op == "leaf" && (child.Leaf == market || child.Leaf == currency) {
				continue
			}
			part, err := s.compileWhere(ctx, q, child, "", params)
			if err != nil {
				return "", err
			}
			parts = append(parts, part)
		}
		if paired {
			parts = append(parts, "(EXISTS (SELECT 1 FROM listings l WHERE l.item_id=i.item_id AND l.status=1"+listingScope("l", market, currency)+"))")
		}
		if len(parts) == 0 {
			return "TRUE", nil
		}
		return "(" + strings.Join(parts, " AND ") + ")", nil
	case "or":
		parts := []string{}
		for _, child := range node.Nodes {
			part, err := s.compileWhere(ctx, q, child, "", params)
			if err != nil {
				return "", err
			}
			parts = append(parts, part)
		}
		return "(" + strings.Join(parts, " OR ") + ")", nil
	case "not":
		part, err := s.compileWhere(ctx, q, node.Nodes[0], "", params)
		if err != nil {
			return "", err
		}
		return "(NOT " + part + ")", nil
	case "leaf":
		if excluded(node) {
			return "TRUE", nil
		}
		return s.compileLeaf(ctx, q, node.Leaf, add)
	}
	return "", errSearchValidation
}

func (s *DBItemSource) compileLeaf(ctx context.Context, q dbQuerier, leaf *Leaf, add func(any) string) (string, error) {
	parseInts := func() ([]int64, error) {
		out := make([]int64, 0, len(leaf.Values))
		for _, v := range leaf.Values {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil {
				return nil, errSearchValidation
			}
			out = append(out, n)
		}
		return out, nil
	}
	switch leaf.Field {
	case "collection":
		ids := []int64{}
		for _, v := range leaf.Values {
			detail, err := s.collectionByID(ctx, q, v)
			if errors.Is(err, ErrNotFound) {
				return "", ErrNotFound
			}
			if err != nil {
				return "", err
			}
			giftID, err := strconv.ParseInt(detail.GiftID, 10, 64)
			if err != nil {
				return "", errSearchValidation
			}
			ids = append(ids, giftID)
		}
		p := add(pq.Array(ids))
		if leaf.Op == "ne" || leaf.Op == "not_in" {
			return fmt.Sprintf("(NOT i.gift_id = ANY(%s))", p), nil
		}
		return fmt.Sprintf("(i.gift_id = ANY(%s))", p), nil
	case "model", "pattern", "backdrop":
		alias := map[string]string{"model": "ma", "pattern": "pa", "backdrop": "ba"}[leaf.Field]
		switch leaf.Op {
		case "eq":
			return fmt.Sprintf("(%s.name = %s)", alias, add(leaf.Values[0])), nil
		case "ne":
			return fmt.Sprintf("(%s.name <> %s)", alias, add(leaf.Values[0])), nil
		case "in":
			return fmt.Sprintf("(%s.name = ANY(%s))", alias, add(pq.Array(leaf.Values))), nil
		case "not_in":
			return fmt.Sprintf("(NOT %s.name = ANY(%s))", alias, add(pq.Array(leaf.Values))), nil
		case "exists":
			if leaf.Values[0] == "true" {
				return "(TRUE)", nil
			}
			return "(FALSE)", nil
		}
		return "", errSearchValidation
	case "listed":
		want := leaf.Values[0] == "true"
		if leaf.Op == "ne" {
			want = !want
		}
		exists := "EXISTS (SELECT 1 FROM listings l WHERE l.item_id=i.item_id AND l.status=1)"
		if want {
			return "(" + exists + ")", nil
		}
		return "(NOT " + exists + ")", nil
	case "market":
		ids := []int{}
		for _, v := range leaf.Values {
			ids = append(ids, marketIDsByName[v])
		}
		p := add(pq.Array(ids))
		exists := fmt.Sprintf("EXISTS (SELECT 1 FROM listings l WHERE l.item_id=i.item_id AND l.status=1 AND l.market = ANY(%s))", p)
		if leaf.Op == "ne" || leaf.Op == "not_in" {
			return "(NOT " + exists + ")", nil
		}
		return "(" + exists + ")", nil
	case "listing.currency":
		ids := []int{}
		for _, v := range leaf.Values {
			normalized, err := normalizeSortCurrency(v)
			if err != nil {
				return "", errSearchValidation
			}
			id, ok := currencyIDByName(normalized)
			if !ok {
				return "", errSearchValidation
			}
			ids = append(ids, id)
		}
		p := add(pq.Array(ids))
		match := fmt.Sprintf("l.currency = ANY(%s)", p)
		if slices.Contains(ids, 2) {
			// A dual-currency listing's GRAM price is its second one.
			match = "(" + match + " OR l.currency_2=2)"
		}
		exists := "EXISTS (SELECT 1 FROM listings l WHERE l.item_id=i.item_id AND l.status=1 AND " + match + ")"
		if leaf.Op == "ne" || leaf.Op == "not_in" {
			return "(NOT " + exists + ")", nil
		}
		return "(" + exists + ")", nil
	case "listing.price_native":
		clause := func(op string, value string) string {
			return fmt.Sprintf("EXISTS (SELECT 1 FROM listings l WHERE l.item_id=i.item_id AND l.status=1 AND l.price_native %s %s::numeric)", op, add(value))
		}
		switch leaf.Op {
		case "eq":
			return clause("=", leaf.Values[0]), nil
		case "ne":
			return "(NOT " + clause("=", leaf.Values[0]) + ")", nil
		case "gte":
			return clause(">=", leaf.Values[0]), nil
		case "lte":
			return clause("<=", leaf.Values[0]), nil
		case "between":
			return fmt.Sprintf("EXISTS (SELECT 1 FROM listings l WHERE l.item_id=i.item_id AND l.status=1 AND l.price_native BETWEEN %s::numeric AND %s::numeric)", add(leaf.Values[0]), add(leaf.Values[1])), nil
		}
		return "", errSearchValidation
	case "num":
		nums, err := parseInts()
		if err != nil {
			return "", err
		}
		switch leaf.Op {
		case "eq":
			return fmt.Sprintf("(i.num = %s)", add(nums[0])), nil
		case "ne":
			return fmt.Sprintf("(i.num <> %s)", add(nums[0])), nil
		case "in":
			return fmt.Sprintf("(i.num = ANY(%s))", add(pq.Array(nums))), nil
		case "not_in":
			return fmt.Sprintf("(NOT i.num = ANY(%s))", add(pq.Array(nums))), nil
		case "gte":
			return fmt.Sprintf("(i.num >= %s)", add(nums[0])), nil
		case "lte":
			return fmt.Sprintf("(i.num <= %s)", add(nums[0])), nil
		case "between":
			return fmt.Sprintf("(i.num BETWEEN %s AND %s)", add(nums[0]), add(nums[1])), nil
		}
		return "", errSearchValidation
	}
	return "", errSearchValidation
}

func (s *DBItemSource) facet(ctx context.Context, querier dbQuerier, baseFrom string, req FacetRequest, q SearchQuery, compile func(*BoolNode, string) (string, []any, error)) (FacetResult, error) {
	where, params, err := compile(q.Where, req.Field)
	if err != nil {
		return FacetResult{}, err
	}
	result := FacetResult{Field: req.Field, Values: []FacetValue{}}
	// Count a market only by listings in the chosen currency.
	marketScope := ""
	if req.Field == "market" {
		_, currency := chosenListing(q.Where)
		marketScope = listingScope("l", nil, currency)
	}
	counts := make(map[string]int)
	var countRows *sql.Rows
	switch req.Field {
	case "model", "pattern", "backdrop":
		alias := map[string]string{"model": "ma", "pattern": "pa", "backdrop": "ba"}[req.Field]
		countRows, err = querier.QueryContext(ctx, `SELECT `+alias+`.name, count(*) `+baseFrom+` WHERE `+where+` GROUP BY 1 ORDER BY 2 DESC LIMIT $`+strconv.Itoa(len(params)+1), append(params, req.Limit)...)
	case "collection":
		countRows, err = querier.QueryContext(ctx, `SELECT COALESCE(c.id, 'gift-' || c.gift_id::text), count(*) `+baseFrom+` WHERE `+where+` GROUP BY 1 ORDER BY 2 DESC LIMIT $`+strconv.Itoa(len(params)+1), append(params, req.Limit)...)
	case "market":
		countRows, err = querier.QueryContext(ctx, `SELECT l.market, count(DISTINCT i.item_id) `+baseFrom+` JOIN listings l ON l.item_id=i.item_id AND l.status=1`+marketScope+` WHERE `+where+` GROUP BY 1 ORDER BY 2 DESC LIMIT $`+strconv.Itoa(len(params)+1), append(params, req.Limit)...)
	}
	if err != nil {
		return FacetResult{}, err
	}
	defer countRows.Close()
	var order []string
	for countRows.Next() {
		var value string
		var n int
		if req.Field == "market" {
			var marketID int
			if err := countRows.Scan(&marketID, &n); err != nil {
				return FacetResult{}, err
			}
			value = marketName(marketID)
		} else {
			if err := countRows.Scan(&value, &n); err != nil {
				return FacetResult{}, err
			}
		}
		counts[value] = n
		order = append(order, value)
	}
	if err := countRows.Err(); err != nil {
		return FacetResult{}, err
	}
	countRows.Close()

	floors, err := s.facetFloors(ctx, querier, baseFrom, req.Field, where, params)
	if err != nil {
		return FacetResult{}, err
	}
	for _, value := range order {
		valueFloors := floors[value]
		if valueFloors == nil {
			valueFloors = []ListingFloor{}
		}
		result.Values = append(result.Values, FacetValue{Value: value, Count: counts[value], Floors: valueFloors})
	}
	return result, nil
}

func (s *DBItemSource) facetFloors(ctx context.Context, querier dbQuerier, baseFrom, field, where string, params []any) (map[string][]ListingFloor, error) {
	out := make(map[string][]ListingFloor)
	var query string
	switch field {
	case "model", "pattern", "backdrop":
		alias := map[string]string{"model": "ma", "pattern": "pa", "backdrop": "ba"}[field]
		query = `SELECT value, market, currency, price_text FROM (
			SELECT ` + alias + `.name AS value, l.market AS market, l.currency AS currency, l.price_native::text AS price_text,
				ROW_NUMBER() OVER (PARTITION BY ` + alias + `.name, l.currency ORDER BY l.price_native ASC, l.market ASC) AS rn
			FROM items i
			JOIN attributes ma ON ma.attr_id=i.model_id
			JOIN attributes pa ON pa.attr_id=i.pattern_id
			JOIN attributes ba ON ba.attr_id=i.backdrop_id
			JOIN collections c ON c.gift_id=i.gift_id
			JOIN listings l ON l.item_id=i.item_id AND l.status=1 AND NOT l.is_stale
			WHERE ` + where + `) ranked WHERE rn=1 ORDER BY value, currency`
	case "collection":
		query = `SELECT value, market, currency, price_text FROM (
			SELECT COALESCE(c.id, 'gift-' || c.gift_id::text) AS value, l.market AS market, l.currency AS currency, l.price_native::text AS price_text,
				ROW_NUMBER() OVER (PARTITION BY c.gift_id, l.currency ORDER BY l.price_native ASC, l.market ASC) AS rn
			FROM items i
			JOIN attributes ma ON ma.attr_id=i.model_id
			JOIN attributes pa ON pa.attr_id=i.pattern_id
			JOIN attributes ba ON ba.attr_id=i.backdrop_id
			JOIN collections c ON c.gift_id=i.gift_id
			JOIN listings l ON l.item_id=i.item_id AND l.status=1 AND NOT l.is_stale
			WHERE ` + where + `) ranked WHERE rn=1 ORDER BY value, currency`
	case "market":
		query = `SELECT value, market, currency, price_text FROM (
			SELECT l.market AS value_market, l.market AS market, l.currency AS currency, l.price_native::text AS price_text,
				ROW_NUMBER() OVER (PARTITION BY l.market, l.currency ORDER BY l.price_native ASC) AS rn
			FROM items i
			JOIN attributes ma ON ma.attr_id=i.model_id
			JOIN attributes pa ON pa.attr_id=i.pattern_id
			JOIN attributes ba ON ba.attr_id=i.backdrop_id
			JOIN collections c ON c.gift_id=i.gift_id
			JOIN listings l ON l.item_id=i.item_id AND l.status=1 AND NOT l.is_stale
			WHERE ` + where + `) ranked WHERE rn=1 ORDER BY value, currency`
		// market value naming handled below via market id in value column alias
		query = strings.Replace(query, "SELECT value, market,", "SELECT value_market AS value, market,", 1)
	}
	if query == "" {
		return out, nil
	}
	rows, err := querier.QueryContext(ctx, query, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var value string
		var market, currencyID int
		var priceText string
		if err := rows.Scan(&value, &market, &currencyID, &priceText); err != nil {
			return nil, err
		}
		if field == "market" {
			var marketID int
			fmt.Sscan(value, &marketID)
			value = marketName(marketID)
		}
		amount, err := money.FromMinor(currencyName(currencyID), priceText)
		if err != nil {
			return nil, err
		}
		out[value] = append(out[value], ListingFloor{Market: marketName(market), Price: amount})
	}
	return out, rows.Err()
}
