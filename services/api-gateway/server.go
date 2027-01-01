package gateway

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/falcnio/falcn/api"
	"github.com/falcnio/falcn/libs/coverage"
)

type CoverageSnapshot struct {
	Report   coverage.Report
	IndexSeq uint64
	LagMS    int64
}

// CoverageSource must read a consistent projection at one watermark and obey
// context cancellation. No production implementation is wired in Phase 0.
type CoverageSource interface {
	Ready(context.Context) error
	Coverage(context.Context) (CoverageSnapshot, error)
}

type Options struct {
	TelegramRefresh *TelegramRefresh
	Fragment        *FragmentSearch
	Chain           *ChainHistory
	Coverage        CoverageSource
	EnableCoverage  bool
	Items           ItemSource
	Names           NameSource
	// Fx, when nil, makes GET /v1/fx return an honest 503 (no tick
	// projection connected), mirroring Items/Names without a database.
	Fx FxSource
	// APIKeys, when non-empty, requires X-API-Key on data routes with
	// per-key in-memory rate limiting (burst/rate below; defaults 20/10s).
	// When empty, data routes DENY every request unless
	// AllowInsecureNoAuth is explicitly set (dev opt-out; cmd/gateway maps
	// LOCHIN_ALLOW_INSECURE_NO_AUTH=1 to it and logs a loud warning).
	// Fail-open on missing configuration is not an option.
	APIKeys             []string
	AllowInsecureNoAuth bool
	// Keys, when set, lets signed-in users call data routes with their own
	// keys under UserLimits.
	Keys          KeyStore
	UserLimits    UserLimits
	RateBurst     int
	RatePerSecond float64
	Logger        *slog.Logger
	Now           func() time.Time
	// MediaDir holds the gift art copies; empty means there are none.
	MediaDir string
}

type Server struct {
	options    Options
	mux        *http.ServeMux
	metrics    metrics
	started    time.Time
	schemaETag string
	keyDigests [][32]byte
	limitMu    sync.Mutex
	buckets    map[string]*tokenBucket
	users      *userKeys
	media      *mediaLibrary
}

type tokenBucket struct {
	tokens float64
	last   time.Time
}

func New(options Options) *Server {
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Logger == nil {
		options.Logger = slog.Default()
	}
	if options.RateBurst <= 0 {
		options.RateBurst = 20
	}
	if options.RatePerSecond <= 0 {
		options.RatePerSecond = 10
	}
	if options.UserLimits == (UserLimits{}) {
		options.UserLimits = defaultUserLimits
	}
	hash := sha256.Sum256(api.OpenAPI)
	s := &Server{options: options, mux: http.NewServeMux(), started: options.Now(), schemaETag: `"` + hex.EncodeToString(hash[:]) + `"`, buckets: make(map[string]*tokenBucket)}
	for _, key := range options.APIKeys {
		if key != "" {
			s.keyDigests = append(s.keyDigests, sha256.Sum256([]byte(key)))
		}
	}
	if len(s.keyDigests) == 0 && options.AllowInsecureNoAuth {
		options.Logger.Warn("WARNING: no API keys configured and insecure no-auth opt-out is enabled; data routes are UNAUTHENTICATED (dev only)")
	}
	s.metrics.requests = make(map[metricKey]uint64)
	s.media = newMediaLibrary(options.MediaDir)
	s.mux.HandleFunc("GET /v1/media/gifts", s.mediaGifts)
	s.mux.HandleFunc("GET /v1/media/gifts/{gift_id}/{format}", s.mediaGift)
	s.mux.HandleFunc("GET /v1/media/traits/{gift_id}/{kind}/{name}/{format}", s.mediaTrait)
	s.mux.HandleFunc("GET /v1/media/files/{file}", s.mediaFile)
	s.mux.HandleFunc("GET /{$}", s.webApp)
	s.mux.HandleFunc("GET /health/live", s.live)
	s.mux.HandleFunc("GET /health/ready", s.ready)
	s.mux.HandleFunc("GET /v1/status", s.status)
	s.mux.HandleFunc("GET /v1/coverage", s.coverage)
	s.mux.HandleFunc("GET /v1/fx", s.fx)
	s.mux.HandleFunc("GET /v1/collections", s.collectionsList)
	s.mux.HandleFunc("GET /v1/collections:grid", s.collectionGrid)
	s.mux.HandleFunc("GET /v1/collections/{id}", s.collectionDetail)
	s.mux.HandleFunc("GET /v1/collections/{id}/original", s.collectionOriginal)
	s.mux.HandleFunc("GET /v1/collections/{id}/attributes", s.collectionAttributes)
	s.mux.HandleFunc("GET /v1/items", s.itemsList)
	s.mux.HandleFunc("POST /v1/items:search", s.itemsSearch)
	s.mux.HandleFunc("POST /v1/items:refreshTelegram", s.refreshTelegram)
	s.mux.HandleFunc("POST /v1/items:batchGet", s.itemsBatchGet)
	s.mux.HandleFunc("POST /v1/items:prices", s.itemPrices)
	s.mux.HandleFunc("POST /v1/media:resolve", s.mediaResolve)
	s.mux.HandleFunc("GET /v1/items/{slug}", s.itemDetail)
	s.mux.HandleFunc("GET /v1/items/{slug}/history", s.itemHistory)
	s.mux.HandleFunc("GET /v1/items/{slug}/fragment", s.itemFragment)
	s.mux.HandleFunc("GET /v1/items/{slug}/ownership", s.itemOwnership)
	s.mux.HandleFunc("GET /v1/items/{slug}/media", s.itemMedia)
	if options.Keys != nil {
		s.users = newUserKeys(options.Keys, options.Now())
	}
	s.mux.HandleFunc("GET /v1/account/keys", s.listKeys)
	s.mux.HandleFunc("POST /v1/account/keys", s.createKey)
	s.mux.HandleFunc("DELETE /v1/account/keys/{id}", s.revokeKey)
	s.mux.HandleFunc("GET /v1/usernames", s.namesList)
	s.mux.HandleFunc("GET /v1/usernames:unowned", s.unownedUsernames)
	s.mux.HandleFunc("GET /v1/usernames:search", s.marketNames)
	s.mux.HandleFunc("GET /v1/usernames:stored", s.storedNames)
	s.mux.HandleFunc("GET /v1/usernames/{username}", s.nameDetail)
	s.mux.HandleFunc("GET /v1/usernames/{username}/purchase", s.namePurchase)
	s.mux.HandleFunc("GET /v1/usernames/{username}/fragment", s.nameFragment)
	s.mux.HandleFunc("GET /v1/numbers", s.namesList)
	s.mux.HandleFunc("GET /v1/numbers:search", s.marketNames)
	s.mux.HandleFunc("GET /v1/numbers:stored", s.storedNames)
	s.mux.HandleFunc("GET /v1/numbers/{number}", s.nameDetail)
	s.mux.HandleFunc("GET /v1/numbers/{number}/purchase", s.namePurchase)
	s.mux.HandleFunc("GET /v1/numbers/{number}/fragment", s.nameFragment)
	s.mux.HandleFunc("GET /v1/schema", s.schema)
	s.mux.HandleFunc("GET /metrics", s.prometheus)
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && isKnownPath(r.URL.Path) {
			w.Header().Set("Allow", "GET, HEAD")
			s.problem(w, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "This endpoint accepts GET and HEAD.")
			return
		}
		s.problem(w, http.StatusNotFound, "NOT_FOUND", "No implemented endpoint matches this request.")
	})
	return s
}

func isKnownPath(path string) bool {
	switch path {
	case "/v1/media/gifts", "/v1/items:refreshTelegram", "/v1/collections:grid", "/v1/usernames:unowned", "/v1/usernames:search", "/v1/usernames:stored", "/v1/numbers:search", "/v1/numbers:stored", "/v1/account/keys":
		return true
	case "/", "/health/live", "/health/ready", "/v1/status", "/v1/coverage", "/v1/fx", "/v1/schema", "/metrics", "/v1/collections", "/v1/items", "/v1/items:search", "/v1/items:prices", "/v1/items:batchGet", "/v1/media:resolve", "/v1/usernames", "/v1/numbers":
		return true
	}
	if strings.HasPrefix(path, "/v1/media/") && path != "/v1/media:resolve" {
		return true
	}
	if strings.HasPrefix(path, "/v1/usernames/") || strings.HasPrefix(path, "/v1/numbers/") {
		return true
	}
	if strings.HasPrefix(path, "/v1/collections/") {
		rest := strings.TrimPrefix(path, "/v1/collections/")
		return !strings.Contains(rest, "/") || ((strings.HasSuffix(rest, "/attributes") || strings.HasSuffix(rest, "/original")) && strings.Count(rest, "/") == 1)
	}
	if path == "/v1/items:batchGet" {
		return true
	}
	if strings.HasPrefix(path, "/v1/items/") {
		rest := strings.TrimPrefix(path, "/v1/items/")
		return !strings.Contains(rest, "/") || strings.HasSuffix(rest, "/history") || strings.HasSuffix(rest, "/media") || strings.HasSuffix(rest, "/fragment") || strings.HasSuffix(rest, "/ownership")
	}
	return false
}

type responseWriter struct {
	http.ResponseWriter
	status int
}

func (w *responseWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}
func (w *responseWriter) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(data)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	requestID := make([]byte, 16)
	if _, err := rand.Read(requestID); err != nil {
		http.Error(w, "request identity unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Falcn-Request-Id", hex.EncodeToString(requestID))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	tracked := &responseWriter{ResponseWriter: w}
	defer func() {
		if recovered := recover(); recovered != nil {
			// Log neither request bodies, URLs nor panic values: upstream errors
			// can contain session strings, peer identifiers or credentials.
			s.options.Logger.Error("request panic", "request_id", w.Header().Get("Falcn-Request-Id"))
			if tracked.status == 0 {
				s.problem(tracked, 500, "INTERNAL_ERROR", "The request could not be completed.")
			}
		}
		if tracked.status == 0 {
			tracked.status = http.StatusOK
		}
		route := r.Pattern
		if route == "" || route == "/" {
			route = "unmatched"
		}
		s.metrics.record(route, tracked.status, time.Since(started))
	}()
	if !s.authorize(tracked, r) {
		return
	}
	s.mux.ServeHTTP(tracked, r)
}

// authorize enforces API keys and per-key rate limiting on data routes.
// Health/schema stay public; the web shell itself carries no data, but its
// API calls still need a key. When no keys are configured the default is
// DENY: data routes are served unauthenticated only with the explicit
// AllowInsecureNoAuth opt-out. /metrics and /v1/status are data routes
// here (no silent exemption): scrapers must present a key. Returns false
// when a problem response was already written.
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) bool {
	switch r.URL.Path {
	case "/", "/health/live", "/health/ready", "/v1/schema":
		return true
	}
	if publicMedia(r) {
		return s.allowMedia(w)
	}
	if len(s.keyDigests) == 0 {
		if s.options.AllowInsecureNoAuth {
			return true
		}
		s.problem(w, 401, "UNAUTHORIZED", "API authentication is not configured.")
		return false
	}
	secret := r.Header.Get("X-API-Key")
	digest := sha256.Sum256([]byte(secret))
	matched := false
	for _, candidate := range s.keyDigests {
		if subtle.ConstantTimeCompare(digest[:], candidate[:]) == 1 {
			matched = true
		}
	}
	if !matched {
		if s.users != nil && strings.HasPrefix(secret, userKeyPrefix) && len(secret) <= 128 {
			return s.authorizeUser(w, r, secret)
		}
		s.problem(w, 401, "UNAUTHORIZED", "A valid API key is required.")
		return false
	}
	keyID := hex.EncodeToString(digest[:])
	s.limitMu.Lock()
	bucket, ok := s.buckets[keyID]
	now := time.Now()
	if !ok {
		bucket = &tokenBucket{tokens: float64(s.options.RateBurst), last: now}
		s.buckets[keyID] = bucket
	}
	elapsed := now.Sub(bucket.last).Seconds()
	if elapsed > 0 {
		bucket.tokens += elapsed * s.options.RatePerSecond
		if bucket.tokens > float64(s.options.RateBurst) {
			bucket.tokens = float64(s.options.RateBurst)
		}
		bucket.last = now
	}
	if bucket.tokens < 1 {
		s.limitMu.Unlock()
		w.Header().Set("Retry-After", "1")
		s.problem(w, 429, "RATE_LIMITED", "Rate limit exceeded for this API key.")
		return false
	}
	bucket.tokens--
	s.limitMu.Unlock()
	return true
}

func (s *Server) live(w http.ResponseWriter, _ *http.Request) {
	s.json(w, 200, map[string]string{"status": "ok"})
}

func (s *Server) sourceReady(ctx context.Context) bool {
	if !s.options.EnableCoverage || s.options.Coverage == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return s.options.Coverage.Ready(ctx) == nil
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	if !s.sourceReady(r.Context()) {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Data projections are not connected and ready.")
		return
	}
	s.json(w, 200, map[string]string{"status": "ready"})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	ready := s.sourceReady(r.Context())
	state := "degraded"
	if ready {
		state = "ok"
	}
	itemsReady := false
	if s.options.Items != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		itemsReady = s.options.Items.Ready(ctx) == nil
		cancel()
	}
	s.json(w, 200, map[string]any{
		"status": state, "mode": "foundation", "version": "0.1.0",
		"as_of":    s.options.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		"features": map[string]bool{"coverage": ready, "live_ingestion": false, "search": itemsReady, "media_mirroring": s.options.MediaDir != ""},
	})
}

func (s *Server) coverage(w http.ResponseWriter, r *http.Request) {
	if !s.options.EnableCoverage || s.options.Coverage == nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Coverage requires a catalog and an item projection; neither is connected yet.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if s.options.Coverage.Ready(ctx) != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Coverage projection is not ready.")
		return
	}
	snapshot, err := s.options.Coverage.Coverage(ctx)
	if err != nil || snapshot.LagMS < 0 || snapshot.Report.AsOf == "" || snapshot.Report.Collections == nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "A consistent coverage observation is unavailable.")
		return
	}
	w.Header().Set("Falcn-Index-Seq", strconv.FormatUint(snapshot.IndexSeq, 10))
	w.Header().Set("Falcn-Index-Lag-Ms", strconv.FormatInt(snapshot.LagMS, 10))
	s.json(w, 200, snapshot.Report)
}

func (s *Server) schema(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("ETag", s.schemaETag)
	for _, tag := range strings.Split(r.Header.Get("If-None-Match"), ",") {
		tag = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(tag), "W/"))
		if tag == s.schemaETag || tag == "*" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	_, _ = w.Write(api.OpenAPI)
}

func (s *Server) json(w http.ResponseWriter, status int, body any) {
	data, err := json.Marshal(body)
	if err != nil {
		s.problem(w, 500, "INTERNAL_ERROR", "The response could not be encoded.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(append(data, '\n'))
}

func (s *Server) problem(w http.ResponseWriter, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	if status == 503 {
		w.Header().Set("Retry-After", "5")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":  "urn:lochin:problem:" + strings.ToLower(strings.ReplaceAll(code, "_", "-")),
		"title": http.StatusText(status), "status": status, "detail": detail, "code": code,
		"request_id": w.Header().Get("Falcn-Request-Id"),
	})
}

type metricKey struct {
	route  string
	status int
}
type metrics struct {
	mu              sync.Mutex
	requests        map[metricKey]uint64
	durationSeconds float64
	count           uint64
	buckets         [9]uint64
}

var durationBounds = [9]float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 1, 2.5}

func (m *metrics) record(route string, status int, elapsed time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests[metricKey{route, status}]++
	m.durationSeconds += elapsed.Seconds()
	m.count++
	for i, bound := range durationBounds {
		if elapsed.Seconds() <= bound {
			m.buckets[i]++
		}
	}
}
func (s *Server) prometheus(w http.ResponseWriter, r *http.Request) {
	ready := 0
	if s.sourceReady(r.Context()) {
		ready = 1
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	s.metrics.mu.Lock()
	defer s.metrics.mu.Unlock()
	fmt.Fprintln(w, "# HELP lochin_http_requests_total Requests by bounded route and status.")
	fmt.Fprintln(w, "# TYPE lochin_http_requests_total counter")
	for key, value := range s.metrics.requests {
		fmt.Fprintf(w, "lochin_http_requests_total{route=%q,status=%q} %d\n", key.route, strconv.Itoa(key.status), value)
	}
	fmt.Fprintln(w, "# HELP lochin_http_request_duration_seconds Request duration in seconds.")
	fmt.Fprintln(w, "# TYPE lochin_http_request_duration_seconds histogram")
	for i, bound := range durationBounds {
		fmt.Fprintf(w, "lochin_http_request_duration_seconds_bucket{le=%q} %d\n", strconv.FormatFloat(bound, 'g', -1, 64), s.metrics.buckets[i])
	}
	fmt.Fprintf(w, "lochin_http_request_duration_seconds_bucket{le=\"+Inf\"} %d\n", s.metrics.count)
	fmt.Fprintf(w, "lochin_http_request_duration_seconds_sum %g\nlochin_http_request_duration_seconds_count %d\n", s.metrics.durationSeconds, s.metrics.count)
	fmt.Fprintln(w, "# HELP lochin_uptime_seconds Gateway process uptime.")
	fmt.Fprintln(w, "# TYPE lochin_uptime_seconds gauge")
	fmt.Fprintf(w, "lochin_uptime_seconds %g\n", s.options.Now().Sub(s.started).Seconds())
	fmt.Fprintln(w, "# HELP lochin_projection_ready Whether a connected projection is ready.")
	fmt.Fprintln(w, "# TYPE lochin_projection_ready gauge")
	fmt.Fprintf(w, "lochin_projection_ready %d\n", ready)
}
