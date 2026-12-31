package gateway

import (
	"context"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/falcnio/falcn/libs/ids"
	"github.com/falcnio/falcn/libs/money"
)

// Usernames that are not NFTs have no on-chain record, and no official API
// lists them. Fragment's public search page shows them for a typed name, so
// the gateway reads that one page on demand: one request per search, never a
// crawl, no private interface or token, cached and limited. Nothing is stored.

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

const (
	fragmentPerMinute = 20
	fragmentCacheTTL  = 10 * time.Minute
	fragmentCacheSize = 500
	fragmentPageLimit = 2 << 20
)

type FragmentSearch struct {
	base   string
	client *http.Client

	mu      sync.Mutex
	cache   map[string]UnownedResult
	fetches []time.Time
}

func NewFragmentSearch() *FragmentSearch {
	return &FragmentSearch{base: "https://fragment.com/", client: &http.Client{
		Timeout: 6 * time.Second,
		// The search page answers directly; never follow it elsewhere.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

var errLookupBusy = errors.New("lookup limit reached")

func (f *FragmentSearch) search(ctx context.Context, query string, now time.Time) (UnownedResult, error) {
	f.mu.Lock()
	if cached, ok := f.cache[query]; ok && now.Sub(cached.ObservedAt) < fragmentCacheTTL {
		f.mu.Unlock()
		return cached, nil
	}
	recent := f.fetches[:0]
	for _, at := range f.fetches {
		if now.Sub(at) < time.Minute {
			recent = append(recent, at)
		}
	}
	f.fetches = recent
	if len(f.fetches) >= fragmentPerMinute {
		f.mu.Unlock()
		return UnownedResult{}, errLookupBusy
	}
	f.fetches = append(f.fetches, now)
	f.mu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, f.base+"?"+url.Values{"query": {query}}.Encode(), nil)
	if err != nil {
		return UnownedResult{}, err
	}
	req.Header.Set("User-Agent", "Falcn/1.0")
	response, err := f.client.Do(req)
	if err != nil {
		return UnownedResult{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return UnownedResult{}, errors.New("search page unavailable")
	}
	page, err := io.ReadAll(io.LimitReader(response.Body, fragmentPageLimit))
	if err != nil {
		return UnownedResult{}, err
	}
	names, err := parseFragmentSearch(string(page))
	if err != nil {
		return UnownedResult{}, err
	}
	result := UnownedResult{Query: query, Results: names, Source: "fragment.com", ObservedAt: now.UTC()}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cache == nil || len(f.cache) >= fragmentCacheSize {
		f.cache = map[string]UnownedResult{}
	}
	f.cache[query] = result
	return result, nil
}

var (
	fragmentRow    = regexp.MustCompile(`(?s)<tr class="tm-row-selectable[^"]*"[^>]*>(.*?)</tr>`)
	fragmentName   = regexp.MustCompile(`table-cell-value tm-value">@([A-Za-z0-9_]{1,32})<`)
	fragmentStatus = regexp.MustCompile(`tm-value tm-status-[a-z]+">([^<]{1,40})<`)
	fragmentBid    = regexp.MustCompile(`icon-ton">([0-9][0-9,]{0,20})<`)
)

// parseFragmentSearch keeps the rows that are not NFTs. A page without its
// results heading, or with rows none of which can be read, is an error: a
// changed layout must never read as "nothing found".
func parseFragmentSearch(page string) ([]UnownedName, error) {
	if !strings.Contains(page, "Search Results") {
		return nil, errors.New("unrecognised search page")
	}
	names := []UnownedName{}
	rows, read := fragmentRow.FindAllStringSubmatch(page, 400), 0
	for _, row := range rows {
		name := fragmentName.FindStringSubmatch(row[1])
		status := fragmentStatus.FindStringSubmatch(row[1])
		if name == nil || status == nil {
			continue
		}
		read++
		entry := UnownedName{Username: strings.ToLower(name[1])}
		switch strings.ToLower(strings.TrimSpace(html.UnescapeString(status[1]))) {
		case "available":
			entry.Status = "available"
			if bid := fragmentBid.FindStringSubmatch(row[1]); bid != nil {
				if amount, err := money.FromMinor("GRAM", strings.ReplaceAll(bid[1], ",", "")+"000000000"); err == nil {
					entry.MinimumBid = &amount
				}
			}
		case "taken":
			entry.Status = "taken"
		case "unavailable":
			entry.Status = "unavailable"
		default:
			continue // on auction, for sale or sold: an NFT
		}
		names = append(names, entry)
	}
	if len(rows) > 0 && read == 0 {
		return nil, errors.New("unrecognised search results")
	}
	return names, nil
}

func (s *Server) unownedUsernames(w http.ResponseWriter, r *http.Request) {
	query, err := ids.Username(strings.TrimSpace(r.URL.Query().Get("q")))
	if err != nil || len(query) < 4 {
		s.problem(w, 400, "VALIDATION_FAILED", "Search needs a username of 4 to 32 letters, digits or underscores.")
		return
	}
	if s.options.Fragment == nil || len(s.keyDigests) == 0 {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Username search is unavailable.")
		return
	}
	result, err := s.options.Fragment.search(r.Context(), query, time.Now())
	if errors.Is(err, errLookupBusy) {
		w.Header().Set("Retry-After", "30")
		s.problem(w, 429, "RATE_LIMITED", "Username search is busy.")
		return
	}
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Could not read this search.")
		return
	}
	s.json(w, 200, result)
}
