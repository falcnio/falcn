package gateway

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/lochin-app/lochin/libs/events"
)

// SearchQuery is the parsed v0 search DSL (plan section 9.3 subset):
// boolean and/or/not over leaf clauses on collection, model, pattern,
// backdrop, listed, market and listing.price_native ranges.
type SearchQuery struct {
	Where     *BoolNode
	Facets    []FacetRequest
	SortField string // "", "num", "price"
	SortDesc  bool
	Limit     int
	Cursor    *SearchCursor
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
}

// SearchSource is implemented by the same backing store as ItemSource.
type SearchSource interface {
	Search(context.Context, SearchQuery) (SearchResult, error)
}

var errSearchValidation = errors.New("invalid search request")

var searchFields = map[string]bool{
	"collection": true, "model": true, "pattern": true, "backdrop": true,
	"listed": true, "market": true, "listing.price_native": true, "num": true,
}

var searchFacetFields = map[string]bool{
	"model": true, "pattern": true, "backdrop": true, "market": true, "collection": true,
}

type searchRequestJSON struct {
	Where  *json.RawMessage `json:"where"`
	Facets []struct {
		Field string `json:"field"`
		Limit int    `json:"limit"`
	} `json:"facets"`
	Sort []struct {
		Field string `json:"field"`
		Dir   string `json:"dir"`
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
	query := SearchQuery{Limit: 50}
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
		switch req.Sort[0].Field {
		case "num":
			query.SortField = "num"
		case "listing.price_usd", "listing.price_native", "price":
			query.SortField = "price"
		default:
			s.problem(w, 400, "VALIDATION_FAILED", "Unsupported sort field in v0.")
			return
		}
		switch req.Sort[0].Dir {
		case "asc", "":
		case "desc":
			query.SortDesc = true
		default:
			s.problem(w, 400, "VALIDATION_FAILED", "Sort dir must be asc or desc.")
			return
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
	s.withIndexSeq(w, r, source)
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
	return nil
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
