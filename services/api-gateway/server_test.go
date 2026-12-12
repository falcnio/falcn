package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/coverage"
)

type fixtureSource struct{ fail bool }

func (s fixtureSource) Ready(context.Context) error {
	if s.fail {
		return errors.New("private provider error including a secret")
	}
	return nil
}
func (s fixtureSource) Coverage(context.Context) (CoverageSnapshot, error) {
	issued := uint32(3)
	report, err := coverage.Calculate(time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), []coverage.Collection{{ID: "fixture", Issued: &issued, KnownNums: []uint32{1, 3, 3, 4}}})
	return CoverageSnapshot{Report: report, IndexSeq: 42, LagMS: 120}, err
}

func request(s http.Handler, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestFoundationDoesNotClaimDataReadiness(t *testing.T) {
	s := New(Options{AllowInsecureNoAuth: true})
	for path, status := range map[string]int{"/health/live": 200, "/health/ready": 503, "/v1/status": 200, "/v1/coverage": 503, "/v1/items": 503, "/v1/collections": 503} {
		w := request(s, "GET", path)
		if w.Code != status {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		if len(w.Header().Get("Lochin-Request-Id")) != 32 {
			t.Fatal("missing request identity")
		}
		if status >= 400 && w.Header().Get("Content-Type") != "application/problem+json" {
			t.Fatal("nonstandard problem response")
		}
	}
	w := request(s, "GET", "/v1/status")
	var status struct {
		Status   string
		Features map[string]bool
	}
	if err := json.Unmarshal(w.Body.Bytes(), &status); err != nil || status.Status != "degraded" || status.Features["live_ingestion"] {
		t.Fatalf("false readiness: %s", w.Body.String())
	}
}

func TestCoverageFeatureGateAndSourceFailure(t *testing.T) {
	for _, options := range []Options{
		{Coverage: fixtureSource{}, AllowInsecureNoAuth: true},
		{EnableCoverage: true, AllowInsecureNoAuth: true},
		{EnableCoverage: true, Coverage: fixtureSource{fail: true}, AllowInsecureNoAuth: true},
	} {
		w := request(New(options), "GET", "/v1/coverage")
		if w.Code != 503 || strings.Contains(w.Body.String(), "secret") || w.Header().Get("Retry-After") == "" {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	s := New(Options{EnableCoverage: true, Coverage: fixtureSource{}, AllowInsecureNoAuth: true})
	w := request(s, "GET", "/v1/coverage")
	var report coverage.Report
	if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil || w.Code != 200 || report.Totals.Known == nil || *report.Totals.Known != 2 || report.Totals.GapCount == nil || *report.Totals.GapCount != 1 || w.Header().Get("Lochin-Index-Seq") != "42" {
		t.Fatalf("%s (%v)", w.Body.String(), err)
	}
	if request(s, "GET", "/health/ready").Code != 200 {
		t.Fatal("ready projection rejected")
	}
}

func TestAPIKeyAuthAndRateLimit(t *testing.T) {
	s := New(Options{APIKeys: []string{"test-key-alpha"}, RateBurst: 2, RatePerSecond: 0.1, Items: &fakeItemSource{}})
	keyed := func(path, key string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if key != "" {
			req.Header.Set("X-API-Key", key)
		}
		s.ServeHTTP(w, req)
		return w
	}
	if w := keyed("/v1/items", ""); w.Code != 401 || strings.Contains(w.Body.String(), "test-key") {
		t.Fatalf("missing key: %d %s", w.Code, w.Body.String())
	}
	if w := keyed("/v1/items", "wrong"); w.Code != 401 {
		t.Fatalf("wrong key: %d", w.Code)
	}
	// Public routes stay open (web shell carries no data; its API calls need the key).
	if w := keyed("/", ""); w.Code != 200 {
		t.Fatalf("web root blocked: %d", w.Code)
	}
	if w := keyed("/health/live", ""); w.Code != 200 {
		t.Fatalf("liveness blocked: %d", w.Code)
	}
	if w := keyed("/v1/schema", ""); w.Code != 200 {
		t.Fatalf("schema blocked: %d", w.Code)
	}
	// Burst of 2 passes, third immediate request is rate limited.
	if w := keyed("/v1/items", "test-key-alpha"); w.Code != 200 {
		t.Fatalf("first keyed: %d %s", w.Code, w.Body.String())
	}
	if w := keyed("/v1/items", "test-key-alpha"); w.Code != 200 {
		t.Fatalf("second keyed: %d", w.Code)
	}
	w := keyed("/v1/items", "test-key-alpha")
	if w.Code != 429 || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "RATE_LIMITED") {
		t.Fatalf("rate limited: %d %s", w.Code, w.Body.String())
	}
}

func TestAuthDeniesDataRoutesWhenNoKeysConfigured(t *testing.T) {
	// Default (no keys, no opt-out): data routes deny, public routes open.
	denied := New(Options{Items: &fakeItemSource{}})
	for _, path := range []string{"/v1/items", "/v1/status", "/v1/coverage", "/metrics", "/v1/collections"} {
		if w := request(denied, "GET", path); w.Code != 401 || !strings.Contains(w.Body.String(), "UNAUTHORIZED") {
			t.Fatalf("deny-by-default %s: %d %s", path, w.Code, w.Body.String())
		}
	}
	for _, path := range []string{"/", "/health/live", "/v1/schema"} {
		if w := request(denied, "GET", path); w.Code != 200 {
			t.Fatalf("public route %s blocked: %d", path, w.Code)
		}
	}
	// Explicit dev opt-out serves data routes unauthenticated.
	open := New(Options{Items: &fakeItemSource{}, AllowInsecureNoAuth: true})
	if w := request(open, "GET", "/v1/items"); w.Code != 200 {
		t.Fatalf("opt-out items: %d %s", w.Code, w.Body.String())
	}
	// With keys configured, /metrics and /v1/status require a key (no
	// silent exemption) and pass with one.
	keyed := New(Options{Items: &fakeItemSource{}, APIKeys: []string{"status-key"}, RateBurst: 20})
	for _, path := range []string{"/metrics", "/v1/status"} {
		if w := request(keyed, "GET", path); w.Code != 401 {
			t.Fatalf("keyed %s without key: %d", path, w.Code)
		}
		for _, method := range []string{"GET"} {
			req := httptest.NewRequest(method, path, nil)
			req.Header.Set("X-API-Key", "status-key")
			w := httptest.NewRecorder()
			keyed.ServeHTTP(w, req)
			if w.Code != 200 {
				t.Fatalf("keyed %s with key: %d %s", path, w.Code, w.Body.String())
			}
		}
	}
}

func TestWebAppRootServesEmbeddedPage(t *testing.T) {
	s := New(Options{})
	w := request(s, "GET", "/")
	if w.Code != 200 || w.Header().Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(w.Body.String(), "Lochin") || !strings.Contains(w.Body.String(), "/v1/collections") {
		t.Fatalf("web root: %d %s", w.Code, strings.TrimSpace(w.Body.String())[:80])
	}
}

func TestSchemaConditionalRequestsAndMethods(t *testing.T) {
	s := New(Options{AllowInsecureNoAuth: true})
	w := request(s, "GET", "/v1/schema")
	if !json.Valid(w.Body.Bytes()) || w.Header().Get("ETag") == "" {
		t.Fatal("invalid schema")
	}
	for _, tag := range []string{w.Header().Get("ETag"), "W/" + w.Header().Get("ETag"), `"old", ` + w.Header().Get("ETag"), "*"} {
		r := httptest.NewRequest("GET", "/v1/schema", nil)
		r.Header.Set("If-None-Match", tag)
		conditional := httptest.NewRecorder()
		s.ServeHTTP(conditional, r)
		if conditional.Code != 304 || conditional.Body.Len() != 0 {
			t.Fatal("conditional request failed")
		}
	}
	w = request(s, "POST", "/v1/status")
	if w.Code != 405 || w.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("%d: %s", w.Code, w.Body.String())
	}
}

func TestConcurrentMetricsHaveBoundedLabels(t *testing.T) {
	s := New(Options{AllowInsecureNoAuth: true})
	var group sync.WaitGroup
	for i := 0; i < 20; i++ {
		group.Go(func() { request(s, "GET", "/health/live"); request(s, "GET", "/unknown-private-user-id") })
	}
	group.Wait()
	w := request(s, "GET", "/metrics")
	if strings.Contains(w.Body.String(), "unknown-private-user-id") || !strings.Contains(w.Body.String(), `route="GET /health/live",status="200"} 20`) {
		t.Fatalf("unsafe or incorrect metrics: %s", w.Body.String())
	}
}

func TestBodylessHeadOverHTTP(t *testing.T) {
	server := httptest.NewServer(New(Options{AllowInsecureNoAuth: true}))
	defer server.Close()
	resp, err := server.Client().Head(server.URL + "/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var buf [1]byte
	if n, _ := resp.Body.Read(buf[:]); n != 0 || resp.StatusCode != 200 {
		t.Fatal("HEAD returned a body")
	}
}

func BenchmarkLiveness(b *testing.B) {
	s := New(Options{})
	b.ReportAllocs()
	for b.Loop() {
		request(s, "GET", "/health/live")
	}
}
