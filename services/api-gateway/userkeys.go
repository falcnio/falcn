package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// UserLimits bound what one account may do with its keys, however many it
// has, and what all user keys may do together so they cannot starve the site.
type UserLimits struct {
	PerSecond      float64 `json:"per_second"`
	Burst          int     `json:"burst"`
	PerDay         int64   `json:"per_day"`
	LookupsPerHour int     `json:"lookups_per_hour"`
}

var defaultUserLimits = UserLimits{PerSecond: 2, Burst: 10, PerDay: 5000, LookupsPerHour: 30}

const (
	allUsersPerSecond = 20
	allUsersBurst     = 40
	// Unknown keys cost a database read, so those reads are bounded too.
	missesPerSecond  = 20
	keyCacheTTL      = time.Minute
	keyCacheSize     = 10_000
	usageFlushPeriod = 15 * time.Second
)

type cachedKey struct {
	key     APIKey
	found   bool
	expires time.Time
}

type account struct {
	bucket  tokenBucket
	day     string
	used    int64 // units spent today, including what is already stored
	pending int64 // units not yet written
	lookups []time.Time
}

type userKeys struct {
	store KeyStore

	mu        sync.Mutex
	cache     map[[32]byte]cachedKey
	accounts  map[string]*account
	all       tokenBucket
	misses    tokenBucket
	lastFlush time.Time
}

func newUserKeys(store KeyStore, now time.Time) *userKeys {
	return &userKeys{store: store, cache: map[[32]byte]cachedKey{}, accounts: map[string]*account{},
		all: tokenBucket{tokens: allUsersBurst, last: now}, misses: tokenBucket{tokens: missesPerSecond, last: now}, lastFlush: now}
}

// take spends cost tokens, or reports how many seconds until it could.
func (b *tokenBucket) take(cost, rate, burst float64, now time.Time) (bool, int) {
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens = math.Min(burst, b.tokens+elapsed*rate)
		b.last = now
	}
	// A cost above the burst is allowed from a full bucket, leaving a debt.
	if b.tokens < math.Min(cost, burst) {
		return false, int(math.Ceil((math.Min(cost, burst) - b.tokens) / rate))
	}
	b.tokens -= cost
	return true, 0
}

var (
	userGET  = regexp.MustCompile(`^/v1/(status|coverage|fx|media/gifts|collections(:grid)?|collections/[^/]+(/(attributes|original))?|items|items/[^/]+(/(history|media))?|usernames(:unowned|:search|:stored)?|usernames/[^/]+(/(purchase|fragment))?|numbers(:search|:stored)?|numbers/[^/]+(/(purchase|fragment))?)$`)
	userPOST = regexp.MustCompile(`^/v1/(items:search|items:prices|items:batchGet|media:resolve)$`)
	lookups  = regexp.MustCompile(`^/v1/(usernames:(unowned|search)|numbers:search|(usernames|numbers)/[^/]+/(purchase|fragment))$`)
)

// requestCost weighs the routes that read much of the database or spend a
// shared outside budget.
func requestCost(path string) float64 {
	switch {
	case lookups.MatchString(path):
		return 10
	case path == "/v1/usernames:stored" || path == "/v1/numbers:stored" || path == "/v1/items:search" || path == "/v1/items:prices" || path == "/v1/items:batchGet" || path == "/v1/media:resolve" || path == "/v1/coverage" || path == "/v1/collections:grid":
		return 5
	}
	return 1
}

func userRoute(method, path string) bool {
	switch method {
	case http.MethodGet, http.MethodHead:
		return userGET.MatchString(path)
	case http.MethodPost:
		return userPOST.MatchString(path)
	}
	return false
}

func (u *userKeys) lookup(ctx context.Context, digest [32]byte, now time.Time) (APIKey, bool, error) {
	u.mu.Lock()
	if hit, ok := u.cache[digest]; ok && now.Before(hit.expires) {
		u.mu.Unlock()
		return hit.key, hit.found, nil
	}
	allowed, _ := u.misses.take(1, missesPerSecond, missesPerSecond, now)
	u.mu.Unlock()
	if !allowed {
		return APIKey{}, false, errLookupBusy
	}
	key, err := u.store.Lookup(ctx, digest)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return APIKey{}, false, err
	}
	found := err == nil
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.cache) >= keyCacheSize {
		u.cache = map[[32]byte]cachedKey{}
	}
	u.cache[digest] = cachedKey{key: key, found: found, expires: now.Add(keyCacheTTL)}
	return key, found, nil
}

func (u *userKeys) forget(owner string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for digest, hit := range u.cache {
		if hit.key.Owner == owner {
			delete(u.cache, digest)
		}
	}
}

// account returns the owner's counters for today, loading stored use once.
func (u *userKeys) account(ctx context.Context, owner string, limits UserLimits, now time.Time) (*account, error) {
	day := now.UTC().Format("2006-01-02")
	u.mu.Lock()
	existing, ok := u.accounts[owner]
	u.mu.Unlock()
	if ok && existing.day == day {
		return existing, nil
	}
	stored, err := u.store.Usage(ctx, owner, now)
	if err != nil {
		return nil, err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if current, ok := u.accounts[owner]; ok && current.day == day {
		return current, nil
	}
	fresh := &account{bucket: tokenBucket{tokens: float64(limits.Burst), last: now}, day: day, used: stored}
	u.accounts[owner] = fresh
	return fresh, nil
}

// flush writes counted use; the caller holds no lock.
func (u *userKeys) flush(ctx context.Context, now time.Time) {
	type delta struct {
		owner string
		day   time.Time
		count int64
	}
	u.mu.Lock()
	var deltas []delta
	for owner, a := range u.accounts {
		if a.pending > 0 {
			day, err := time.Parse("2006-01-02", a.day)
			if err == nil {
				deltas = append(deltas, delta{owner, day, a.pending})
				a.pending = 0
			}
		}
	}
	u.lastFlush = now
	u.mu.Unlock()
	for _, d := range deltas {
		if err := u.store.AddUsage(ctx, d.owner, d.day, d.count); err != nil {
			u.mu.Lock()
			if a, ok := u.accounts[d.owner]; ok {
				a.pending += d.count
			}
			u.mu.Unlock()
		}
	}
}

// authorizeUser admits a request made with a user's key and counts it.
func (s *Server) authorizeUser(w http.ResponseWriter, r *http.Request, secret string) bool {
	now := s.options.Now()
	key, found, err := s.users.lookup(r.Context(), sha256.Sum256([]byte(secret)), now)
	if errors.Is(err, errLookupBusy) {
		w.Header().Set("Retry-After", "1")
		s.problem(w, 429, "RATE_LIMITED", "Too many unknown keys. Try again shortly.")
		return false
	}
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Keys cannot be checked right now.")
		return false
	}
	if !found {
		s.problem(w, 401, "UNAUTHORIZED", "A valid API key is required.")
		return false
	}
	if !userRoute(r.Method, r.URL.Path) {
		s.problem(w, 403, "FORBIDDEN", "This endpoint is not available to API keys.")
		return false
	}
	limits := s.options.UserLimits
	acct, err := s.users.account(r.Context(), key.Owner, limits, now)
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Usage cannot be counted right now.")
		return false
	}
	cost := requestCost(r.URL.Path)

	s.users.mu.Lock()
	refuse := func(code, detail string, retry int) bool {
		s.users.mu.Unlock()
		w.Header().Set("Retry-After", strconv.Itoa(max(retry, 1)))
		s.problem(w, 429, code, detail)
		return false
	}
	if acct.used+int64(cost) > limits.PerDay {
		tomorrow := now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
		return refuse("QUOTA_EXCEEDED", "Daily quota used up. It resets at 00:00 UTC.", int(tomorrow.Sub(now).Seconds()))
	}
	if lookups.MatchString(r.URL.Path) {
		recent := acct.lookups[:0]
		for _, at := range acct.lookups {
			if now.Sub(at) < time.Hour {
				recent = append(recent, at)
			}
		}
		acct.lookups = recent
		if len(recent) >= limits.LookupsPerHour {
			return refuse("RATE_LIMITED", "Hourly limit for live lookups reached.", int((time.Hour - now.Sub(recent[0])).Seconds()))
		}
	}
	if ok, retry := acct.bucket.take(cost, limits.PerSecond, float64(limits.Burst), now); !ok {
		return refuse("RATE_LIMITED", "Rate limit exceeded for your account.", retry)
	}
	if ok, retry := s.users.all.take(cost, allUsersPerSecond, allUsersBurst, now); !ok {
		return refuse("RATE_LIMITED", "The API is busy. Try again shortly.", retry)
	}
	if lookups.MatchString(r.URL.Path) {
		acct.lookups = append(acct.lookups, now)
	}
	acct.used += int64(cost)
	acct.pending += int64(cost)
	remaining := limits.PerDay - acct.used
	due := now.Sub(s.users.lastFlush) >= usageFlushPeriod
	s.users.mu.Unlock()

	w.Header().Set("Falcn-Quota-Limit", strconv.FormatInt(limits.PerDay, 10))
	w.Header().Set("Falcn-Quota-Remaining", strconv.FormatInt(remaining, 10))
	if due {
		go s.users.flush(context.WithoutCancel(r.Context()), now)
	}
	return true
}

// The account routes are for the website, which signs people in and names the
// account in Falcn-Owner. They accept only the server's own key.
var ownerHeader = regexp.MustCompile(`^github:[1-9][0-9]{0,18}$`)

func (s *Server) accountOwner(w http.ResponseWriter, r *http.Request) (string, bool) {
	if s.users == nil || len(s.keyDigests) == 0 {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "API keys are not available.")
		return "", false
	}
	owner := r.Header.Get("Falcn-Owner")
	if !ownerHeader.MatchString(owner) {
		s.problem(w, 400, "VALIDATION_FAILED", "Falcn-Owner must name an account.")
		return "", false
	}
	return owner, true
}

type accountKeys struct {
	Keys      []APIKey   `json:"keys"`
	Limits    UserLimits `json:"limits"`
	UsedToday int64      `json:"used_today"`
}

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.accountOwner(w, r)
	if !ok {
		return
	}
	keys, err := s.users.store.List(r.Context(), owner)
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Keys cannot be read right now.")
		return
	}
	acct, err := s.users.account(r.Context(), owner, s.options.UserLimits, s.options.Now())
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Usage cannot be read right now.")
		return
	}
	s.users.mu.Lock()
	used := acct.used
	s.users.mu.Unlock()
	s.json(w, 200, accountKeys{Keys: keys, Limits: s.options.UserLimits, UsedToday: used})
}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.accountOwner(w, r)
	if !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	name := ""
	if dec.Decode(&body) == nil && dec.Decode(&struct{}{}) == io.EOF {
		name = strings.TrimSpace(body.Name)
	}
	if name == "" || utf8.RuneCountInString(name) > 64 || !utf8.ValidString(name) || strings.ContainsRune(name, 0) {
		s.problem(w, 400, "VALIDATION_FAILED", "Give the key a name of 1 to 64 characters.")
		return
	}
	secret, prefix, digest, err := newSecret()
	if err != nil {
		s.problem(w, 500, "INTERNAL_ERROR", "A key could not be made.")
		return
	}
	key, err := s.users.store.Create(r.Context(), owner, name, prefix, digest)
	if errors.Is(err, errKeyLimit) {
		s.problem(w, 409, "KEY_LIMIT", "You already have 3 keys. Delete one first.")
		return
	}
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "The key could not be saved.")
		return
	}
	s.json(w, 201, map[string]any{"key": key, "secret": secret})
}

func (s *Server) revokeKey(w http.ResponseWriter, r *http.Request) {
	owner, ok := s.accountOwner(w, r)
	if !ok {
		return
	}
	err := s.users.store.Revoke(r.Context(), owner, r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		s.problem(w, 404, "KEY_NOT_FOUND", "No such key.")
		return
	}
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "The key could not be deleted.")
		return
	}
	// A deleted key stops working at once, not when its cache entry expires.
	s.users.forget(owner)
	w.WriteHeader(http.StatusNoContent)
}
