package gateway

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Bounded Typesense HTTP client for the ADR 0030 MVP stopgap adapter.
//
// Scope/evidence rules (see docs/verification/2026-12-12-phase1-typesense-adapter.md):
//   - Search uses GET /collections/{name}/documents/search with the query
//     parameter shapes evidenced by ops/bench_typesense.py Q1-Q4 (q,
//     query_by, filter_by, facet_by, per_page, max_facet_values, sort_by).
//     The multi_search endpoint and POST search are not used: the bench
//     harness never exercises them.
//   - Ping uses GET /collections/{name}, the same info call the bench
//     harness uses after import. No /health endpoint is assumed.
//   - The API key is supplied by the caller (cmd/gateway reads it from an
//     external file named by LOCHIN_TYPESENSE_API_KEY_FILE) and is only ever
//     placed in the X-TYPESENSE-API-KEY header. It is never logged and never
//     included in error strings.
//   - No retries: one bounded attempt per call. A 429/5xx therefore surfaces
//     as a typed unavailable-style error and the handler returns the existing
//     503 SOURCE_UNAVAILABLE. (The bench harness retries idempotent calls;
//     the gateway deliberately does not inherit that policy.)
//   - No redirects are followed (a redirect could leak the API-key header to
//     a different origin), response bodies are capped, and the transport is
//     per-client (no proxy from the environment, system TLS roots).

const (
	typesenseDefaultCollection   = "items"
	typesenseDefaultTimeout      = 5 * time.Second
	typesenseMaxResponseBytes    = 1 << 20
	typesenseSearchQueryBy       = "slug"
	typesenseFilterJoin          = " && "
	typesensePriceUSDField       = "price_usd_micro"
	typesensePriceUSDNonNegative = "price_usd_micro:>=0"
)

// TypesenseErrorKind classifies a Typesense failure without exposing the
// API key, request, or response body.
type TypesenseErrorKind string

const (
	// TypesenseErrUnavailable: transport failure (dial, connection reset,
	// DNS, TLS handshake) before a usable HTTP response.
	TypesenseErrUnavailable TypesenseErrorKind = "unavailable"
	// TypesenseErrTimeout: the per-client timeout or caller context deadline
	// expired before a usable response.
	TypesenseErrTimeout TypesenseErrorKind = "timeout"
	// TypesenseErrHTTPStatus: Typesense answered with a non-200 status.
	// StatusCode carries the class (429 rate-limited, 5xx server, 4xx
	// request/config mismatch against the deployed collection schema).
	TypesenseErrHTTPStatus TypesenseErrorKind = "http_status"
	// TypesenseErrDecode: a 200 response whose body was unreadable, oversized,
	// or did not match the expected search-response shape.
	TypesenseErrDecode TypesenseErrorKind = "decode"
)

// TypesenseError is the only error type the client returns (wrapped errors
// remain reachable via Unwrap for timeout/deadline checks).
type TypesenseError struct {
	Kind       TypesenseErrorKind
	StatusCode int // set only for Kind == TypesenseErrHTTPStatus
	Err        error
}

func (e *TypesenseError) Error() string {
	if e.Kind == TypesenseErrHTTPStatus {
		return fmt.Sprintf("typesense: http status %d", e.StatusCode)
	}
	return "typesense: " + string(e.Kind)
}

func (e *TypesenseError) Unwrap() error { return e.Err }

// TypesenseErrorKindOf reports the kind of the first *TypesenseError in err's
// chain, for startup logging and tests.
func TypesenseErrorKindOf(err error) (TypesenseErrorKind, bool) {
	var tsErr *TypesenseError
	if errors.As(err, &tsErr) {
		return tsErr.Kind, true
	}
	return "", false
}

// TypesenseConfig configures a TypesenseClient. BaseURL may carry a path
// prefix (trimmed of trailing slashes) but no userinfo, query, or fragment:
// credentials belong in APIKey, never in the URL. Collection defaults to
// "items" when empty. Timeout defaults to 5s when zero; it mirrors the
// gateway's DB queryTimeout bound.
type TypesenseConfig struct {
	BaseURL    string
	APIKey     string
	Collection string
	Timeout    time.Duration
	// HTTPClient, when non-nil, is used verbatim (tests inject an httptest
	// client). When nil a bounded per-client transport is constructed.
	HTTPClient *http.Client
}

// TypesenseClient is a bounded, single-collection Typesense search client.
type TypesenseClient struct {
	baseURL    string
	apiKey     string
	collection string
	timeout    time.Duration
	httpClient *http.Client
}

func NewTypesenseClient(cfg TypesenseConfig) (*TypesenseClient, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("typesense: API key is required (configure LOCHIN_TYPESENSE_API_KEY_FILE)")
	}
	parsed, err := url.Parse(strings.TrimSpace(cfg.BaseURL))
	if err != nil {
		return nil, fmt.Errorf("typesense: invalid base URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, errors.New("typesense: base URL scheme must be http or https")
	}
	if parsed.Host == "" {
		return nil, errors.New("typesense: base URL must include a host")
	}
	if parsed.User != nil {
		return nil, errors.New("typesense: base URL must not contain userinfo; use the API key file instead")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("typesense: base URL must not contain a query or fragment")
	}
	collection := strings.TrimSpace(cfg.Collection)
	if collection == "" {
		collection = typesenseDefaultCollection
	}
	if !validTypesenseCollectionName(collection) {
		return nil, errors.New("typesense: invalid collection name")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = typesenseDefaultTimeout
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = newTypesenseHTTPClient(timeout)
	}
	return &TypesenseClient{
		baseURL:    strings.TrimRight(parsed.String(), "/"),
		apiKey:     cfg.APIKey,
		collection: collection,
		timeout:    timeout,
		httpClient: httpClient,
	}, nil
}

func validTypesenseCollectionName(name string) bool {
	if name == "" || len(name) > 128 {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

func newTypesenseHTTPClient(timeout time.Duration) *http.Client {
	transport := &http.Transport{
		Proxy: nil, // never send the API-key header via an environment proxy
		DialContext: (&net.Dialer{
			Timeout:   2 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12}, //nolint:gosec // system roots, verified; floor only
		TLSHandshakeTimeout: 2 * time.Second,
		MaxIdleConns:        10,
		MaxIdleConnsPerHost: 10,
		IdleConnTimeout:     90 * time.Second,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse // surface 3xx as a typed HTTP-status error
		},
	}
}

// tsSearchParams is the subset of the evidenced search query shapes the
// adapter emits. Empty fields are omitted from the query string.
type tsSearchParams struct {
	FilterBy         string
	FacetBy          string
	SortBy           string
	PerPage          int
	MaxFacetValues   int
	IncludeFacetBy   bool
	IncludeSortBy    bool
	IncludePerPage   bool
	IncludeMaxFacets bool
}

// tsFacetCountValue tolerates a facet value encoded either as a JSON string
// or as a JSON number (integer facet fields such as collection).
type tsFacetCountValue struct {
	Value string `json:"value"` // unused; see UnmarshalJSON
	raw   json.RawMessage
	count int
	Count int `json:"count"`
}

func (v *tsFacetCountValue) UnmarshalJSON(data []byte) error {
	var wire struct {
		Value json.RawMessage `json:"value"`
		Count int             `json:"count"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	v.raw = wire.Value
	v.Count = wire.Count
	if len(wire.Value) == 0 {
		v.Value = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(wire.Value, &s); err == nil {
		v.Value = s
		return nil
	}
	// Numeric (or other scalar) facet values keep their literal text.
	v.Value = string(wire.Value)
	return nil
}

type tsFacetCount struct {
	FieldName string
	Counts    []tsFacetCountValue
}

func (f *tsFacetCount) UnmarshalJSON(data []byte) error {
	var wire struct {
		FieldName string              `json:"field_name"`
		Counts    []tsFacetCountValue `json:"counts"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	f.FieldName = wire.FieldName
	f.Counts = wire.Counts
	return nil
}

type tsSearchHit struct {
	Document struct {
		Slug string `json:"slug"`
	} `json:"document"`
}

// tsSearchResponse is the decode shape for search responses. Found is a
// pointer so a missing field is a decode error rather than a silent zero
// total. Only bench-evidenced fields (found, hits[].document) plus
// facet_counts (named by the Phase 1 adapter task) are decoded; grouped_hits
// is deliberately not decoded because facet floors are not fabricated (see
// the adapter).
type tsSearchResponse struct {
	Found       *int           `json:"found"`
	Hits        []tsSearchHit  `json:"hits"`
	FacetCounts []tsFacetCount `json:"facet_counts"`
}

// search issues one GET search against the configured collection.
func (c *TypesenseClient) search(ctx context.Context, params tsSearchParams) (*tsSearchResponse, error) {
	query := url.Values{}
	query.Set("q", "*")
	query.Set("query_by", typesenseSearchQueryBy)
	if params.FilterBy != "" {
		query.Set("filter_by", params.FilterBy)
	}
	if params.IncludeFacetBy && params.FacetBy != "" {
		query.Set("facet_by", params.FacetBy)
	}
	if params.IncludeSortBy && params.SortBy != "" {
		query.Set("sort_by", params.SortBy)
	}
	if params.IncludePerPage {
		query.Set("per_page", fmt.Sprint(params.PerPage))
	}
	if params.IncludeMaxFacets && params.MaxFacetValues > 0 {
		query.Set("max_facet_values", fmt.Sprint(params.MaxFacetValues))
	}
	path := "/collections/" + url.PathEscape(c.collection) + "/documents/search"
	body, err := c.doGET(ctx, path, query)
	if err != nil {
		return nil, err
	}
	var response tsSearchResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, &TypesenseError{Kind: TypesenseErrDecode, Err: err}
	}
	if response.Found == nil {
		return nil, &TypesenseError{Kind: TypesenseErrDecode, Err: errors.New("missing found")}
	}
	if *response.Found < 0 {
		return nil, &TypesenseError{Kind: TypesenseErrDecode, Err: errors.New("negative found")}
	}
	return &response, nil
}

// ping verifies the configured collection is reachable (GET collection info,
// the call the bench harness uses to read num_documents). The body is
// discarded (bounded); only reachability and status matter here.
func (c *TypesenseClient) ping(ctx context.Context) error {
	path := "/collections/" + url.PathEscape(c.collection)
	_, err := c.doGET(ctx, path, nil)
	return err
}

func (c *TypesenseClient) doGET(ctx context.Context, path string, query url.Values) ([]byte, error) {
	endpoint := c.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, &TypesenseError{Kind: TypesenseErrUnavailable, Err: err}
	}
	req.Header.Set("X-TYPESENSE-API-KEY", c.apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, &TypesenseError{Kind: classifyTypesenseTransportError(err), Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, &TypesenseError{Kind: TypesenseErrHTTPStatus, StatusCode: resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, typesenseMaxResponseBytes+1))
	if err != nil {
		return nil, &TypesenseError{Kind: TypesenseErrDecode, Err: err}
	}
	if len(body) > typesenseMaxResponseBytes {
		return nil, &TypesenseError{Kind: TypesenseErrDecode, Err: errors.New("response exceeds size cap")}
	}
	return body, nil
}

func classifyTypesenseTransportError(err error) TypesenseErrorKind {
	if errors.Is(err, context.DeadlineExceeded) {
		return TypesenseErrTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return TypesenseErrTimeout
	}
	return TypesenseErrUnavailable
}
