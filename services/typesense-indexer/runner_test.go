package typesenseindexer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// sliceRowSource is the in-memory RowSource fake: rows must be supplied in
// (gift_id, num) order, mirroring the DB keyset contract.
type sliceRowSource struct {
	rows []Row
}

func (s *sliceRowSource) Fetch(_ context.Context, cursor Cursor, limit int) ([]Row, Cursor, error) {
	out := []Row{}
	next := cursor
	for _, row := range s.rows {
		if cursor.Valid && (row.GiftID < cursor.GiftID || (row.GiftID == cursor.GiftID && row.Num <= cursor.Num)) {
			continue
		}
		out = append(out, row)
		next = Cursor{GiftID: row.GiftID, Num: row.Num, Valid: true}
		if len(out) >= limit {
			break
		}
	}
	return out, next, nil
}

func numberedRows(n int) []Row {
	rows := make([]Row, 0, n)
	for i := 1; i <= n; i++ {
		rows = append(rows, Row{
			Slug: fmt.Sprintf("Gift-%d", i), GiftID: 100, Num: int64(i),
			CollectionPublicID: "gift-100",
			Model:              "M", Pattern: "P", Backdrop: "B", Listed: true,
			PriceUSDMicro: int64p(int64(i) * 1000),
		})
	}
	return rows
}

type capturedRequest struct {
	method      string
	path        string
	query       string
	contentType string
	apiKey      string
	body        string
}

// fakeTypesense captures import/create calls and can be scripted to fail.
type fakeTypesense struct {
	mu              sync.Mutex
	requests        []capturedRequest
	failFirstStatus int // status for the first import attempt only (0 = never)
	alwaysStatus    int // status for every import attempt (0 = success)
	docFailures     int // when >0, first N import result lines report success:false
	createStatus    int // status for POST /collections (0 = 201)
}

func (f *fakeTypesense) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.requests = append(f.requests, capturedRequest{
			method: r.Method, path: r.URL.Path, query: r.URL.RawQuery,
			contentType: r.Header.Get("Content-Type"),
			apiKey:      r.Header.Get("X-TYPESENSE-API-KEY"),
			body:        string(body),
		})
		attempts := 0
		for _, req := range f.requests {
			if strings.Contains(req.path, "/documents/import") {
				attempts++
			}
		}
		f.mu.Unlock()

		if r.Method == http.MethodPost && r.URL.Path == "/collections" {
			status := f.createStatus
			if status == 0 {
				status = http.StatusCreated
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"name":"items"}`))
			return
		}
		if !strings.Contains(r.URL.Path, "/documents/import") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if f.alwaysStatus != 0 {
			w.WriteHeader(f.alwaysStatus)
			return
		}
		if f.failFirstStatus != 0 && attempts == 1 {
			w.WriteHeader(f.failFirstStatus)
			return
		}
		lines := strings.Count(strings.TrimSpace(string(body)), "\n") + 1
		var sb strings.Builder
		for i := 0; i < lines; i++ {
			if i < f.docFailures {
				sb.WriteString("{\"success\":false,\"error\":\"fake document failure\"}\n")
			} else {
				sb.WriteString("{\"success\":true}\n")
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(sb.String()))
	})
}

func (f *fakeTypesense) importRequests() []capturedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []capturedRequest{}
	for _, req := range f.requests {
		if strings.Contains(req.path, "/documents/import") {
			out = append(out, req)
		}
	}
	return out
}

func (f *fakeTypesense) allRequests() []capturedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]capturedRequest{}, f.requests...)
}

func newTestClient(t *testing.T, fake *fakeTypesense) (*Client, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(fake.handler())
	t.Cleanup(server.Close)
	client, err := NewClient(ClientConfig{
		BaseURL: server.URL, APIKey: "test-key", HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return client, server
}

func testRunner(source RowSource, client *Client) *Runner {
	return &Runner{
		Source: source, Client: client, RetryBackoff: time.Millisecond,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestRunnerBatchSplitting(t *testing.T) {
	fake := &fakeTypesense{}
	client, _ := newTestClient(t, fake)
	runner := testRunner(&sliceRowSource{rows: numberedRows(7)}, client)
	runner.BatchSize = 3
	stats, err := runner.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.RowsRead != 7 || stats.Documents != 7 || stats.Batches != 3 {
		t.Fatalf("stats = %+v, want rows/documents 7 in 3 batches", stats)
	}
	reqs := fake.importRequests()
	if len(reqs) != 3 {
		t.Fatalf("import requests = %d, want 3", len(reqs))
	}
	wantLines := []int{3, 3, 1}
	for i, req := range reqs {
		if got := strings.Count(strings.TrimSpace(req.body), "\n") + 1; got != wantLines[i] {
			t.Fatalf("request %d lines = %d, want %d (body %q)", i, got, wantLines[i], req.body)
		}
		if !strings.Contains(req.query, "action=upsert") || !strings.Contains(req.query, fmt.Sprintf("batch_size=%d", wantLines[i])) {
			t.Fatalf("request %d query = %q, want action=upsert&batch_size=%d", i, req.query, wantLines[i])
		}
		if req.apiKey != "test-key" {
			t.Fatalf("request %d api key header = %q", i, req.apiKey)
		}
		if !strings.HasPrefix(req.contentType, "text/plain") {
			t.Fatalf("request %d content-type = %q", i, req.contentType)
		}
	}
}

func TestRunnerRetryOnceOn500ThenSuccess(t *testing.T) {
	fake := &fakeTypesense{failFirstStatus: http.StatusInternalServerError}
	client, _ := newTestClient(t, fake)
	runner := testRunner(&sliceRowSource{rows: numberedRows(2)}, client)
	stats, err := runner.Run(context.Background())
	if err != nil {
		t.Fatalf("run after one 500 + success: %v", err)
	}
	if stats.Retries != 1 || stats.Documents != 2 {
		t.Fatalf("stats = %+v, want retries=1 documents=2", stats)
	}
	if got := len(fake.importRequests()); got != 2 {
		t.Fatalf("import attempts = %d, want 2 (initial + one retry)", got)
	}
}

func TestRunnerRetryOnceExhaustedOnPersistent500(t *testing.T) {
	fake := &fakeTypesense{alwaysStatus: http.StatusBadGateway}
	client, _ := newTestClient(t, fake)
	runner := testRunner(&sliceRowSource{rows: numberedRows(2)}, client)
	stats, err := runner.Run(context.Background())
	if err == nil {
		t.Fatal("persistent 502 must fail the run")
	}
	if status, ok := ErrorStatusCode(err); !ok || status != http.StatusBadGateway {
		t.Fatalf("err status = %d,%v (%v), want 502", status, ok, err)
	}
	if stats.Retries != 1 {
		t.Fatalf("retries = %d, want exactly 1", stats.Retries)
	}
	if got := len(fake.importRequests()); got != 2 {
		t.Fatalf("import attempts = %d, want 2 (initial + one retry, no more)", got)
	}
}

func TestRunner400FailsBatchWithoutRetry(t *testing.T) {
	fake := &fakeTypesense{alwaysStatus: http.StatusBadRequest}
	client, _ := newTestClient(t, fake)
	runner := testRunner(&sliceRowSource{rows: numberedRows(2)}, client)
	_, err := runner.Run(context.Background())
	if err == nil {
		t.Fatal("400 must fail the run")
	}
	var ce *ClientError
	if !errors.As(err, &ce) || ce.Kind != ErrKindHTTPStatus || ce.StatusCode != 400 {
		t.Fatalf("err = %v, want typed http_status 400", err)
	}
	if got := len(fake.importRequests()); got != 1 {
		t.Fatalf("import attempts = %d, want 1 (no retry on 4xx)", got)
	}
}

func TestRunnerDocumentFailuresFailBatch(t *testing.T) {
	fake := &fakeTypesense{docFailures: 1}
	client, _ := newTestClient(t, fake)
	runner := testRunner(&sliceRowSource{rows: numberedRows(2)}, client)
	_, err := runner.Run(context.Background())
	var ce *ClientError
	if !errors.As(err, &ce) || ce.Kind != ErrKindDocumentFailures || ce.FailedDocuments != 1 {
		t.Fatalf("err = %v, want document_failures with 1 failed document", err)
	}
	if got := len(fake.importRequests()); got != 1 {
		t.Fatalf("import attempts = %d, want 1 (document failures are not retried)", got)
	}
}

func TestRunnerSkipsOverflowDocuments(t *testing.T) {
	fake := &fakeTypesense{}
	client, _ := newTestClient(t, fake)
	rows := numberedRows(3)
	rows[1].PriceStarsMinor = stringp("9223372036854775808") // MaxInt64+1
	runner := testRunner(&sliceRowSource{rows: rows}, client)
	stats, err := runner.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.SkippedOverflow != 1 || stats.Documents != 2 || stats.RowsRead != 3 {
		t.Fatalf("stats = %+v, want skipped_overflow=1 documents=2 rows=3", stats)
	}
	reqs := fake.importRequests()
	if len(reqs) != 1 {
		t.Fatalf("import requests = %d, want 1", len(reqs))
	}
	if strings.Contains(reqs[0].body, "9223372036854775808") || strings.Count(strings.TrimSpace(reqs[0].body), "\n")+1 != 2 {
		t.Fatalf("overflow document leaked into import body: %q", reqs[0].body)
	}
}

func TestRunnerSkipsInvalidDocuments(t *testing.T) {
	fake := &fakeTypesense{}
	client, _ := newTestClient(t, fake)
	rows := numberedRows(2)
	rows[0].Model = ""
	runner := testRunner(&sliceRowSource{rows: rows}, client)
	stats, err := runner.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.SkippedInvalid != 1 || stats.Documents != 1 {
		t.Fatalf("stats = %+v, want skipped_invalid=1 documents=1", stats)
	}
}

func TestRunnerDryRunMakesNoNetworkCalls(t *testing.T) {
	fake := &fakeTypesense{}
	client, _ := newTestClient(t, fake)
	var out bytes.Buffer
	runner := &Runner{
		Source: &sliceRowSource{rows: numberedRows(3)}, Client: client,
		DryRun: true, DryRunOut: &out, RetryBackoff: time.Millisecond,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	stats, err := runner.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Documents != 3 || stats.RowsRead != 3 {
		t.Fatalf("stats = %+v, want documents=rows=3", stats)
	}
	if got := len(fake.allRequests()); got != 0 {
		t.Fatalf("dry-run made %d typesense requests, want 0", got)
	}
	lines := strings.Count(strings.TrimSpace(out.String()), "\n") + 1
	if lines != 3 {
		t.Fatalf("dry-run sample lines = %d, want 3 (%q)", lines, out.String())
	}
	if !strings.Contains(out.String(), `"slug":"Gift-1"`) {
		t.Fatalf("dry-run output missing sample document: %q", out.String())
	}
}

func TestRunnerLimitCapsRowsRead(t *testing.T) {
	fake := &fakeTypesense{}
	client, _ := newTestClient(t, fake)
	runner := testRunner(&sliceRowSource{rows: numberedRows(10)}, client)
	runner.BatchSize = 3
	runner.Limit = 4
	stats, err := runner.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.RowsRead != 4 || stats.Documents != 4 || stats.Batches != 2 {
		t.Fatalf("stats = %+v, want rows=documents=4 in 2 batches", stats)
	}
}

func TestRunnerCreateCollectionAnd409Tolerance(t *testing.T) {
	for _, tc := range []struct {
		name         string
		createStatus int
	}{
		{"created", 0},
		{"already exists 409 tolerated", http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeTypesense{createStatus: tc.createStatus}
			client, _ := newTestClient(t, fake)
			runner := testRunner(&sliceRowSource{rows: numberedRows(1)}, client)
			runner.CreateCollection = true
			stats, err := runner.Run(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if stats.Documents != 1 {
				t.Fatalf("stats = %+v, want 1 document imported", stats)
			}
			reqs := fake.allRequests()
			if len(reqs) != 2 || reqs[0].method != http.MethodPost || reqs[0].path != "/collections" {
				t.Fatalf("requests = %+v, want POST /collections then import", reqs)
			}
			if !strings.Contains(reqs[0].body, `"name":"items"`) || !strings.Contains(reqs[0].body, `"price_usd_micro"`) {
				t.Fatalf("create payload missing schema: %q", reqs[0].body)
			}
			if reqs[0].contentType != "application/json" {
				t.Fatalf("create content-type = %q", reqs[0].contentType)
			}
		})
	}
}

func TestRunnerConfigValidation(t *testing.T) {
	fake := &fakeTypesense{}
	client, _ := newTestClient(t, fake)
	if _, err := (&Runner{Source: &sliceRowSource{}, Client: client, BatchSize: -1}).Run(context.Background()); err == nil {
		t.Fatal("negative batch size must error")
	}
	if _, err := (&Runner{Source: &sliceRowSource{}}).Run(context.Background()); err == nil {
		t.Fatal("non-dry-run without client must error")
	}
	if _, err := (&Runner{Client: client}).Run(context.Background()); err == nil {
		t.Fatal("non-dry-run without source must error")
	}
	if _, err := (&Runner{DryRun: true, CreateCollection: true, Client: client}).Run(context.Background()); err == nil {
		t.Fatal("-create with -dry-run must error")
	}
	// Dry-run without source/client is valid (schema-only mode in the CLI).
	var out bytes.Buffer
	stats, err := (&Runner{DryRun: true, DryRunOut: &out}).Run(context.Background())
	if err != nil || stats != (Stats{}) {
		t.Fatalf("schema-only dry-run = %+v, %v; want zero stats, no error", stats, err)
	}
}

func TestClientConfigValidation(t *testing.T) {
	cases := []struct {
		name string
		cfg  ClientConfig
	}{
		{"missing api key", ClientConfig{BaseURL: "http://127.0.0.1:8108"}},
		{"missing url", ClientConfig{APIKey: "k"}},
		{"bad scheme", ClientConfig{BaseURL: "ftp://h", APIKey: "k"}},
		{"userinfo rejected", ClientConfig{BaseURL: "http://user:pass@h", APIKey: "k"}},
		{"query rejected", ClientConfig{BaseURL: "http://h/?x=1", APIKey: "k"}},
		{"bad collection", ClientConfig{BaseURL: "http://h", APIKey: "k", Collection: "bad name!"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewClient(tc.cfg); err == nil {
				t.Fatalf("config %+v must be rejected", tc.cfg)
			}
		})
	}
	client, err := NewClient(ClientConfig{BaseURL: "http://127.0.0.1:8108/", APIKey: "k"})
	if err != nil {
		t.Fatal(err)
	}
	if client.Collection() != DefaultCollection {
		t.Fatalf("default collection = %q, want %q", client.Collection(), DefaultCollection)
	}
	if client.timeout != DefaultClientTimeout {
		t.Fatalf("default timeout = %v, want %v", client.timeout, DefaultClientTimeout)
	}
}
