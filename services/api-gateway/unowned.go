package gateway

import (
	"context"
	"errors"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/falcnio/falcn/libs/ids"
	"github.com/falcnio/falcn/libs/money"
)

// Fragment has no official API, and a username that is not an NFT has no
// on-chain record. Its public pages show every state of a name, so the gateway
// reads one page on demand: one request per search or per market list, the
// first page only, never a crawl, no private interface or token, cached and
// limited. Nothing is stored.

// UnownedName is a searched username nobody holds as an NFT.
type UnownedName struct {
	Username   string        `json:"username"`
	Status     string        `json:"status"` // available, taken or unavailable
	MinimumBid *money.Amount `json:"minimum_bid,omitempty"`
}

type UnownedResult struct {
	Query      string        `json:"query"`
	Results    []UnownedName `json:"results"`
	Source     string        `json:"source"`
	ObservedAt time.Time     `json:"observed_at"`
}

// MarketName is a username or +888 number as Fragment shows it, in any state.
type MarketName struct {
	Username string `json:"username,omitempty"`
	Number   string `json:"number,omitempty"`
	Status   string `json:"status"` // available, auction, for_sale, sold, taken or unavailable
	// The minimum bid of an available or auctioned name, the asking price of
	// one for sale, or what a sold one went for.
	Price  *money.Amount `json:"price,omitempty"`
	EndsAt *time.Time    `json:"ends_at,omitempty"`
	SoldAt *time.Time    `json:"sold_at,omitempty"`
	Resale bool          `json:"resale,omitempty"`
}

func (m MarketName) value() string {
	if m.Number != "" {
		return m.Number
	}
	return m.Username
}

type MarketResult struct {
	Query      string       `json:"query"`
	Results    []MarketName `json:"results"`
	Source     string       `json:"source"`
	ObservedAt time.Time    `json:"observed_at"`
}

const (
	fragmentPerMinute = 20
	fragmentCacheTTL  = 10 * time.Minute
	// Bids and sales move, so market states are read again much sooner.
	fragmentMarketTTL = time.Minute
	fragmentCacheSize = 500
	fragmentPageLimit = 2 << 20
)

type FragmentSearch struct {
	base   string
	client *http.Client

	mu    sync.Mutex
	cache map[string]MarketResult
	pages map[string]FragmentPage
	gifts map[string]giftRead

	// Store, when set before first use, keeps everything read.
	Store   FragmentStore
	Logger  *slog.Logger
	fetches []time.Time
}

func NewFragmentSearch() *FragmentSearch {
	return &FragmentSearch{base: "https://fragment.com/", client: &http.Client{
		Timeout: 6 * time.Second,
		// The search page answers directly; never follow it elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (f *FragmentSearch) warn(message string, err error) {
	if f.Logger != nil {
		f.Logger.Warn(message, "error", err)
	}
}

// keep writes to the store without tying it to the visitor who caused the
// read. A failed write never fails the read.
func (f *FragmentSearch) keep(ctx context.Context, write func(context.Context) error) {
	if f.Store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := write(ctx); err != nil {
		f.warn("Fragment data was not stored", err)
	}
}

var (
	errLookupBusy     = errors.New("lookup limit reached")
	errNoFragmentPage = errors.New("no page on Fragment")
)

// fetch reads one Fragment page within the shared limit.
func (f *FragmentSearch) fetch(ctx context.Context, target string, now time.Time) (string, error) {
	f.mu.Lock()
	recent := f.fetches[:0]
	for _, at := range f.fetches {
		if now.Sub(at) < time.Minute {
			recent = append(recent, at)
		}
	}
	f.fetches = recent
	if len(f.fetches) >= fragmentPerMinute {
		f.mu.Unlock()
		return "", errLookupBusy
	}
	f.fetches = append(f.fetches, now)
	f.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.base+target, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Falcn/1.0")
	response, err := f.client.Do(req)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	// A name without a page is sent to the search for it, a gift without one to
	// the home page.
	if response.StatusCode == http.StatusFound {
		location := response.Header.Get("Location")
		if strings.Contains(location, "?query=") || (strings.HasPrefix(target, "gift/") && (location == "/" || location == f.base)) {
			return "", errNoFragmentPage
		}
	}
	if response.StatusCode != http.StatusOK {
		return "", errors.New("search page unavailable")
	}
	page, err := io.ReadAll(io.LimitReader(response.Body, fragmentPageLimit))
	if err != nil {
		return "", err
	}
	return string(page), nil
}

// search keeps the names that are not NFTs.
func (f *FragmentSearch) search(ctx context.Context, query string, now time.Time) (UnownedResult, error) {
	page, err := f.read(ctx, "username", query, "", fragmentCacheTTL, now)
	if err != nil {
		return UnownedResult{}, err
	}
	return UnownedResult{Query: query, Results: unownedNames(page.Results), Source: page.Source, ObservedAt: page.ObservedAt}, nil
}

// read returns one Fragment page: a search for query, or a market list when
// query is empty. kind is username or number. filter is Fragment's own: "",
// auction, sale or sold.
func (f *FragmentSearch) read(ctx context.Context, kind, query, filter string, ttl time.Duration, now time.Time) (MarketResult, error) {
	key := kind + "\x00" + query + "\x00" + filter
	f.mu.Lock()
	cached, ok := f.cache[key]
	f.mu.Unlock()
	if ok && now.Sub(cached.ObservedAt) < ttl {
		return cached, nil
	}

	values := url.Values{}
	section, column := "", ">Username</th>"
	if kind == "number" {
		section, column = "numbers", ">Collectible Number</th>"
	}
	marker := "Search Results"
	if query != "" {
		values.Set("query", query)
	} else {
		marker = column
		// Auctions ending soonest and the latest sales come first.
		if filter == "auction" || filter == "sold" {
			values.Set("sort", "ending")
		}
	}
	if filter != "" {
		values.Set("filter", filter)
	}
	page, err := f.fetch(ctx, section+"?"+values.Encode(), now)
	if err != nil {
		return MarketResult{}, err
	}
	names, err := parseFragmentRows(page, marker)
	if err != nil {
		return MarketResult{}, err
	}
	result := MarketResult{Query: query, Results: names, Source: "fragment.com", ObservedAt: now.UTC()}
	f.keep(ctx, func(ctx context.Context) error { return f.Store.SaveNames(ctx, kind, names, result.ObservedAt) })
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cache == nil || len(f.cache) >= fragmentCacheSize {
		f.cache = map[string]MarketResult{}
	}
	f.cache[key] = result
	return result, nil
}

var (
	fragmentRow    = regexp.MustCompile(`(?s)<tr class="tm-row-selectable[^"]*"[^>]*>(.*?)</tr>`)
	fragmentName   = regexp.MustCompile(`table-cell-value tm-value">@([A-Za-z0-9_]{1,32})<`)
	fragmentNumber = regexp.MustCompile(`href="/number/(888[0-9]{1,16})"`)
	fragmentStatus = regexp.MustCompile(`tm-value tm-status-[a-z]+">([^<]{1,40})<`)
	fragmentPrice  = regexp.MustCompile(`icon-ton">([0-9][0-9,]{0,20}(?:\.[0-9]{1,9})?)<`)
	fragmentTime   = regexp.MustCompile(`<time datetime="([^"]{1,40})"`)
	fragmentResale = regexp.MustCompile(`table-cell-status-thin[^"]*">\s*Resale\s*<`)
)

var fragmentStates = map[string]string{
	"available": "available", "on auction": "auction", "for sale": "for_sale",
	"sold": "sold", "taken": "taken", "unavailable": "unavailable",
}

// parseFragmentRows reads every name on a page. A page without its expected
// marker, or with rows none of which can be read, is an error: a changed layout
// must never read as "nothing found".
func parseFragmentRows(page, marker string) ([]MarketName, error) {
	if !strings.Contains(page, marker) {
		return nil, errors.New("unrecognised search page")
	}
	// The auction table has no status column: every name in it is on auction.
	auctions := strings.Contains(page, ">Auction ends in</th>")
	names, rows := []MarketName{}, 0
	for _, row := range fragmentRow.FindAllStringSubmatch(page, 600) {
		// The scroll footer is on every page, however few the names.
		if strings.Contains(row[1], "js-load-more") {
			continue
		}
		rows++
		var entry MarketName
		if number := fragmentNumber.FindStringSubmatch(row[1]); number != nil {
			entry.Number = number[1]
		} else if name := fragmentName.FindStringSubmatch(row[1]); name != nil {
			entry.Username = strings.ToLower(name[1])
		} else {
			continue
		}
		if status := fragmentStatus.FindStringSubmatch(row[1]); status != nil {
			entry.Status = fragmentStates[strings.ToLower(strings.TrimSpace(html.UnescapeString(status[1])))]
		} else if auctions {
			entry.Status = "auction"
		}
		if entry.Status == "" {
			continue
		}
		if price := fragmentPrice.FindStringSubmatch(row[1]); price != nil {
			if amount, err := money.Parse("GRAM", strings.ReplaceAll(price[1], ",", "")); err == nil {
				entry.Price = &amount
			}
		}
		if found := fragmentTime.FindStringSubmatch(row[1]); found != nil {
			if at, err := time.Parse(time.RFC3339, found[1]); err == nil {
				at = at.UTC()
				switch entry.Status {
				case "auction", "for_sale":
					entry.EndsAt = &at
				case "sold":
					entry.SoldAt = &at
				}
			}
		}
		entry.Resale = fragmentResale.MatchString(row[1])
		names = append(names, entry)
	}
	if rows > 0 && len(names) == 0 {
		return nil, errors.New("unrecognised search results")
	}
	return names, nil
}

// unownedNames keeps the names nobody holds as an NFT. The others are on
// auction, for sale or sold.
func unownedNames(all []MarketName) []UnownedName {
	names := []UnownedName{}
	for _, name := range all {
		switch name.Status {
		case "available":
			names = append(names, UnownedName{Username: name.Username, Status: name.Status, MinimumBid: name.Price})
		case "taken", "unavailable":
			names = append(names, UnownedName{Username: name.Username, Status: name.Status})
		}
	}
	return names
}

func parseFragmentSearch(page string) ([]UnownedName, error) {
	names, err := parseFragmentRows(page, "Search Results")
	if err != nil {
		return nil, err
	}
	return unownedNames(names), nil
}

func (s *Server) unownedUsernames(w http.ResponseWriter, r *http.Request) {
	query, err := ids.Username(strings.TrimSpace(r.URL.Query().Get("q")))
	if err != nil || len(query) < 4 {
		s.problem(w, 400, "VALIDATION_FAILED", "Search needs a username of 4 to 32 letters, digits or underscores.")
		return
	}
	if !s.fragmentReady(w) {
		return
	}
	result, err := s.options.Fragment.search(r.Context(), query, time.Now())
	if err != nil {
		s.fragmentProblem(w, err)
		return
	}
	s.json(w, 200, result)
}

// A full number: +888 and four or eight digits.
var fullNumber = regexp.MustCompile(`^888([0-9]{4}|[0-9]{8})$`)

// marketQuery reads q for one kind of name. An empty string with true means a
// list was asked for.
func marketQuery(kind, raw, status string) (string, string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", true
	}
	if kind == "username" {
		name, err := ids.Username(raw)
		if err != nil || len(name) < 4 {
			return "", "Search needs a username of 4 to 32 letters, digits or underscores.", false
		}
		return name, "", true
	}
	digits := strings.NewReplacer("+", "", " ", "").Replace(raw)
	if len(digits) < 3 || len(digits) > 15 || strings.Trim(digits, "0123456789") != "" {
		return "", "Search needs 3 to 15 digits.", false
	}
	// Fragment finds part of a number only within one market state.
	if status == "" && !fullNumber.MatchString(digits) {
		return "", "Without a status, q must be a whole number.", false
	}
	return digits, "", true
}

// marketNames answers a search with names in every state, or, without one,
// lists the names on auction, for sale or sold.
func (s *Server) marketNames(w http.ResponseWriter, r *http.Request) {
	kind := "username"
	if strings.HasPrefix(r.URL.Path, "/v1/numbers") {
		kind = "number"
	}
	status := r.URL.Query().Get("status")
	filter := map[string]string{"auction": "auction", "for_sale": "sale", "sold": "sold"}[status]
	// Only a username can be free, taken or unavailable.
	known := status == "" || filter != "" || (kind == "username" && (status == "available" || status == "taken" || status == "unavailable"))
	if !known {
		s.problem(w, 400, "VALIDATION_FAILED", "Unknown status.")
		return
	}
	query, problem, ok := marketQuery(kind, r.URL.Query().Get("q"), status)
	if !ok {
		s.problem(w, 400, "VALIDATION_FAILED", problem)
		return
	}
	if query == "" && filter == "" {
		s.problem(w, 400, "VALIDATION_FAILED", "Give q, or a status of auction, for_sale or sold.")
		return
	}
	if !s.fragmentReady(w) {
		return
	}
	result, err := s.options.Fragment.read(r.Context(), kind, query, filter, fragmentMarketTTL, time.Now())
	if err != nil {
		s.fragmentProblem(w, err)
		return
	}
	if status != "" {
		// The cached page is shared: filter into a new slice.
		matches := []MarketName{}
		for _, name := range result.Results {
			if name.Status == status {
				matches = append(matches, name)
			}
		}
		result.Results = matches
	}
	s.json(w, 200, result)
}

func (s *Server) fragmentReady(w http.ResponseWriter) bool {
	if s.options.Fragment == nil || len(s.keyDigests) == 0 {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Username search is unavailable.")
		return false
	}
	return true
}

func (s *Server) fragmentProblem(w http.ResponseWriter, err error) {
	if errors.Is(err, errLookupBusy) {
		w.Header().Set("Retry-After", "30")
		s.problem(w, 429, "RATE_LIMITED", "Username search is busy.")
		return
	}
	s.problem(w, 503, "SOURCE_UNAVAILABLE", "Could not read this search.")
}
