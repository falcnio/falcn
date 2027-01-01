package gateway

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// TypesenseItemSource is the ADR 0030 MVP stopgap behind the existing
// ItemSource/SearchSource interfaces (plan section 9.6). It delegates every
// operation except Search to the wrapped (Postgres) source and uses
// Typesense only for search candidate selection; page items are then
// hydrated from the wrapped source so ItemSummary keeps its exact DB-backed
// shape. It is not the Hot Index target engine, and the 12M gate numbers in
// docs/verification/2026-12-12-typesense-12m.md are unchanged by this adapter.
//
// Translation policy: mirror DB search semantics for the constructs the
// evidenced Typesense document/query shapes can express exactly, and reject
// everything else with errSearchValidation (the handler's existing 400).
// Nothing is silently approximated. The full coverage matrix is in
// docs/verification/2026-12-12-phase1-typesense-adapter.md.
//
// Assumed Typesense collection document schema (bench-evidenced field names
// from ops/bench_typesense.py, widened where real data requires it):
// slug (string), collection (int64 gift_id; bench used int32 on synthetic
// data), num (int32), model/pattern/backdrop (string), listed (bool), and
// price_usd_micro (int64, optional, sortable) holding the best listing's
// projected USD price. The adapter itself decodes only slug from hits;
// hydration comes from Postgres.

type TypesenseItemSource struct {
	wrapped ItemSource
	client  *TypesenseClient
}

var _ ItemSource = (*TypesenseItemSource)(nil)

func NewTypesenseItemSource(wrapped ItemSource, cfg TypesenseConfig) (*TypesenseItemSource, error) {
	if wrapped == nil {
		return nil, errors.New("typesense search source requires a wrapped item source")
	}
	client, err := NewTypesenseClient(cfg)
	if err != nil {
		return nil, err
	}
	return &TypesenseItemSource{wrapped: wrapped, client: client}, nil
}

// Ping checks Typesense reachability for the configured collection.
func (s *TypesenseItemSource) Ping(ctx context.Context) error {
	return s.client.ping(ctx)
}

// Ready requires both the wrapped projection and Typesense, so /v1/status
// features.search (which reads ItemSource.Ready) reflects the search backend.
func (s *TypesenseItemSource) Ready(ctx context.Context) error {
	if err := s.wrapped.Ready(ctx); err != nil {
		return err
	}
	return s.client.ping(ctx)
}

func (s *TypesenseItemSource) Collection(ctx context.Context, id string) (CollectionDetail, error) {
	return s.wrapped.Collection(ctx, id)
}

func (s *TypesenseItemSource) collectionIdentity(ctx context.Context, id string) (CollectionDetail, error) {
	return resolveCollection(ctx, s.wrapped, id)
}

func (s *TypesenseItemSource) catalog(ctx context.Context, cursor *int64, limit int, term string, listed bool) (CollectionPage, error) {
	return readCatalog(ctx, s.wrapped, cursor, limit, term, listed)
}

func (s *TypesenseItemSource) Collections(ctx context.Context, cursorGiftID *int64, limit int) (CollectionPage, error) {
	return s.wrapped.Collections(ctx, cursorGiftID, limit)
}

func (s *TypesenseItemSource) Item(ctx context.Context, slug string) (ItemDetail, error) {
	return s.wrapped.Item(ctx, slug)
}

func (s *TypesenseItemSource) Items(ctx context.Context, q ItemQuery) (ItemPage, error) {
	return s.wrapped.Items(ctx, q)
}

func (s *TypesenseItemSource) IndexSeq(ctx context.Context) (uint64, error) {
	return s.wrapped.IndexSeq(ctx)
}

func (s *TypesenseItemSource) CollectionAttributes(ctx context.Context, id string, kind string) (CollectionAttributes, error) {
	return s.wrapped.CollectionAttributes(ctx, id, kind)
}

func (s *TypesenseItemSource) Prices(ctx context.Context, slugs []string) ([]ItemPrices, error) {
	source, ok := s.wrapped.(priceSource)
	if !ok {
		return nil, errors.New("price source unavailable")
	}
	return source.Prices(ctx, slugs)
}

func (s *TypesenseItemSource) BatchGet(ctx context.Context, slugs []string) (BatchGetResult, error) {
	return s.wrapped.BatchGet(ctx, slugs)
}

func (s *TypesenseItemSource) History(ctx context.Context, slug string, afterSeq uint64, limit int) (HistoryPage, error) {
	return s.wrapped.History(ctx, slug, afterSeq, limit)
}

var typesenseFacetFields = map[string]bool{
	"model": true, "pattern": true, "backdrop": true, "collection": true,
}

type tsClause struct {
	field    string
	mergedOR bool // an original OR node merged into an IN leaf; facet exclusion must not drop it (DB excludes only direct AND leaves)
	filter   string
}

// Search runs the supported subset of the v0 search DSL over Typesense.
func (s *TypesenseItemSource) Search(ctx context.Context, q SearchQuery) (SearchResult, error) {
	// Keyset cursors have no offset-free equivalent in the evidenced
	// Typesense paging shape (per_page only, bench Q1-Q4). Reject rather
	// than masquerade offset paging as the keyset SearchCursor.
	if q.Cursor != nil {
		return SearchResult{}, errSearchValidation
	}
	if q.Limit < 1 || q.Limit > 200 {
		return SearchResult{}, errSearchValidation
	}
	for _, facet := range q.Facets {
		if !typesenseFacetFields[facet.Field] {
			return SearchResult{}, errSearchValidation
		}
		if facet.Limit < 1 || facet.Limit > 200 {
			return SearchResult{}, errSearchValidation
		}
	}
	sortBy, usdPriceSort, err := tsSearchSort(q)
	if err != nil {
		return SearchResult{}, err
	}
	leaves := &tsLeafCounter{}
	clauses, err := s.collectClauses(ctx, q.Where, leaves)
	if err != nil {
		return SearchResult{}, err
	}
	mainFilter := tsJoinClauses(clauses, "")
	if usdPriceSort {
		// Mirror the DB price-sorted population: items without a sortable
		// USD price are excluded from page and total. Assumes an absent
		// optional price_usd_micro fails the >=0 filter. Facet searches
		// below deliberately omit this, mirroring DB facet(), whose
		// candidate set is the where clause only.
		mainFilter = tsJoinClauseStrings(mainFilter, typesensePriceUSDNonNegative)
	}
	response, err := s.client.search(ctx, tsSearchParams{
		FilterBy:       mainFilter,
		SortBy:         sortBy,
		PerPage:        q.Limit,
		IncludeSortBy:  true,
		IncludePerPage: true,
	})
	if err != nil {
		return SearchResult{}, err
	}
	items, err := s.hydrate(ctx, response.Hits, q.IncludeOffers)
	if err != nil {
		return SearchResult{}, err
	}
	// indexSeq stays nil: the handler falls back to IndexSeq on the wrapped
	// DB projection. That checkpoint describes Postgres, not the Typesense
	// index contents; see the evidence doc for this stopgap limitation.
	result := SearchResult{
		Items:  items,
		Total:  *response.Found,
		Facets: []FacetResult{},
	}
	for _, facet := range q.Facets {
		facetResult, err := s.searchFacet(ctx, clauses, facet)
		if err != nil {
			return SearchResult{}, err
		}
		result.Facets = append(result.Facets, facetResult)
	}
	return result, nil
}

func (s *TypesenseItemSource) searchFacet(ctx context.Context, clauses []tsClause, facet FacetRequest) (FacetResult, error) {
	// Disjunctive faceting (DB semantics): one Typesense search per facet
	// whose filter excludes direct AND leaves on the facet field, counted
	// with facet_by and per_page=0 (bench Q1 facet browse shape).
	response, err := s.client.search(ctx, tsSearchParams{
		FilterBy:         tsJoinClauses(clauses, facet.Field),
		FacetBy:          facet.Field,
		PerPage:          0,
		MaxFacetValues:   facet.Limit,
		IncludeFacetBy:   true,
		IncludePerPage:   true,
		IncludeMaxFacets: true,
	})
	if err != nil {
		return FacetResult{}, err
	}
	result := FacetResult{Field: facet.Field, Values: []FacetValue{}}
	for _, facetCount := range response.FacetCounts {
		if facetCount.FieldName != facet.Field {
			continue
		}
		for _, count := range facetCount.Counts {
			if len(result.Values) >= facet.Limit {
				break
			}
			value := count.Value
			if facet.Field == "collection" {
				resolved, err := s.collectionFacetValue(ctx, value)
				if err != nil {
					return FacetResult{}, err
				}
				value = resolved
			}
			// Floors stay empty: the evidenced Typesense shapes carry no
			// per-facet-value native-currency listing price/market, and a
			// ListingFloor must never be derived from price_usd_micro.
			result.Values = append(result.Values, FacetValue{Value: value, Count: count.Count, Floors: []ListingFloor{}})
		}
		break
	}
	return result, nil
}

// collectionFacetValue maps a Typesense collection facet value (decimal
// gift_id text) to the public collection id the DB facet returns. Values for
// collections no longer in the projection fall back to the DB COALESCE shape
// "gift-<gift_id>"; other resolution errors propagate.
func (s *TypesenseItemSource) collectionFacetValue(ctx context.Context, value string) (string, error) {
	detail, err := s.wrapped.Collection(ctx, value)
	if err == nil {
		return detail.ID, nil
	}
	if errors.Is(err, ErrNotFound) {
		if _, parseErr := strconv.ParseInt(value, 10, 64); parseErr == nil {
			return "gift-" + value, nil
		}
		return value, nil
	}
	return "", err
}

// hydrate loads one ItemSummary per hit slug via a single wrapped BatchGet
// (bounded by the page limit, at most 200 slugs), preserving hit order.
// Index documents with no projected item (stale Typesense state) are skipped
// rather than fabricated; Total still reports the Typesense found count.
func (s *TypesenseItemSource) hydrate(ctx context.Context, hits []tsSearchHit, includeOffers bool) ([]ItemSummary, error) {
	slugs := make([]string, 0, len(hits))
	for _, hit := range hits {
		if hit.Document.Slug == "" {
			return nil, &TypesenseError{Kind: TypesenseErrDecode, Err: errors.New("hit document missing slug")}
		}
		slugs = append(slugs, hit.Document.Slug)
	}
	items := []ItemSummary{}
	if len(slugs) == 0 {
		return items, nil
	}
	batch, err := s.wrapped.BatchGet(ctx, slugs)
	if err != nil {
		return nil, err
	}
	bySlug := make(map[string]ItemDetail, len(batch.Entries))
	for _, entry := range batch.Entries {
		if entry.Item != nil {
			if _, exists := bySlug[entry.Item.Slug]; !exists {
				bySlug[entry.Item.Slug] = *entry.Item
			}
		}
	}
	seen := make(map[string]bool, len(slugs))
	for _, slug := range slugs {
		if seen[slug] {
			continue
		}
		seen[slug] = true
		detail, ok := bySlug[slug]
		if !ok {
			continue
		}
		summary := ItemSummary{
			Slug:     detail.Slug,
			ID:       detail.ID,
			Num:      detail.Num,
			GiftID:   detail.Collection.GiftID,
			Model:    detail.Attributes.Model.Name,
			Pattern:  detail.Attributes.Pattern.Name,
			Backdrop: detail.Attributes.Backdrop.Name,
		}
		if includeOffers {
			for _, listing := range detail.Listings {
				offer := ItemOffer{Market: listing.Market, Price: listing.Price, Price2: listing.Price2, IsStale: listing.IsStale, ObservedAt: listing.confirmedAt}
				summary.Offers = append(summary.Offers, offer)
			}
		}
		items = append(items, summary)
	}
	return items, nil
}

// tsSearchSort mirrors DB searchOrder for the expressible sorts. Sort ties
// in the DB break on (gift_id, num); the comma-separated multi-field sort_by
// below mirrors that. Only single-field sort_by is directly evidenced in the
// bench harness; the multi-field form is a documented adapter assumption.
func tsSearchSort(q SearchQuery) (sortBy string, usdPriceSort bool, err error) {
	dir := "asc"
	if q.SortDesc {
		dir = "desc"
	}
	switch q.SortField {
	case "":
		return "collection:asc,num:asc", false, nil
	case "num":
		return "num:" + dir + ",collection:asc", false, nil
	case "price":
		currency, _, resolveErr := resolvePriceCurrency(q)
		if resolveErr != nil {
			return "", false, resolveErr
		}
		if currency != "USD" {
			// No bench evidence for a sortable native price field (only
			// price_usd_micro). STARS/GRAM price sorts are rejected, never
			// approximated through USD values.
			return "", false, errSearchValidation
		}
		return typesensePriceUSDField + ":" + dir + ",collection:asc,num:asc", true, nil
	}
	return "", false, errSearchValidation
}

type tsLeafCounter struct{ n int }

func (s *TypesenseItemSource) collectClauses(ctx context.Context, node *BoolNode, counter *tsLeafCounter) ([]tsClause, error) {
	if node == nil {
		return nil, nil
	}
	switch node.Op {
	case "and":
		clauses := []tsClause{}
		for _, child := range node.Nodes {
			childClauses, err := s.collectClauses(ctx, child, counter)
			if err != nil {
				return nil, err
			}
			clauses = append(clauses, childClauses...)
		}
		return clauses, nil
	case "or":
		return s.collectOrClause(ctx, node, counter)
	case "leaf":
		if node.Leaf == nil {
			return nil, errSearchValidation
		}
		counter.n++
		if counter.n > 64 {
			return nil, errSearchValidation
		}
		filter, err := s.leafFilter(ctx, node.Leaf)
		if err != nil {
			return nil, err
		}
		return []tsClause{{field: node.Leaf.Field, filter: filter}}, nil
	}
	// "not" and unknown ops: no evidenced exact Typesense translation here.
	return nil, errSearchValidation
}

// collectOrClause merges an OR of eq/in leaves on one field into a single IN
// clause, which is exactly equivalent. Any other OR shape is rejected.
func (s *TypesenseItemSource) collectOrClause(ctx context.Context, node *BoolNode, counter *tsLeafCounter) ([]tsClause, error) {
	if len(node.Nodes) == 0 {
		return nil, errSearchValidation
	}
	field := ""
	values := []string{}
	seen := map[string]bool{}
	for _, child := range node.Nodes {
		if child == nil || child.Op != "leaf" || child.Leaf == nil {
			return nil, errSearchValidation
		}
		counter.n++
		if counter.n > 64 {
			return nil, errSearchValidation
		}
		leaf := child.Leaf
		if leaf.Op != "eq" && leaf.Op != "in" {
			return nil, errSearchValidation
		}
		if field == "" {
			field = leaf.Field
		} else if leaf.Field != field {
			return nil, errSearchValidation
		}
		for _, v := range leaf.Values {
			if !seen[v] {
				seen[v] = true
				values = append(values, v)
			}
		}
	}
	filter, err := s.leafFilter(ctx, &Leaf{Field: field, Op: "in", Values: values})
	if err != nil {
		return nil, err
	}
	return []tsClause{{field: field, mergedOR: true, filter: filter}}, nil
}

func tsJoinClauses(clauses []tsClause, excludeField string) string {
	parts := []string{}
	for _, clause := range clauses {
		if excludeField != "" && clause.field == excludeField && !clause.mergedOR {
			continue
		}
		if clause.filter != "" {
			parts = append(parts, clause.filter)
		}
	}
	return strings.Join(parts, typesenseFilterJoin)
}

func tsJoinClauseStrings(existing, extra string) string {
	if existing == "" {
		return extra
	}
	return existing + typesenseFilterJoin + extra
}

func (s *TypesenseItemSource) leafFilter(ctx context.Context, leaf *Leaf) (string, error) {
	switch leaf.Field {
	case "collection":
		return s.collectionLeafFilter(ctx, leaf)
	case "model", "pattern", "backdrop":
		return tsStringLeafFilter(leaf)
	case "listed":
		return tsListedLeafFilter(leaf)
	case "num":
		return tsNumLeafFilter(leaf)
	default:
		// market, listing.currency, listing.price_native: the DB clauses
		// are EXISTS-over-any-listing predicates and the evidenced
		// Typesense document carries no fields that can express them
		// exactly (best-listing-only fields would change the population).
		return "", errSearchValidation
	}
}

func (s *TypesenseItemSource) collectionLeafFilter(ctx context.Context, leaf *Leaf) (string, error) {
	if leaf.Op != "eq" && leaf.Op != "in" {
		return "", errSearchValidation
	}
	if len(leaf.Values) == 0 || (leaf.Op == "eq" && len(leaf.Values) != 1) {
		return "", errSearchValidation
	}
	ids := []string{}
	seen := map[int64]bool{}
	for _, value := range leaf.Values {
		// Resolution goes through the wrapped source so accepted identifier
		// forms (public id, slug prefix, decimal gift_id) and the
		// ErrNotFound (404) case match the DB path exactly.
		detail, err := s.wrapped.Collection(ctx, value)
		if err != nil {
			return "", err
		}
		giftID, err := strconv.ParseInt(detail.GiftID, 10, 64)
		if err != nil {
			return "", errSearchValidation
		}
		if !seen[giftID] {
			seen[giftID] = true
			ids = append(ids, strconv.FormatInt(giftID, 10))
		}
	}
	if len(ids) == 1 {
		return "collection:=" + ids[0], nil
	}
	// Integer list syntax collection:[1,2] is a documented assumption (the
	// bench harness evidences bracket lists for string fields).
	return "collection:[" + strings.Join(ids, ",") + "]", nil
}

func tsStringLeafFilter(leaf *Leaf) (string, error) {
	format := func(values []string) (string, error) {
		out := make([]string, 0, len(values))
		for _, v := range values {
			formatted, err := tsFilterStringValue(v)
			if err != nil {
				return "", err
			}
			out = append(out, formatted)
		}
		return strings.Join(out, ","), nil
	}
	switch leaf.Op {
	case "eq":
		if len(leaf.Values) != 1 {
			return "", errSearchValidation
		}
		v, err := format(leaf.Values)
		if err != nil {
			return "", err
		}
		return leaf.Field + ":=" + v, nil
	case "in":
		if len(leaf.Values) == 0 {
			return "", errSearchValidation
		}
		deduped := dedupeStrings(leaf.Values)
		v, err := format(deduped)
		if err != nil {
			return "", err
		}
		if len(deduped) == 1 {
			return leaf.Field + ":=" + v, nil
		}
		return leaf.Field + ":[" + v + "]", nil
	}
	return "", errSearchValidation
}

func tsListedLeafFilter(leaf *Leaf) (string, error) {
	if len(leaf.Values) != 1 {
		return "", errSearchValidation
	}
	want := leaf.Values[0]
	if want != "true" && want != "false" {
		return "", errSearchValidation
	}
	switch leaf.Op {
	case "eq":
		return "listed:=" + want, nil
	case "ne":
		// DB flips the existence predicate; on a total bool field the exact
		// translation is the opposite := value.
		if want == "true" {
			return "listed:=false", nil
		}
		return "listed:=true", nil
	}
	return "", errSearchValidation
}

func tsNumLeafFilter(leaf *Leaf) (string, error) {
	parse := func(v string) (int64, error) {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 || n > 4294967295 {
			return 0, errSearchValidation
		}
		return n, nil
	}
	formatList := func(values []string) ([]string, error) {
		out := []string{}
		seen := map[int64]bool{}
		for _, v := range values {
			n, err := parse(v)
			if err != nil {
				return nil, err
			}
			if !seen[n] {
				seen[n] = true
				out = append(out, strconv.FormatInt(n, 10))
			}
		}
		return out, nil
	}
	switch leaf.Op {
	case "eq":
		if len(leaf.Values) != 1 {
			return "", errSearchValidation
		}
		n, err := parse(leaf.Values[0])
		if err != nil {
			return "", err
		}
		return "num:=" + strconv.FormatInt(n, 10), nil
	case "in":
		if len(leaf.Values) == 0 {
			return "", errSearchValidation
		}
		values, err := formatList(leaf.Values)
		if err != nil {
			return "", err
		}
		if len(values) == 1 {
			return "num:=" + values[0], nil
		}
		return "num:[" + strings.Join(values, ",") + "]", nil
	case "gte", "lte":
		if len(leaf.Values) != 1 {
			return "", errSearchValidation
		}
		n, err := parse(leaf.Values[0])
		if err != nil {
			return "", err
		}
		op := ">="
		if leaf.Op == "lte" {
			op = "<="
		}
		return fmt.Sprintf("num:%s%d", op, n), nil
	case "between":
		if len(leaf.Values) != 2 {
			return "", errSearchValidation
		}
		lo, err := parse(leaf.Values[0])
		if err != nil {
			return "", err
		}
		hi, err := parse(leaf.Values[1])
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("num:>=%d%snum:<=%d", lo, typesenseFilterJoin, hi), nil
	}
	return "", errSearchValidation
}

func dedupeStrings(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range values {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// tsFilterStringValue validates a string filter value. Values containing
// filter-syntax characters are rejected (400) rather than escaped: the bench
// harness evidences no escaping rule. Values with internal spaces are
// backtick-quoted, the standard Typesense quoting for spaced string values
// (documented assumption; a server rejecting them surfaces a typed HTTP
// error/503, never silently different results).
func tsFilterStringValue(value string) (string, error) {
	if value == "" || strings.TrimSpace(value) != value {
		return "", errSearchValidation
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", errSearchValidation
		}
		switch r {
		case ',', '[', ']', '(', ')', '{', '}', '<', '>', '=', '!', ':', ';', '&', '|', '*', '"', '\'', '`', '\\':
			return "", errSearchValidation
		}
	}
	if strings.Contains(value, " ") {
		return "`" + value + "`", nil
	}
	return value, nil
}
