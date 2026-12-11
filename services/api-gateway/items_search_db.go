package gateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/lib/pq"

	"github.com/lochin-app/lochin/libs/money"
)

// Search implements ItemSource over projected Postgres state. The boolean
// AST is compiled to parameterized SQL (values are never interpolated).
// Facets are disjunctive for direct AND leaves: a facet field's own leaf
// clauses are excluded from its candidate set.
func (s *DBItemSource) Search(ctx context.Context, q SearchQuery) (SearchResult, error) {
	baseFrom := `FROM items i
		JOIN attributes ma ON ma.attr_id=i.model_id
		JOIN attributes pa ON pa.attr_id=i.pattern_id
		JOIN attributes ba ON ba.attr_id=i.backdrop_id
		JOIN collections c ON c.gift_id=i.gift_id`

	compile := func(node *BoolNode, exclude string) (string, []any, error) {
		params := []any{}
		where, err := s.compileWhere(ctx, node, exclude, &params)
		return where, params, err
	}

	where, params, err := compile(q.Where, "")
	if err != nil {
		return SearchResult{}, err
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) `+baseFrom+` WHERE `+where, params...).Scan(&total); err != nil {
		return SearchResult{}, err
	}

	// Items page with sort-aware keyset cursor.
	order, cursorClause, priceSort := s.searchOrder(q, &params)
	itemsWhere := where
	if cursorClause != "" {
		itemsWhere = where + " AND " + cursorClause
	}
	extraJoin := ""
	if priceSort {
		extraJoin = ` LEFT JOIN LATERAL (SELECT min(price_native) AS p FROM listings l0 WHERE l0.item_id=i.item_id AND l0.status=1) best ON true`
		itemsWhere = "(" + itemsWhere + ") AND best.p IS NOT NULL"
	}
	priceSelect := ""
	if priceSort {
		priceSelect = ", best.p::text"
	}
	page := SearchResult{Items: []ItemSummary{}, Total: total, Facets: []FacetResult{}}
	rows, err := s.db.QueryContext(ctx,
		`SELECT i.item_id, i.gift_id, i.num, i.slug, ma.name, pa.name, ba.name`+priceSelect+` `+baseFrom+extraJoin+` WHERE `+itemsWhere+` ORDER BY `+order+` LIMIT $`+strconv.Itoa(len(params)+1),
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

	for _, facet := range q.Facets {
		result, err := s.facet(ctx, baseFrom, facet, q, compile)
		if err != nil {
			return SearchResult{}, err
		}
		page.Facets = append(page.Facets, result)
	}
	return page, nil
}

func (s *DBItemSource) searchOrder(q SearchQuery, params *[]any) (order string, cursor string, priceSort bool) {
	add := func(v any) string {
		*params = append(*params, v)
		return "$" + strconv.Itoa(len(*params))
	}
	switch q.SortField {
	case "price":
		dir := "ASC"
		cmp := ">"
		if q.SortDesc {
			dir, cmp = "DESC", "<"
		}
		order = fmt.Sprintf("best.p %s NULLS LAST, i.gift_id ASC, i.num ASC", dir)
		if q.Cursor != nil {
			p := add(q.Cursor.SortKey)
			g := add(q.Cursor.GiftID)
			n := add(q.Cursor.Num)
			cursor = fmt.Sprintf("(best.p, i.gift_id, i.num) %s (%s::numeric, %s, %s)", cmp, p, g, n)
		}
		return order, cursor, true
	case "num":
		dir := "ASC"
		cmp := ">"
		if q.SortDesc {
			dir, cmp = "DESC", "<"
		}
		order = fmt.Sprintf("i.num %s, i.gift_id ASC, i.num ASC", dir)
		if q.Cursor != nil {
			n := add(q.Cursor.Num)
			g := add(q.Cursor.GiftID)
			cursor = fmt.Sprintf("(i.num, i.gift_id, i.num) %s (%s, %s, %s)", cmp, n, g, n)
		}
		return order, cursor, false
	default:
		order = "i.gift_id ASC, i.num ASC"
		if q.Cursor != nil {
			g := add(q.Cursor.GiftID)
			n := add(q.Cursor.Num)
			cursor = fmt.Sprintf("(i.gift_id, i.num) > (%s, %s)", g, n)
		}
		return order, cursor, false
	}
}

// compileWhere renders the AST to a WHERE fragment. excludeField drops
// direct AND-leaf children for that field (disjunctive faceting, v0 scope).
func (s *DBItemSource) compileWhere(ctx context.Context, node *BoolNode, excludeField string, params *[]any) (string, error) {
	if node == nil {
		return "TRUE", nil
	}
	add := func(v any) string {
		*params = append(*params, v)
		return "$" + strconv.Itoa(len(*params))
	}
	switch node.Op {
	case "and":
		parts := []string{}
		for _, child := range node.Nodes {
			if excludeField != "" && child.Op == "leaf" && child.Leaf.Field == excludeField {
				continue
			}
			part, err := s.compileWhere(ctx, child, "", params)
			if err != nil {
				return "", err
			}
			parts = append(parts, part)
		}
		if len(parts) == 0 {
			return "TRUE", nil
		}
		return "(" + strings.Join(parts, " AND ") + ")", nil
	case "or":
		parts := []string{}
		for _, child := range node.Nodes {
			part, err := s.compileWhere(ctx, child, "", params)
			if err != nil {
				return "", err
			}
			parts = append(parts, part)
		}
		return "(" + strings.Join(parts, " OR ") + ")", nil
	case "not":
		part, err := s.compileWhere(ctx, node.Nodes[0], "", params)
		if err != nil {
			return "", err
		}
		return "(NOT " + part + ")", nil
	case "leaf":
		return s.compileLeaf(ctx, node.Leaf, add)
	}
	return "", errSearchValidation
}

func (s *DBItemSource) compileLeaf(ctx context.Context, leaf *Leaf, add func(any) string) (string, error) {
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
			detail, err := s.Collection(ctx, v)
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

func (s *DBItemSource) facet(ctx context.Context, baseFrom string, req FacetRequest, q SearchQuery, compile func(*BoolNode, string) (string, []any, error)) (FacetResult, error) {
	where, params, err := compile(q.Where, req.Field)
	if err != nil {
		return FacetResult{}, err
	}
	result := FacetResult{Field: req.Field, Values: []FacetValue{}}
	counts := make(map[string]int)
	var countRows *sql.Rows
	switch req.Field {
	case "model", "pattern", "backdrop":
		alias := map[string]string{"model": "ma", "pattern": "pa", "backdrop": "ba"}[req.Field]
		countRows, err = s.db.QueryContext(ctx, `SELECT `+alias+`.name, count(*) `+baseFrom+` WHERE `+where+` GROUP BY 1 ORDER BY 2 DESC LIMIT $`+strconv.Itoa(len(params)+1), append(params, req.Limit)...)
	case "collection":
		countRows, err = s.db.QueryContext(ctx, `SELECT COALESCE(c.id, 'gift-' || c.gift_id::text), count(*) `+baseFrom+` WHERE `+where+` GROUP BY 1 ORDER BY 2 DESC LIMIT $`+strconv.Itoa(len(params)+1), append(params, req.Limit)...)
	case "market":
		countRows, err = s.db.QueryContext(ctx, `SELECT l.market, count(DISTINCT i.item_id) `+baseFrom+` JOIN listings l ON l.item_id=i.item_id AND l.status=1 WHERE `+where+` GROUP BY 1 ORDER BY 2 DESC LIMIT $`+strconv.Itoa(len(params)+1), append(params, req.Limit)...)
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

	floors, err := s.facetFloors(ctx, baseFrom, req.Field, where, params)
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

func (s *DBItemSource) facetFloors(ctx context.Context, baseFrom, field, where string, params []any) (map[string][]ListingFloor, error) {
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
			JOIN listings l ON l.item_id=i.item_id AND l.status=1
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
			JOIN listings l ON l.item_id=i.item_id AND l.status=1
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
			JOIN listings l ON l.item_id=i.item_id AND l.status=1
			WHERE ` + where + `) ranked WHERE rn=1 ORDER BY value, currency`
		// market value naming handled below via market id in value column alias
		query = strings.Replace(query, "SELECT value, market,", "SELECT value_market AS value, market,", 1)
	}
	if query == "" {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, query, params...)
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
