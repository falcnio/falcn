package fxingest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// HTTP fetch policy defaults: plan §6.7 sets a one-second tick cadence
// and the §11 SLO table budgets FX feeds at <=2s, so the per-feed
// timeout defaults to 2s; the response cap (1 MiB) is far above any
// plausible tick array yet bounds a misbehaving endpoint's memory.
const (
	DefaultHTTPTimeout  = 2 * time.Second
	DefaultHTTPMaxBytes = 1 << 20
	MaxHTTPMaxBytes     = 16 << 20
	EnvFeedURLs         = "FX_FEED_URLS"
	EnvFeedAuthHeader   = "FX_FEED_AUTH_HEADER"
	EnvFeedAuthValue    = "FX_FEED_AUTH_VALUE"
	EnvFeedFile         = "FX_FEED_FILE"
)

// HTTPFeedConfig bounds one HTTP feed. AuthHeader/AuthValue come only
// from environment variables (see AuthFromEnv): either both set or
// neither, and neither is ever logged or embedded in errors.
type HTTPFeedConfig struct {
	Timeout    time.Duration // 0 = DefaultHTTPTimeout
	MaxBytes   int64         // 0 = DefaultHTTPMaxBytes
	AuthHeader string
	AuthValue  string
	// Client overrides the HTTP client (tests, e.g. a custom
	// Transport); nil builds the bounded default. Either way the
	// redirect policy is forced to refuse: a copy of the client is
	// made with CheckRedirect returning ErrUseLastResponse.
	Client *http.Client
}

func (c HTTPFeedConfig) resolve() (HTTPFeedConfig, error) {
	if c.Timeout < 0 {
		return c, fmt.Errorf("%w: http timeout negative", ErrFeedConfig)
	}
	if c.Timeout == 0 {
		c.Timeout = DefaultHTTPTimeout
	}
	if c.MaxBytes < 0 || c.MaxBytes > MaxHTTPMaxBytes {
		return c, fmt.Errorf("%w: http max-bytes %d out of range", ErrFeedConfig, c.MaxBytes)
	}
	if c.MaxBytes == 0 {
		c.MaxBytes = DefaultHTTPMaxBytes
	}
	if (c.AuthHeader == "") != (c.AuthValue == "") {
		return c, fmt.Errorf("%w: auth header and value must both be set or both unset", ErrFeedConfig)
	}
	if c.AuthHeader != "" && !validHeaderFieldName(c.AuthHeader) {
		return c, fmt.Errorf("%w: auth header name invalid", ErrFeedConfig)
	}
	if strings.ContainsAny(c.AuthValue, "\r\n") {
		return c, fmt.Errorf("%w: auth header value invalid", ErrFeedConfig)
	}
	return c, nil
}

// validHeaderFieldName is the RFC 7230 token check for header names.
func validHeaderFieldName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case strings.ContainsRune("!#$%&'*+-.^_`|~", r):
		default:
			return false
		}
	}
	return true
}

// ParseFeedURLs parses the FX_FEED_URLS env value: comma-separated
// feed URLs. Fail-closed: empty entries, duplicates (the same endpoint
// twice is not two independent feeds), non-http(s) schemes, missing
// hosts, fragments, and URL userinfo (credentials belong in the auth
// env vars, never in a URL) are all rejected. Error messages name the
// problem class only — never a URL.
func ParseFeedURLs(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("%w: %s is unset", ErrFeedConfig, EnvFeedURLs)
	}
	parts := strings.Split(raw, ",")
	urls := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		u := strings.TrimSpace(part)
		if u == "" {
			return nil, fmt.Errorf("%w: empty entry in %s", ErrFeedConfig, EnvFeedURLs)
		}
		parsed, err := url.Parse(u)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
			parsed.Host == "" || parsed.Fragment != "" || parsed.User != nil {
			return nil, fmt.Errorf("%w: invalid feed URL in %s", ErrFeedConfig, EnvFeedURLs)
		}
		if seen[u] {
			return nil, fmt.Errorf("%w: duplicate feed URL in %s", ErrFeedConfig, EnvFeedURLs)
		}
		seen[u] = true
		urls = append(urls, u)
	}
	return urls, nil
}

// AuthFromEnv reads the optional credential pair from the environment:
// FX_FEED_AUTH_HEADER (header name) and FX_FEED_AUTH_VALUE (secret).
// Both or neither; the value is returned to the caller for immediate
// use in the feed config and is never logged anywhere in this package.
func AuthFromEnv(getenv func(string) string) (header, value string, err error) {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	header = strings.TrimSpace(getenv(EnvFeedAuthHeader))
	value = getenv(EnvFeedAuthValue)
	if (header == "") != (value == "") {
		return "", "", fmt.Errorf("%w: %s and %s must both be set or both unset", ErrFeedConfig, EnvFeedAuthHeader, EnvFeedAuthValue)
	}
	_, verr := HTTPFeedConfig{AuthHeader: header, AuthValue: value}.resolve()
	if verr != nil {
		return "", "", verr
	}
	return header, value, nil
}

// ParseTickArray parses one HTTP snapshot body. Failure policy: the
// snapshot is all-or-nothing — any malformed element rejects the whole
// snapshot from that feed (see ParseJSONLines for why the file feed
// differs). Only the explicit tick-array shape is accepted.
func ParseTickArray(data []byte) ([]Tick, error) {
	return decodeTickArray(data)
}

// HTTPFeedSource fetches one tick-array snapshot from one URL with a
// bounded GET: no redirects (a 3xx is an error, never followed), a
// per-request timeout, and a response-size cap. The URL itself is
// never logged or embedded in errors.
type HTTPFeedSource struct {
	url string
	cfg HTTPFeedConfig
}

// NewHTTPFeedSource validates one feed URL and config.
func NewHTTPFeedSource(rawURL string, cfg HTTPFeedConfig) (*HTTPFeedSource, error) {
	resolved, err := cfg.resolve()
	if err != nil {
		return nil, err
	}
	urls, err := ParseFeedURLs(rawURL)
	if err != nil || len(urls) != 1 {
		if err == nil {
			err = fmt.Errorf("%w: exactly one feed URL per source", ErrFeedConfig)
		}
		return nil, err
	}
	return &HTTPFeedSource{url: urls[0], cfg: resolved}, nil
}

func (s *HTTPFeedSource) client() *http.Client {
	// The no-redirect rule is enforced even for an injected client:
	// copy it (never mutate the caller's) and refuse redirects, so a
	// 3xx always surfaces to Fetch instead of being followed.
	base := &http.Client{Timeout: s.cfg.Timeout}
	if s.cfg.Client != nil {
		copied := *s.cfg.Client
		base = &copied
	}
	base.CheckRedirect = func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return base
}

func (s *HTTPFeedSource) Fetch(ctx context.Context) ([]Tick, error) {
	data, _, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	return ParseTickArray(data)
}

// Share request limits and redirect policy with the spot adapter.
func (s *HTTPFeedSource) read(ctx context.Context) ([]byte, http.Header, error) {
	ctx, cancel := context.WithTimeout(ctx, s.cfg.Timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: cannot build request", ErrFeedConfig)
	}
	req.Header.Set("Accept", "application/json")
	if s.cfg.AuthHeader != "" {
		req.Header.Set(s.cfg.AuthHeader, s.cfg.AuthValue)
	}
	resp, err := s.client().Do(req)
	if err != nil {
		return nil, nil, classifyFetchError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		drainLimited(resp.Body, s.cfg.MaxBytes)
		return nil, nil, fmt.Errorf("%w: status %d", ErrFeedRedirect, resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		drainLimited(resp.Body, s.cfg.MaxBytes)
		return nil, resp.Header, fmt.Errorf("%w: status %d", ErrFeedStatus, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, s.cfg.MaxBytes+1))
	if err != nil {
		return nil, nil, classifyFetchError(err)
	}
	if int64(len(data)) > s.cfg.MaxBytes {
		return nil, nil, fmt.Errorf("%w: over %d bytes", ErrFeedTooLarge, s.cfg.MaxBytes)
	}
	return data, resp.Header, nil
}

func drainLimited(body io.Reader, limit int64) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, limit))
}

// classifyFetchError maps transport failures to kind tokens without
// embedding the URL or underlying driver text (which may echo it).
func classifyFetchError(err error) error {
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) ||
		(errors.As(err, &netErr) && netErr.Timeout()) {
		return fmt.Errorf("%w: %w", ErrFeedTimeout, context.DeadlineExceeded)
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	return fmt.Errorf("%w: transport error", ErrFeedFetch)
}

// MultiFeedSource merges several independent feeds, fetched
// concurrently so one slow feed cannot serialize a 1s tick cycle.
// Partial failure follows plan §6.11 ("fall back to the remaining
// feeds"): ticks from successful feeds are returned and each failure
// is logged counts-only (feed index + error kind, never a URL). Only
// when every feed fails does Fetch return an error.
type MultiFeedSource struct {
	Feeds  []FeedSource
	Logger *slog.Logger // nil discards
}

// NewMultiFeedSource requires at least one feed.
func NewMultiFeedSource(feeds []FeedSource, logger *slog.Logger) (*MultiFeedSource, error) {
	if len(feeds) == 0 {
		return nil, fmt.Errorf("%w: at least one feed required", ErrFeedConfig)
	}
	for _, f := range feeds {
		if f == nil {
			return nil, fmt.Errorf("%w: nil feed", ErrFeedConfig)
		}
	}
	return &MultiFeedSource{Feeds: feeds, Logger: logger}, nil
}

type fetchOutcome struct {
	index int
	ticks []Tick
	err   error
}

func (m *MultiFeedSource) Fetch(ctx context.Context) ([]Tick, error) {
	outcomes := make(chan fetchOutcome, len(m.Feeds))
	for i, feed := range m.Feeds {
		go func(i int, feed FeedSource) {
			ticks, err := feed.Fetch(ctx)
			outcomes <- fetchOutcome{index: i, ticks: ticks, err: err}
		}(i, feed)
	}
	collected := make([]fetchOutcome, len(m.Feeds))
	failures := 0
	for range m.Feeds {
		oc := <-outcomes
		collected[oc.index] = oc
		if oc.err != nil {
			failures++
			if m.Logger != nil {
				m.Logger.Warn("fx feed fetch failed", "feed_index", oc.index, "error_kind", ErrorKind(oc.err))
			}
		}
	}
	if failures == len(m.Feeds) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%w: all %d feeds failed", ErrFeedFetch, len(m.Feeds))
	}
	var ticks []Tick
	for _, oc := range collected {
		ticks = append(ticks, oc.ticks...)
	}
	return ticks, nil
}

// NewHTTPFeedsFromEnv builds the merged HTTP source from FX_FEED_URLS
// (and the optional auth env pair), requiring at least minFeeds URLs —
// in median mode that is the >=2 independent-feeds rule of plan §6.7,
// enforced at startup rather than discovered mid-tick.
func NewHTTPFeedsFromEnv(getenv func(string) string, minFeeds int, cfg HTTPFeedConfig, logger *slog.Logger) (*MultiFeedSource, error) {
	if minFeeds < 1 {
		return nil, fmt.Errorf("%w: min feeds %d invalid", ErrFeedConfig, minFeeds)
	}
	raw := getenv(EnvFeedURLs)
	urls, err := ParseFeedURLs(raw)
	if err != nil {
		return nil, err
	}
	if len(urls) < minFeeds {
		return nil, fmt.Errorf("%w: %s has %d feeds, need at least %d", ErrFeedConfig, EnvFeedURLs, len(urls), minFeeds)
	}
	header, value, err := AuthFromEnv(getenv)
	if err != nil {
		return nil, err
	}
	if cfg.AuthHeader == "" && cfg.AuthValue == "" {
		cfg.AuthHeader, cfg.AuthValue = header, value
	}
	feeds := make([]FeedSource, 0, len(urls))
	for _, u := range urls {
		feed, err := NewHTTPFeedSource(u, cfg)
		if err != nil {
			return nil, err
		}
		feeds = append(feeds, feed)
	}
	return NewMultiFeedSource(feeds, logger)
}
