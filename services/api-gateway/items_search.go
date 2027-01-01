package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/falcnio/falcn/libs/events"
)

// SearchQuery is the parsed v0 search DSL (plan section 9.3 subset):
// boolean and/or/not over leaf clauses on collection, model, pattern,
// backdrop, listed, market, listing.currency, listing.price_native ranges
// and num.
//
// Price sorting is per currency basis (plan section 9.5): SortField "price"
// is only meaningful within one currency. SortCurrency ("STARS", "GRAM" or
// "USD") selects that basis; when empty it is derived by the handler from
// the field name (listing.price.stars/gram/usd) or a single
// listing.currency eq/in leaf under top-level AND clauses, and the query
// is rejected when no unique basis can be derived. The USD basis sorts by
// listings.price_usd_micro as projected at listing event time (NULL where
// no fresh FX tick existed): items without a USD price are excluded from
// price-sorted pages and totals, mirroring the native-basis exclusion.
// listing.currency leaves still name native currencies only (STARS/GRAM).
type SearchQuery struct {
	IncludeOffers bool
	Where         *BoolNode
	Facets        []FacetRequest
	SortField     string // "", "num", "price"
	SortDesc      bool
	SortCurrency  string // "STARS" | "GRAM" | "USD"; required (or derivable) for price sorts
	Limit         int
	Cursor        *SearchCursor
}

type SearchCursor struct {
	SortKey string // price_native decimal string for price sort, "" otherwise
	GiftID  int64
	Num     uint32
}

type BoolNode struct {
	Op    string // "and" | "or" | "not" | "leaf"
	Leaf  *Leaf
	Nodes []*BoolNode
}

type Leaf struct {
	Field  string
	Op     string // eq|ne|in|not_in|gte|lte|between
	Values []string
}

type FacetRequest struct {
	Field string
	Limit int
}

type FacetValue struct {
	Value  string         `json:"value"`
	Count  int            `json:"count"`
	Floors []ListingFloor `json:"floors"`
}

type FacetResult struct {
	Field  string       `json:"field"`
	Values []FacetValue `json:"values"`
}

type SearchResult struct {
	Items      []ItemSummary `json:"items"`
	Total      int           `json:"total"`
	Facets     []FacetResult `json:"facets"`
	NextCursor *string       `json:"next_cursor"`

	// indexSeq is the projection checkpoint read inside the same
	// repeatable-read snapshot as total/page/facets. Unexported so the wire
	// schema is unchanged; the handler prefers it over a separate IndexSeq
	// query when present.
	indexSeq *uint64
}

// SearchSource is implemented by the same backing store as ItemSource.
type SearchSource interface {
	Search(context.Context, SearchQuery) (SearchResult, error)
}

var errSearchValidation = errors.New("invalid search request")

var searchFields = map[string]bool{
	"collection": true, "model": true, "pattern": true, "backdrop": true,
	"listed": true, "market": true, "listing.price_native": true, "listing.currency": true, "num": true,
}

var searchFacetFields = map[string]bool{
	"model": true, "pattern": true, "backdrop": true, "market": true, "collection": true,
}

type searchRequestJSON struct {
	Offers bool             `json:"offers"`
	Where  *json.RawMessage `json:"where"`
	Facets []struct {
		Field string `json:"field"`
		Limit int    `json:"limit"`
	} `json:"facets"`
	Sort []struct {
		Field    string `json:"field"`
		Dir      string `json:"dir"`
		Currency string `json:"currency"`
	} `json:"sort"`
	Page *struct {
		Limit  int     `json:"limit"`
		Cursor *string `json:"cursor"`
	} `json:"page"`
}

func (s *Server) itemsSearch(w http.ResponseWriter, r *http.Request) {
	source, ok := s.itemsSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is not connected.")
		return
	}
	var req searchRequestJSON
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		s.problem(w, 400, "VALIDATION_FAILED", "Invalid search request body.")
		return
	}
	query := SearchQuery{Limit: 50, IncludeOffers: req.Offers}
	if req.Where != nil {
		node, err := parseBoolNode(*req.Where, 0, &leafCount{})
		if err != nil {
			s.problem(w, 400, "VALIDATION_FAILED", "Invalid where clause.")
			return
		}
		query.Where = node
	}
	for _, f := range req.Facets {
		if !searchFacetFields[f.Field] {
			s.problem(w, 400, "VALIDATION_FAILED", "Unsupported facet field.")
			return
		}
		limit := f.Limit
		if limit == 0 {
			limit = 50
		}
		if limit < 1 || limit > 200 {
			s.problem(w, 400, "VALIDATION_FAILED", "Facet limit must be between 1 and 200.")
			return
		}
		query.Facets = append(query.Facets, FacetRequest{Field: f.Field, Limit: limit})
	}
	if len(query.Facets) > 8 {
		s.problem(w, 400, "VALIDATION_FAILED", "At most 8 facets per request.")
		return
	}
	if len(req.Sort) > 1 {
		s.problem(w, 400, "VALIDATION_FAILED", "At most one sort key in v0.")
		return
	}
	if len(req.Sort) == 1 {
		sortReq := req.Sort[0]
		// Price sorts are per currency basis (plan section 9.5). A bare
		// price sort across STARS minor units and GRAM nano-units would
		// compare incommensurable integers, so exactly one basis must be
		// selected: by the stars/gram/usd field name, by sort.currency, or
		// by a single listing.currency filter under AND clauses. The USD
		// basis compares projected price_usd_micro values only (NULL
		// excluded); native amounts are never converted at query time.
		specifiedCurrency := ""
		switch sortReq.Field {
		case "num":
			query.SortField = "num"
			if sortReq.Currency != "" {
				s.problem(w, 400, "VALIDATION_FAILED", "Sort currency applies only to price sorts.")
				return
			}
		case "listing.price.stars":
			query.SortField = "price"
			specifiedCurrency = "STARS"
		case "listing.price.gram":
			query.SortField = "price"
			specifiedCurrency = "GRAM"
		case "listing.price_native", "price":
			query.SortField = "price"
		case "listing.price_usd", "listing.price.usd":
			query.SortField = "price"
			specifiedCurrency = "USD"
		default:
			s.problem(w, 400, "VALIDATION_FAILED", "Unsupported sort field in v0.")
			return
		}
		switch sortReq.Dir {
		case "asc", "":
		case "desc":
			query.SortDesc = true
		default:
			s.problem(w, 400, "VALIDATION_FAILED", "Sort dir must be asc or desc.")
			return
		}
		if query.SortField == "price" {
			requestedCurrency := ""
			if sortReq.Currency != "" {
				currency, err := normalizePriceSortCurrency(sortReq.Currency)
				if err != nil {
					s.problem(w, 400, "VALIDATION_FAILED", "Sort currency must be STARS, GRAM or USD.")
					return
				}
				requestedCurrency = currency
			}
			switch {
			case specifiedCurrency != "" && requestedCurrency != "" && specifiedCurrency != requestedCurrency:
				s.problem(w, 400, "VALIDATION_FAILED", "Sort field and sort currency disagree.")
				return
			case specifiedCurrency != "":
				query.SortCurrency = specifiedCurrency
			case requestedCurrency != "":
				query.SortCurrency = requestedCurrency
			default:
				derived, ok := deriveSortCurrency(query.Where)
				if !ok {
					s.problem(w, 400, "VALIDATION_FAILED", "Price sort requires a single currency basis: use listing.price.stars/listing.price.gram/listing.price.usd, sort.currency, or a single listing.currency filter.")
					return
				}
				query.SortCurrency = derived
			}
		}
	}
	if req.Page != nil {
		if req.Page.Limit != 0 {
			if req.Page.Limit < 1 || req.Page.Limit > 200 {
				s.problem(w, 400, "VALIDATION_FAILED", "Page limit must be between 1 and 200.")
				return
			}
			query.Limit = req.Page.Limit
		}
		if req.Page.Cursor != nil && *req.Page.Cursor != "" {
			cursor, err := decodeSearchCursor(*req.Page.Cursor)
			if err != nil {
				s.problem(w, 400, "VALIDATION_FAILED", "Invalid cursor.")
				return
			}
			query.Cursor = cursor
		}
	}
	result, err := source.Search(r.Context(), query)
	if err != nil {
		if errors.Is(err, errSearchValidation) {
			s.problem(w, 400, "VALIDATION_FAILED", "Invalid search clause values.")
			return
		}
		if errors.Is(err, ErrNotFound) {
			s.problem(w, 404, "COLLECTION_NOT_FOUND", "Collection not found.")
			return
		}
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Search projection is unavailable.")
		return
	}
	if result.indexSeq != nil {
		// Same-snapshot checkpoint from the DB source, so the header cannot
		// describe a newer projection than the page it labels.
		w.Header().Set("Falcn-Index-Seq", strconv.FormatUint(*result.indexSeq, 10))
	} else {
		s.withIndexSeq(w, r, source)
	}
	rates := s.giftRates(r)
	rates.items(result.Items)
	for _, facet := range result.Facets {
		for _, value := range facet.Values {
			rates.floors(value.Floors)
		}
	}
	s.json(w, 200, result)
}

type leafCount struct{ n int }

// parseBoolNode parses the v0 DSL with plan limits: max 64 leaves, depth 3.
func parseBoolNode(raw json.RawMessage, depth int, counter *leafCount) (*BoolNode, error) {
	if depth > 3 {
		return nil, errSearchValidation
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || len(obj) != 1 {
		return nil, errSearchValidation
	}
	for key, value := range obj {
		switch key {
		case "and", "or":
			var children []json.RawMessage
			if err := json.Unmarshal(value, &children); err != nil || len(children) == 0 {
				return nil, errSearchValidation
			}
			node := &BoolNode{Op: key}
			for _, child := range children {
				parsed, err := parseBoolNode(child, depth+1, counter)
				if err != nil {
					return nil, err
				}
				node.Nodes = append(node.Nodes, parsed)
			}
			return node, nil
		case "not":
			parsed, err := parseBoolNode(value, depth+1, counter)
			if err != nil {
				return nil, err
			}
			return &BoolNode{Op: "not", Nodes: []*BoolNode{parsed}}, nil
		default:
			// Leaf: {field: {operator: value}}
			if !searchFields[key] {
				return nil, errSearchValidation
			}
			var ops map[string]json.RawMessage
			if err := json.Unmarshal(value, &ops); err != nil || len(ops) != 1 {
				return nil, errSearchValidation
			}
			counter.n++
			if counter.n > 64 {
				return nil, errSearchValidation
			}
			for op, rawValue := range ops {
				values, err := parseLeafValues(rawValue)
				if err != nil {
					return nil, err
				}
				switch op {
				case "eq", "ne", "in", "not_in", "exists":
					if op == "exists" && (len(values) != 1 || (values[0] != "true" && values[0] != "false")) {
						return nil, errSearchValidation
					}
				case "gte", "lte":
					if len(values) != 1 {
						return nil, errSearchValidation
					}
				case "between":
					if len(values) != 2 {
						return nil, errSearchValidation
					}
				default:
					return nil, errSearchValidation
				}
				if len(values) > 500 {
					return nil, errSearchValidation
				}
				leaf := &Leaf{Field: key, Op: op, Values: values}
				if err := validateLeafValues(leaf); err != nil {
					return nil, err
				}
				return &BoolNode{Op: "leaf", Leaf: leaf}, nil
			}
		}
	}
	return nil, errSearchValidation
}

func parseLeafValues(raw json.RawMessage) ([]string, error) {
	var single string
	if err := json.Unmarshal(raw, &single); err == nil {
		return []string{single}, nil
	}
	var boolean bool
	if err := json.Unmarshal(raw, &boolean); err == nil {
		return []string{strconv.FormatBool(boolean)}, nil
	}
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, errSearchValidation
	}
	values := make([]string, 0, len(list))
	for _, item := range list {
		var s string
		var b bool
		switch {
		case json.Unmarshal(item, &s) == nil:
			values = append(values, s)
		case json.Unmarshal(item, &b) == nil:
			values = append(values, strconv.FormatBool(b))
		default:
			return nil, errSearchValidation
		}
	}
	return values, nil
}

func validateLeafValues(leaf *Leaf) error {
	if leaf.Field == "market" {
		for _, v := range leaf.Values {
			if !events.KnownListingMarkets[v] {
				return errSearchValidation
			}
		}
	}
	if leaf.Field == "listed" {
		for _, v := range leaf.Values {
			if v != "true" && v != "false" {
				return errSearchValidation
			}
		}
	}
	if leaf.Field == "listing.currency" {
		for _, v := range leaf.Values {
			if _, err := normalizeSortCurrency(v); err != nil {
				return errSearchValidation
			}
		}
	}
	return nil
}

// normalizePriceSortCurrency canonicalizes an explicit sort basis
// (sort.currency): the two native currencies plus USD, whose basis is the
// projected price_usd_micro column. Native-basis derivation from
// listing.currency leaves keeps using normalizeSortCurrency below.
func normalizePriceSortCurrency(value string) (string, error) {
	if strings.EqualFold(strings.TrimSpace(value), "USD") {
		return "USD", nil
	}
	return normalizeSortCurrency(value)
}

// normalizeSortCurrency canonicalizes a native listing currency (a
// listing.currency filter value). Only the two projected native currencies
// are accepted; TON is the GRAM alias used elsewhere in libs/money. USD is
// rejected here: listings have no USD native currency to filter on, and a
// USD sort basis comes from the sort field/currency, not this leaf.
func normalizeSortCurrency(value string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "STARS":
		return "STARS", nil
	case "GRAM", "TON":
		return "GRAM", nil
	default:
		return "", errSearchValidation
	}
}

// deriveSortCurrency returns the single currency selected by
// listing.currency eq/in leaves reachable through AND nodes only. A leaf
// under OR/NOT does not guarantee the currency, and leaves selecting more
// than one distinct currency are ambiguous; both yield ok=false.
func deriveSortCurrency(node *BoolNode) (string, bool) {
	found := ""
	ambiguous := false
	var walk func(*BoolNode)
	walk = func(n *BoolNode) {
		if n == nil || ambiguous {
			return
		}
		switch n.Op {
		case "and":
			for _, child := range n.Nodes {
				walk(child)
			}
		case "leaf":
			if n.Leaf == nil || n.Leaf.Field != "listing.currency" {
				return
			}
			if n.Leaf.Op != "eq" && n.Leaf.Op != "in" {
				return
			}
			for _, v := range n.Leaf.Values {
				currency, err := normalizeSortCurrency(v)
				if err != nil {
					ambiguous = true
					return
				}
				if found == "" {
					found = currency
				} else if found != currency {
					ambiguous = true
					return
				}
			}
		}
	}
	walk(node)
	if ambiguous || found == "" {
		return "", false
	}
	return found, true
}

func encodeSearchCursor(sortKey string, giftID int64, num uint32) string {
	data, _ := json.Marshal([]any{sortKey, giftID, num})
	return base64.RawURLEncoding.EncodeToString(data)
}

func decodeSearchCursor(raw string) (*SearchCursor, error) {
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, err
	}
	var parts []json.RawMessage
	if err := json.Unmarshal(data, &parts); err != nil || len(parts) != 3 {
		return nil, errSearchValidation
	}
	var sortKey string
	var giftID int64
	var num uint32
	if err := json.Unmarshal(parts[0], &sortKey); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(parts[1], &giftID); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(parts[2], &num); err != nil {
		return nil, err
	}
	if giftID <= 0 || num == 0 {
		return nil, errSearchValidation
	}
	return &SearchCursor{SortKey: sortKey, GiftID: giftID, Num: num}, nil
}
