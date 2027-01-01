package gateway

import (
	"context"
	"errors"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/falcnio/falcn/libs/money"
)

// Fragment's page for one username or number shows its bids, owners and offers with the
// TON wallets behind them, all public chain data. The gateway reads that page,
// keeps it (ADR 0043) and holds it for a minute in memory. Wallets are never
// logged. Only what the page itself carries is read: older entries sit behind
// Fragment's private interface, which is not used.

// FragmentWallet is a wallet as Fragment links it, with the domain it shows.
type FragmentWallet struct {
	Address string `json:"address"`
	Name    string `json:"name,omitempty"`
}

// FragmentEntry is one bid, sale, transfer or offer.
type FragmentEntry struct {
	Price       *money.Amount   `json:"price,omitempty"`
	Minted      bool            `json:"minted,omitempty"` // gift histories only
	Transferred bool            `json:"transferred,omitempty"`
	At          time.Time       `json:"at"`
	Wallet      *FragmentWallet `json:"wallet,omitempty"`
}

type FragmentPage struct {
	Username      string          `json:"username,omitempty"`
	Number        string          `json:"number,omitempty"`
	Status        string          `json:"status"`
	HighestBid    *money.Amount   `json:"highest_bid,omitempty"`
	BidStep       *money.Amount   `json:"bid_step,omitempty"`
	MinimumBid    *money.Amount   `json:"minimum_bid,omitempty"`
	AskingPrice   *money.Amount   `json:"asking_price,omitempty"`
	SalePrice     *money.Amount   `json:"sale_price,omitempty"`
	Owner         *FragmentWallet `json:"owner,omitempty"`
	EndsAt        *time.Time      `json:"ends_at,omitempty"`
	PurchasedAt   *time.Time      `json:"purchased_at,omitempty"`
	Bids          []FragmentEntry `json:"bids"`
	MoreBids      bool            `json:"more_bids"`
	Ownership     []FragmentEntry `json:"ownership"`
	MoreOwnership bool            `json:"more_ownership"`
	Offers        []FragmentEntry `json:"offers"`
	MoreOffers    bool            `json:"more_offers"`
	Source        string          `json:"source"`
	ObservedAt    time.Time       `json:"observed_at"`
	// Stored: Fragment could not be read just now; this is what was read then.
	Stored bool `json:"stored,omitempty"`
}

var (
	pageStatus    = regexp.MustCompile(`tm-section-header-status tm-status-[a-z]+">([^<]{1,40})<`)
	pageHeading   = regexp.MustCompile(`<th[^>]*>\s*([^<]{1,60}?)\s*</th>`)
	pageEnds      = regexp.MustCompile(`tm-countdown-timer" datetime="([^"]{1,40})"`)
	pagePurchased = regexp.MustCompile(`Purchased on <time datetime="([^"]{1,40})"`)
	pageRow       = regexp.MustCompile(`(?s)<tr[^>]*>(.*?)</tr>`)
	pageWallet    = regexp.MustCompile(`(?s)href="https://[a-z.]{1,40}/address/([A-Za-z0-9_-]{48})" class="tm-wallet"[^>]*>(.*?)</a>`)
	pageDomain    = regexp.MustCompile(`<span class="short">([^<]{1,140})</span>`)
	pageNumber    = regexp.MustCompile(`tm-section-header-domain">(\+888[0-9 ]{1,24})<`)
)

func (p FragmentPage) name() (kind, value string) {
	if p.Number != "" {
		return "number", p.Number
	}
	return "username", p.Username
}

// headed reports whether the page is the one for this name.
func headed(page, kind, value string) bool {
	if kind == "username" {
		return strings.Contains(page, `<span class="subdomain">`+value+`</span>`)
	}
	found := pageNumber.FindStringSubmatch(page)
	return found != nil && strings.NewReplacer("+", "", " ", "").Replace(found[1]) == value
}

func walletIn(cell string) *FragmentWallet {
	found := pageWallet.FindStringSubmatch(cell)
	if found == nil {
		return nil
	}
	wallet := &FragmentWallet{Address: found[1]}
	if name := pageDomain.FindStringSubmatch(found[2]); name != nil {
		wallet.Name = html.UnescapeString(name[1])
	}
	return wallet
}

func priceIn(cell string) *money.Amount {
	found := fragmentPrice.FindStringSubmatch(cell)
	if found == nil {
		return nil
	}
	amount, err := money.Parse("GRAM", strings.ReplaceAll(found[1], ",", ""))
	if err != nil {
		return nil
	}
	return &amount
}

func timeIn(pattern *regexp.Regexp, text string) *time.Time {
	found := pattern.FindStringSubmatch(text)
	if found == nil {
		return nil
	}
	at, err := time.Parse(time.RFC3339, found[1])
	if err != nil {
		return nil
	}
	at = at.UTC()
	return &at
}

// bidInfo hands each column of a page's summary box to read.
func bidInfo(page string, read func(heading, cell string)) {
	_, summary, found := strings.Cut(page, `tm-section-bid-info">`)
	if !found {
		return
	}
	summary, _, _ = strings.Cut(summary, "</table>")
	headings := pageHeading.FindAllStringSubmatch(summary, -1)
	_, body, _ := strings.Cut(summary, "<tbody>")
	cells := strings.Split(body, "<td")[1:]
	for i := 0; i < len(headings) && i < len(cells); i++ {
		read(strings.TrimSuffix(headings[i][1], " *"), cells[i])
	}
}

// parseFragmentPage reads the page of one name. Another name's page, an unknown
// status or a history none of whose rows can be read is an error.
func parseFragmentPage(page, kind, value string) (FragmentPage, error) {
	result := FragmentPage{Username: value, Bids: []FragmentEntry{}, Ownership: []FragmentEntry{}, Offers: []FragmentEntry{}}
	if kind == "number" {
		result.Username, result.Number = "", value
	}
	changed := errors.New("unrecognised name page")
	status := pageStatus.FindStringSubmatch(page)
	if status == nil || !headed(page, kind, value) {
		return result, changed
	}
	if result.Status = fragmentStates[strings.ToLower(strings.TrimSpace(status[1]))]; result.Status == "" {
		return result, changed
	}
	result.EndsAt = timeIn(pageEnds, page)
	result.PurchasedAt = timeIn(pagePurchased, page)

	bidInfo(page, func(heading, cell string) {
		switch heading {
		case "Highest Bid":
			result.HighestBid = priceIn(cell)
		case "Bid Step":
			result.BidStep = priceIn(cell)
		case "Minimum Bid":
			result.MinimumBid = priceIn(cell)
		case "Sell Price":
			result.AskingPrice = priceIn(cell)
		case "Sale Price":
			result.SalePrice = priceIn(cell)
		case "Owner":
			result.Owner = walletIn(cell)
		}
	})

	for _, section := range strings.Split(page, `<h3 class="tm-section-header-text">`)[1:] {
		title, table, _ := strings.Cut(section, "<")
		table, _, _ = strings.Cut(table, "</table>")
		var entries *[]FragmentEntry
		var more *bool
		switch strings.TrimSpace(title) {
		case "Bid History":
			entries, more = &result.Bids, &result.MoreBids
		case "Ownership History":
			entries, more = &result.Ownership, &result.MoreOwnership
		case "Latest Offers":
			entries, more = &result.Offers, &result.MoreOffers
		default:
			continue
		}
		*more = strings.Contains(table, "js-load-more")
		for _, row := range pageRow.FindAllStringSubmatch(table, 100) {
			at := timeIn(fragmentTime, row[1])
			if at == nil {
				continue
			}
			*entries = append(*entries, FragmentEntry{
				Price: priceIn(row[1]), Transferred: strings.Contains(row[1], ">Transferred<"),
				At: *at, Wallet: walletIn(row[1]),
			})
		}
		if strings.Contains(table, "<td>") && len(*entries) == 0 {
			return result, changed
		}
	}
	return result, nil
}

// page reads one name's page. Fragment answers a name it has no page for with a
// redirect to its search. With a store, the history holds every entry seen, and
// the last stored page answers when Fragment cannot be read.
func (f *FragmentSearch) page(ctx context.Context, kind, value string, now time.Time) (FragmentPage, error) {
	key := kind + "/" + value
	f.mu.Lock()
	cached, ok := f.pages[key]
	f.mu.Unlock()
	if ok && now.Sub(cached.ObservedAt) < fragmentMarketTTL {
		return cached, nil
	}
	result, err := f.readPage(ctx, kind, value, now)
	if errors.Is(err, errNoFragmentPage) {
		return FragmentPage{}, err
	}
	if err != nil {
		if f.Store != nil {
			if stored, storeErr := f.Store.Page(ctx, kind, value); storeErr == nil {
				stored.Stored = true
				return stored, err
			}
		}
		return FragmentPage{}, err
	}
	f.keep(ctx, func(ctx context.Context) error {
		if err := f.Store.SavePage(ctx, result); err != nil {
			return err
		}
		all, err := f.Store.Page(ctx, kind, value)
		if err == nil {
			result.Bids, result.Ownership, result.Offers = all.Bids, all.Ownership, all.Offers
		}
		return err
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pages == nil || len(f.pages) >= fragmentCacheSize {
		f.pages = map[string]FragmentPage{}
	}
	f.pages[key] = result
	return result, nil
}

func (f *FragmentSearch) readPage(ctx context.Context, kind, value string, now time.Time) (FragmentPage, error) {
	body, err := f.fetch(ctx, kind+"/"+url.PathEscape(value), now)
	if err != nil {
		return FragmentPage{}, err
	}
	result, err := parseFragmentPage(body, kind, value)
	if err != nil {
		return FragmentPage{}, err
	}
	result.Source, result.ObservedAt = "fragment.com", now.UTC()
	return result, nil
}

func (s *Server) nameFragment(w http.ResponseWriter, r *http.Request) {
	kind, raw := "username", r.PathValue("username")
	if raw == "" {
		kind, raw = "number", r.PathValue("number")
	}
	value, err := normalizeNameValue(kind, raw)
	if err != nil || len(value) < 4 || len(value) > 32 {
		s.problem(w, 400, "VALIDATION_FAILED", "A username has 4 to 32 characters; a number starts with 888.")
		return
	}
	if !s.fragmentReady(w) {
		return
	}
	page, err := s.options.Fragment.page(r.Context(), kind, value, time.Now())
	if errors.Is(err, errNoFragmentPage) {
		s.problem(w, 404, "NAME_NOT_FOUND", "Fragment has no page for this name.")
		return
	}
	if err != nil && !page.Stored {
		s.fragmentProblem(w, err)
		return
	}
	s.json(w, 200, page)
}
