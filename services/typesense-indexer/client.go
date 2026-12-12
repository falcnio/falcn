package typesenseindexer

import (
	"bytes"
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

// Minimal Typesense import client for the stopgap indexer.
//
// The gateway's typesense_client.go cannot be reused here: it lives in
// package gateway with unexported search/ping methods and has no import
// operation at all. This client follows the same discipline as the gateway
// client instead: caller-supplied API key from an external file only (sent
// solely as X-TYPESENSE-API-KEY, never logged, never in error strings),
// per-client transport with no environment proxy, TLS >= 1.2 with system
// roots, no redirect following (a redirect could leak the key header), and
// capped request/response bodies.
//
// Import shape is the one evidenced by ops/bench_typesense.py:
// POST /collections/{name}/documents/import?action=upsert&batch_size=N with
// a raw NDJSON body (Content-Type: text/plain; charset=utf-8), never
// multipart and never a whole-projection body -- the runner sends one
// bounded batch per request, which is the chunked-import lesson from
// docs/verification/2026-12-12-typesense-12m.md applied at indexer scale.
// Unlike the gateway search client (one attempt, mapped to 503), the
// runner retries a batch ONCE on HTTP 429/5xx; see runner.go.

const (
	// DefaultClientTimeout bounds one import/create request. It mirrors
	// the bench harness's 120 s per-request timeout (ops/bench_typesense.py
	// TIMEOUT_S), not the gateway's 5 s search bound: importing a batch is
	// a bulk write, not an interactive query.
	DefaultClientTimeout = 120 * time.Second

	defaultMaxResponseBytes = 16 << 20
	maxRequestBytes         = 32 << 20
)

// ErrorKind classifies a client failure without exposing the API key,
// request, or response body.
type ErrorKind string

const (
	ErrKindUnavailable ErrorKind = "unavailable" // transport failure, no usable response
	ErrKindTimeout     ErrorKind = "timeout"     // per-client timeout / context deadline
	ErrKindHTTPStatus  ErrorKind = "http_status" // non-success HTTP status (StatusCode set)
	ErrKindDecode      ErrorKind = "decode"      // oversized/malformed/unexpected response body
	// ErrKindDocumentFailures: HTTP 200 import whose per-document lines
	// report failures (FailedDocuments set).
	ErrKindDocumentFailures ErrorKind = "document_failures"
)

// ClientError is the only error type the client returns.
type ClientError struct {
	Kind            ErrorKind
	StatusCode      int // set only for ErrKindHTTPStatus
	FailedDocuments int // set only for ErrKindDocumentFailures
	Err             error
}

func (e *ClientError) Error() string {
	switch e.Kind {
	case ErrKindHTTPStatus:
		return fmt.Sprintf("typesense-indexer: http status %d", e.StatusCode)
	case ErrKindDocumentFailures:
		return fmt.Sprintf("typesense-indexer: %d imported documents failed", e.FailedDocuments)
	default:
		return "typesense-indexer: " + string(e.Kind)
	}
}

func (e *ClientError) Unwrap() error { return e.Err }

// ErrorStatusCode returns the HTTP status carried by a *ClientError.
func ErrorStatusCode(err error) (int, bool) {
	var ce *ClientError
	if errors.As(err, &ce) && ce.Kind == ErrKindHTTPStatus {
		return ce.StatusCode, true
	}
	return 0, false
}

// IsRetryable reports whether err is an HTTP 429 or 5xx status -- the only
// failures the runner retries (once, per batch).
func IsRetryable(err error) bool {
	status, ok := ErrorStatusCode(err)
	return ok && (status == http.StatusTooManyRequests || status >= 500)
}

// ClientConfig configures a Client. BaseURL may carry a path prefix
// (trailing slashes trimmed) but no userinfo, query, or fragment --
// credentials belong in APIKey, never in the URL. Collection defaults to
// DefaultCollection ("items", matching the gateway) when empty. Timeout
// defaults to DefaultClientTimeout when zero.
type ClientConfig struct {
	BaseURL    string
	APIKey     string
	Collection string
	Timeout    time.Duration
	// HTTPClient, when non-nil, is used verbatim (tests inject an httptest
	// client). When nil a bounded per-client transport is constructed.
	HTTPClient *http.Client
	// MaxResponseBytes caps a response body (default 16 MiB). Import
	// responses carry one small JSON line per document, so the cap scales
	// with batch size; oversized bodies are a decode error, never a
	// silent truncation.
	MaxResponseBytes int64
}

// Client is a bounded, single-collection Typesense import client.
type Client struct {
	baseURL          string
	apiKey           string
	collection       string
	timeout          time.Duration
	httpClient       *http.Client
	maxResponseBytes int64
}

// NewClient validates cfg the same way the gateway search client does.
func NewClient(cfg ClientConfig) (*Client, error) {
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("typesense-indexer: API key is required (configure LOCHIN_TYPESENSE_API_KEY_FILE)")
	}
	parsed, err := url.Parse(strings.TrimSpace(cfg.BaseURL))
	if err != nil {
		return nil, fmt.Errorf("typesense-indexer: invalid base URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, errors.New("typesense-indexer: base URL scheme must be http or https")
	}
	if parsed.Host == "" {
		return nil, errors.New("typesense-indexer: base URL must include a host")
	}
	if parsed.User != nil {
		return nil, errors.New("typesense-indexer: base URL must not contain userinfo; use the API key file instead")
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("typesense-indexer: base URL must not contain a query or fragment")
	}
	collection := strings.TrimSpace(cfg.Collection)
	if collection == "" {
		collection = DefaultCollection
	}
	if !ValidCollectionName(collection) {
		return nil, errors.New("typesense-indexer: invalid collection name")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultClientTimeout
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = newHTTPClient(timeout)
	}
	maxResp := cfg.MaxResponseBytes
	if maxResp <= 0 {
		maxResp = defaultMaxResponseBytes
	}
	return &Client{
		baseURL:          strings.TrimRight(parsed.String(), "/"),
		apiKey:           cfg.APIKey,
		collection:       collection,
		timeout:          timeout,
		httpClient:       httpClient,
		maxResponseBytes: maxResp,
	}, nil
}

// Collection returns the configured collection name.
func (c *Client) Collection() string { return c.collection }

// Schema returns the collection schema this client will create/import into.
func (c *Client) Schema() CollectionSchema { return CollectionSchemaFor(c.collection) }

func newHTTPClient(timeout time.Duration) *http.Client {
	transport := &http.Transport{
		Proxy: nil, // never send the API-key header via an environment proxy
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12}, //nolint:gosec // system roots, verified; floor only
		TLSHandshakeTimeout: 5 * time.Second,
		MaxIdleConns:        5,
		MaxIdleConnsPerHost: 5,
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

// ImportDocuments upserts docs as one NDJSON batch
// (POST .../documents/import?action=upsert&batch_size=N). An HTTP 200
// whose per-document lines report any failure is an error: a partially
// applied batch is never reported as success.
func (c *Client) ImportDocuments(ctx context.Context, docs []Document) error {
	if len(docs) == 0 {
		return errors.New("typesense-indexer: import requires at least one document")
	}
	var body bytes.Buffer
	for i := range docs {
		line, err := json.Marshal(docs[i])
		if err != nil {
			return &ClientError{Kind: ErrKindDecode, Err: err}
		}
		body.Write(line)
		body.WriteByte('\n')
		if body.Len() > maxRequestBytes {
			return &ClientError{Kind: ErrKindDecode, Err: errors.New("import batch exceeds request size cap; lower -batch")}
		}
	}
	path := "/collections/" + url.PathEscape(c.collection) + "/documents/import?action=upsert&batch_size=" + fmt.Sprint(len(docs))
	status, respBody, err := c.do(ctx, http.MethodPost, path, "text/plain; charset=utf-8", body.Bytes())
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return &ClientError{Kind: ErrKindHTTPStatus, StatusCode: status}
	}
	return checkImportResult(respBody, len(docs))
}

// checkImportResult validates the per-document success lines of an import
// response (the bench harness counts '"success":false' lines the same
// way). Every line must decode and report success; the line count must
// equal the number of documents sent.
func checkImportResult(body []byte, sent int) error {
	lines := 0
	failed := 0
	for _, line := range bytes.Split(body, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		lines++
		var result struct {
			Success *bool `json:"success"`
		}
		if err := json.Unmarshal(line, &result); err != nil {
			return &ClientError{Kind: ErrKindDecode, Err: err}
		}
		if result.Success == nil {
			return &ClientError{Kind: ErrKindDecode, Err: errors.New("import result line missing success")}
		}
		if !*result.Success {
			failed++
		}
	}
	if lines != sent {
		return &ClientError{Kind: ErrKindDecode, Err: fmt.Errorf("import result has %d lines for %d documents", lines, sent)}
	}
	if failed > 0 {
		return &ClientError{Kind: ErrKindDocumentFailures, FailedDocuments: failed}
	}
	return nil
}

// CreateCollection creates the configured collection with Schema().
// Endpoint/payload: POST /collections with {"name":..., "fields":[...]},
// the exact shape evidenced by ops/bench_typesense.py (schema dict +
// request("POST", "/collections", schema)). A 409 (already exists) is
// returned as a typed HTTP-status error; the runner treats it as success
// so -create is idempotent. ASSUMPTION: create semantics beyond the bench
// shape (e.g. a PUT /collections/{name} variant) are unverified against a
// live server in this lane; creation is therefore behind the -create flag
// and a schema mismatch on an existing collection surfaces as typed
// import errors, never silently different data.
func (c *Client) CreateCollection(ctx context.Context) error {
	payload, err := json.Marshal(c.Schema())
	if err != nil {
		return &ClientError{Kind: ErrKindDecode, Err: err}
	}
	status, _, err := c.do(ctx, http.MethodPost, "/collections", "application/json", payload)
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return &ClientError{Kind: ErrKindHTTPStatus, StatusCode: status}
	}
	return nil
}

// do performs one bounded request and returns status + capped body.
// Transport failures are typed; HTTP statuses are returned to the caller
// to classify (including 3xx, which is never followed).
func (c *Client) do(ctx context.Context, method, path, contentType string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, &ClientError{Kind: ErrKindUnavailable, Err: err}
	}
	req.Header.Set("X-TYPESENSE-API-KEY", c.apiKey)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, &ClientError{Kind: classifyTransportError(err), Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && (resp.StatusCode < 200 || resp.StatusCode >= 300) {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return resp.StatusCode, nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, c.maxResponseBytes+1))
	if err != nil {
		return 0, nil, &ClientError{Kind: ErrKindDecode, Err: err}
	}
	if int64(len(data)) > c.maxResponseBytes {
		return 0, nil, &ClientError{Kind: ErrKindDecode, Err: errors.New("response exceeds size cap")}
	}
	return resp.StatusCode, data, nil
}

func classifyTransportError(err error) ErrorKind {
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrKindTimeout
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return ErrKindTimeout
	}
	return ErrKindUnavailable
}
