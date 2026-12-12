package fxingest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func tickArrayJSON(source, rate string) string {
	return fmt.Sprintf(`[{"currency":"GRAM","usd_micro_per_major_unit":%q,"observed_at":"2026-12-12T12:00:00Z","source":%q}]`, rate, source)
}

func TestHTTPFeedFetchOKAndAuthHeader(t *testing.T) {
	var gotAuth, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("X-Feed-Key")
		gotAccept = r.Header.Get("Accept")
		_, _ = io.WriteString(w, tickArrayJSON("feed-a", "1950000"))
	}))
	defer srv.Close()

	feed, err := NewHTTPFeedSource(srv.URL, HTTPFeedConfig{
		AuthHeader: "X-Feed-Key",
		AuthValue:  "test-token-123",
	})
	if err != nil {
		t.Fatal(err)
	}
	ticks, err := feed.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ticks) != 1 || ticks[0].UsdMicroPerMajorUnit != "1950000" {
		t.Fatalf("ticks = %+v", ticks)
	}
	if gotAuth != "test-token-123" {
		t.Fatalf("auth header = %q, want the env-supplied value", gotAuth)
	}
	if gotAccept != "application/json" {
		t.Fatalf("accept = %q", gotAccept)
	}
	// The secret must not ride along in any error the package returns.
	if _, err := NewHTTPFeedSource(srv.URL, HTTPFeedConfig{AuthHeader: "X-Feed-Key"}); err == nil ||
		strings.Contains(err.Error(), "test-token-123") {
		t.Fatalf("half-set auth pair err = %v", err)
	}
}

func TestHTTPFeedRefusesRedirectsStatusAndOversize(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[]`)
	})
	mux.HandleFunc("/redir", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/ok", http.StatusFound)
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "upstream secret detail")
	})
	mux.HandleFunc("/big", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, strings.Repeat("x", 4096))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	cases := []struct {
		name string
		path string
		cfg  HTTPFeedConfig
		want error
		kind string
	}{
		{"redirect refused, not followed", "/redir", HTTPFeedConfig{}, ErrFeedRedirect, "feed_redirect"},
		{"non-200 status", "/status", HTTPFeedConfig{}, ErrFeedStatus, "feed_status"},
		{"response over cap", "/big", HTTPFeedConfig{MaxBytes: 1024}, ErrFeedTooLarge, "feed_too_large"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			feed, err := NewHTTPFeedSource(srv.URL+tc.path, tc.cfg)
			if err != nil {
				t.Fatal(err)
			}
			_, err = feed.Fetch(context.Background())
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if got := ErrorKind(err); got != tc.kind {
				t.Fatalf("kind = %q, want %q", got, tc.kind)
			}
			if strings.Contains(err.Error(), "upstream secret") || strings.Contains(err.Error(), srv.URL) {
				t.Fatalf("err leaked upstream/URL detail: %v", err)
			}
		})
	}

	// Empty tick array is a valid (empty) snapshot.
	feed, err := NewHTTPFeedSource(srv.URL+"/ok", HTTPFeedConfig{})
	if err != nil {
		t.Fatal(err)
	}
	ticks, err := feed.Fetch(context.Background())
	if err != nil || len(ticks) != 0 {
		t.Fatalf("empty snapshot: ticks=%v err=%v", ticks, err)
	}
}

func TestHTTPFeedTimeoutKind(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(500 * time.Millisecond):
		case <-r.Context().Done():
			return
		}
		_, _ = io.WriteString(w, `[]`)
	}))
	defer srv.Close()
	feed, err := NewHTTPFeedSource(srv.URL, HTTPFeedConfig{Timeout: 25 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	_, err = feed.Fetch(context.Background())
	if !errors.Is(err, ErrFeedTimeout) {
		t.Fatalf("err = %v, want ErrFeedTimeout", err)
	}
	if got := ErrorKind(err); got != "feed_timeout" {
		t.Fatalf("kind = %q, want feed_timeout", got)
	}
	if strings.Contains(err.Error(), srv.URL) {
		t.Fatalf("timeout err leaked URL: %v", err)
	}
}

func TestHTTPFeedInvalidPayloadWholeSnapshot(t *testing.T) {
	bodies := map[string]string{
		"rates object shape":    `{"rates":{"EUR":"1.08"}}`,
		"null":                  `null`,
		"one bad element":       `[{"currency":"GRAM","usd_micro_per_major_unit":"100","observed_at":"2026-12-12T12:00:00Z","source":"feed-a"},{"currency":"GRAM","usd_micro_per_major_unit":100,"observed_at":"2026-12-12T12:00:00Z","source":"feed-b"}]`,
		"unknown field element": `[{"currency":"GRAM","usd_micro_per_major_unit":"100","observed_at":"2026-12-12T12:00:00Z","source":"feed-a","provider":"x"}]`,
		"trailing data":         `[] []`,
		"not json":              `hello`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = io.WriteString(w, body)
			}))
			defer srv.Close()
			feed, err := NewHTTPFeedSource(srv.URL, HTTPFeedConfig{})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := feed.Fetch(context.Background()); !errors.Is(err, ErrFeedInvalid) {
				t.Fatalf("err = %v, want ErrFeedInvalid", err)
			}
		})
	}
}

func TestParseFeedURLsAndAuthFromEnv(t *testing.T) {
	urls, err := ParseFeedURLs(" https://a.example/fx , http://b.example/fx?x=1 ")
	if err != nil || len(urls) != 2 {
		t.Fatalf("urls=%v err=%v", urls, err)
	}
	for _, raw := range []string{
		"",
		"   ",
		"https://a.example/fx,,https://b.example/fx",
		"https://a.example/fx,https://a.example/fx",         // duplicate
		"ftp://a.example/fx",                                // scheme
		"https://user:pass@a.example/fx",                    // userinfo credentials in URL
		"https://a.example/fx#frag",                         // fragment
		"/relative/path",                                    // no scheme/host
		"https://a.example/fx,https://b.example/fx,notaurl", // garbage entry
	} {
		if _, err := ParseFeedURLs(raw); !errors.Is(err, ErrFeedConfig) {
			t.Fatalf("ParseFeedURLs(%q) err=%v, want ErrFeedConfig", raw, err)
		}
	}
	// Auth pair: both or neither, and errors never carry the value.
	getenv := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	if _, _, err := AuthFromEnv(getenv(map[string]string{EnvFeedAuthHeader: "Authorization"})); !errors.Is(err, ErrFeedConfig) {
		t.Fatalf("header-only auth err=%v", err)
	}
	h, v, err := AuthFromEnv(getenv(map[string]string{
		EnvFeedAuthHeader: "Authorization", EnvFeedAuthValue: "Bearer sekrit",
	}))
	if err != nil || h != "Authorization" || v != "Bearer sekrit" {
		t.Fatalf("auth=%q/%q err=%v", h, v, err)
	}
	if _, _, err := AuthFromEnv(getenv(map[string]string{
		EnvFeedAuthHeader: "Bad Header", EnvFeedAuthValue: "x",
	})); !errors.Is(err, ErrFeedConfig) {
		t.Fatalf("bad header name err=%v", err)
	}
}

type stubFeed struct {
	ticks []Tick
	err   error
	delay time.Duration
}

func (s stubFeed) Fetch(ctx context.Context) ([]Tick, error) {
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return s.ticks, s.err
}

func TestMultiFeedPartialFailureAndAllFail(t *testing.T) {
	t0 := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	a := mustTick(t, "GRAM", "1000000", t0, "feed-a")
	b := mustTick(t, "GRAM", "1000000", t0, "feed-b")

	var logBuf strings.Builder
	logger := slog.New(slog.NewJSONHandler(&logBuf, nil))
	multi, err := NewMultiFeedSource([]FeedSource{
		stubFeed{ticks: []Tick{a}},
		stubFeed{err: fmt.Errorf("%w: boom", ErrFeedFetch)},
		stubFeed{ticks: []Tick{b}, delay: 50 * time.Millisecond},
	}, logger)
	if err != nil {
		t.Fatal(err)
	}
	ticks, err := multi.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ticks) != 2 {
		t.Fatalf("ticks = %d, want 2 from the surviving feeds", len(ticks))
	}
	if strings.Contains(logBuf.String(), "boom") || !strings.Contains(logBuf.String(), `"error_kind":"feed_fetch"`) {
		t.Fatalf("log must carry kind only, got %s", logBuf.String())
	}

	allBad, err := NewMultiFeedSource([]FeedSource{
		stubFeed{err: errors.New("x")}, stubFeed{err: errors.New("y")},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := allBad.Fetch(context.Background()); !errors.Is(err, ErrFeedFetch) {
		t.Fatalf("all-fail err = %v, want ErrFeedFetch", err)
	}
	if _, err := NewMultiFeedSource(nil, nil); err == nil {
		t.Fatal("zero feeds accepted, want error")
	}
}

func TestNewHTTPFeedsFromEnvMinFeeds(t *testing.T) {
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, tickArrayJSON("feed-a", "1000000"))
	}))
	defer srvA.Close()
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, tickArrayJSON("feed-b", "1000000"))
	}))
	defer srvB.Close()

	env := map[string]string{EnvFeedURLs: srvA.URL}
	getenv := func(k string) string { return env[k] }
	// Median mode needs >=2 URLs: one env URL is a startup config error.
	if _, err := NewHTTPFeedsFromEnv(getenv, 2, HTTPFeedConfig{}, nil); !errors.Is(err, ErrFeedConfig) {
		t.Fatalf("one URL median mode err=%v, want ErrFeedConfig", err)
	}
	// Single-source mode (min 1) accepts it, and two URLs satisfy median.
	if _, err := NewHTTPFeedsFromEnv(getenv, 1, HTTPFeedConfig{}, nil); err != nil {
		t.Fatalf("one URL single-source mode: %v", err)
	}
	env[EnvFeedURLs] = srvA.URL + "," + srvB.URL
	multi, err := NewHTTPFeedsFromEnv(getenv, 2, HTTPFeedConfig{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ticks, err := multi.Fetch(context.Background())
	if err != nil || len(ticks) != 2 {
		t.Fatalf("merged fetch ticks=%d err=%v", len(ticks), err)
	}
	res, err := Aggregate(ticks, DefaultAggregateConfig())
	if err != nil || len(res.Ticks) != 1 {
		t.Fatalf("aggregate=%+v err=%v", res, err)
	}
}
