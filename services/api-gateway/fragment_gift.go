package gateway

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/falcnio/falcn/libs/money"
)

// Fragment's page for a gift shows the wallet holding its NFT and the latest
// ownership changes. It is read when someone opens that gift, only for a gift
// seen on chain, within the limit shared with names (ADR 0045). Nothing else on
// the page is read: some carry the original recipient's name.

// FragmentGift is one gift as Fragment shows it.
type FragmentGift struct {
	Slug string `json:"slug"`
	// Owner holds the NFT: a marketplace's sale contract while listed there.
	Owner    *FragmentWallet `json:"owner,omitempty"`
	MintedAt *time.Time      `json:"minted_at,omitempty"`
	// The last sale made on Fragment itself.
	SalePrice     *money.Amount   `json:"sale_price,omitempty"`
	PurchasedAt   *time.Time      `json:"purchased_at,omitempty"`
	Ownership     []FragmentEntry `json:"ownership"`
	MoreOwnership bool            `json:"more_ownership"`
	Source        string          `json:"source"`
	ObservedAt    time.Time       `json:"observed_at"`
	// Stored: Fragment could not be read just now; this is what was read then.
	Stored bool `json:"stored,omitempty"`
}

const fragmentGiftTTL = fragmentCacheTTL

var (
	giftMinted = regexp.MustCompile(`Minted on <time datetime="([^"]{1,40})"`)
	giftSlug   = regexp.MustCompile(`^[a-z0-9]{1,64}-[1-9][0-9]{0,9}$`)
	// No gift was an NFT before this; Fragment has shown 1970 for a mint.
	firstGiftNFT = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
)

func giftTime(pattern *regexp.Regexp, text string) *time.Time {
	at := timeIn(pattern, text)
	if at == nil || at.Before(firstGiftNFT) {
		return nil
	}
	return at
}

// giftWallet keeps a domain only when it is a TON one: a .t.me domain is a
// Telegram username.
func giftWallet(cell string) *FragmentWallet {
	wallet := walletIn(cell)
	if wallet != nil && !strings.HasSuffix(wallet.Name, ".ton") {
		wallet.Name = ""
	}
	return wallet
}

// parseFragmentGift reads the page of one gift, given its slug in lower case.
// Another gift's page, or one without a readable history, is an error: a changed
// layout must never read as "no history".
func parseFragmentGift(page, slug string) (FragmentGift, error) {
	result := FragmentGift{Slug: slug, Ownership: []FragmentEntry{}}
	changed := errors.New("unrecognised gift page")
	_, main, found := strings.Cut(page, "<main")
	main, _, _ = strings.Cut(main, "</main>")
	if !found || !strings.Contains(main, "https://nft.fragment.com/gift/"+slug+".") {
		return result, changed
	}
	bidInfo(main, func(heading, cell string) {
		switch heading {
		case "Owner":
			result.Owner = giftWallet(cell)
		case "Sale Price":
			result.SalePrice = priceIn(cell)
		}
	})
	result.PurchasedAt = giftTime(pagePurchased, main)

	_, table, _ := strings.Cut(main, `<h3 class="tm-section-header-text">Ownership History</h3>`)
	table, _, _ = strings.Cut(table, "</table>")
	result.MoreOwnership = strings.Contains(table, "js-load-more")
	wallets := 0
	for _, row := range pageRow.FindAllStringSubmatch(table, 100) {
		at := giftTime(fragmentTime, row[1])
		if at == nil {
			continue
		}
		entry := FragmentEntry{
			At: *at, Price: priceIn(row[1]), Wallet: giftWallet(row[1]),
			Minted: strings.Contains(row[1], ">Minted<"), Transferred: strings.Contains(row[1], ">Transferred<"),
		}
		if entry.Wallet != nil {
			wallets++
		}
		if entry.Minted {
			result.MintedAt = at
		}
		result.Ownership = append(result.Ownership, entry)
	}
	if wallets == 0 {
		return result, changed
	}
	// A cut off history no longer shows the mint; the summary may.
	if result.MintedAt == nil {
		result.MintedAt = giftTime(giftMinted, main)
	}
	return result, nil
}

// giftRead is the last answer for one gift, held in memory.
type giftRead struct {
	gift FragmentGift
	err  error
	at   time.Time
}

// gift answers for one on-chain gift, given its slug in lower case: from memory
// or the store while the last read is recent, else from Fragment. When Fragment
// cannot be read or has no page now, the stored copy is returned, marked as
// stored, together with the error.
func (f *FragmentSearch) gift(ctx context.Context, slug string, now time.Time) (FragmentGift, error) {
	f.mu.Lock()
	held, ok := f.gifts[slug]
	f.mu.Unlock()
	if ok && now.Sub(held.at) < fragmentGiftTTL {
		return held.gift, held.err
	}
	var stored *FragmentGift
	if f.Store != nil {
		if kept, err := f.Store.Gift(ctx, slug); err == nil {
			if now.Sub(kept.ObservedAt) < fragmentGiftTTL {
				return kept, nil
			}
			kept.Stored = true
			stored = &kept
		}
	}

	var result FragmentGift
	body, err := f.fetch(ctx, "gift/"+slug, now)
	if err == nil {
		result, err = parseFragmentGift(body, slug)
	}
	switch {
	case err == nil:
		result.Source, result.ObservedAt = "fragment.com", now.UTC()
		f.keep(ctx, func(ctx context.Context) error {
			if err := f.Store.SaveGift(ctx, result); err != nil {
				return err
			}
			all, err := f.Store.Gift(ctx, slug)
			if err == nil {
				result.Ownership, result.MintedAt = all.Ownership, all.MintedAt
			}
			return err
		})
	case errors.Is(err, errNoFragmentPage):
		// Held like a page, so that opening it again does not read again.
		if stored != nil {
			result = *stored
		}
	default:
		if stored != nil {
			return *stored, err
		}
		return FragmentGift{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.gifts == nil || len(f.gifts) >= fragmentCacheSize {
		f.gifts = map[string]giftRead{}
	}
	f.gifts[slug] = giftRead{gift: result, err: err, at: now}
	return result, err
}

func (s *Server) itemFragment(w http.ResponseWriter, r *http.Request) {
	source, ok := s.itemsSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is not connected.")
		return
	}
	if s.options.Fragment == nil || len(s.keyDigests) == 0 {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Gift history is unavailable.")
		return
	}
	item, err := source.Item(r.Context(), r.PathValue("slug"))
	if errors.Is(err, ErrNotFound) {
		s.problem(w, 404, "ITEM_NOT_FOUND", "Item not found.")
		return
	}
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Item projection is unavailable.")
		return
	}
	slug := strings.ToLower(item.Slug)
	if item.NFTAddress == nil || !giftSlug.MatchString(slug) {
		s.problem(w, 404, "GIFT_NOT_ON_CHAIN", "This gift has not been seen on the TON blockchain.")
		return
	}
	gift, err := s.options.Fragment.gift(r.Context(), slug, time.Now())
	switch {
	case err == nil || gift.Stored:
		gift.Slug = item.Slug
		s.json(w, 200, gift)
	case errors.Is(err, errNoFragmentPage):
		s.problem(w, 404, "GIFT_PAGE_NOT_FOUND", "Fragment has no page for this gift.")
	case errors.Is(err, errLookupBusy):
		w.Header().Set("Retry-After", "30")
		s.problem(w, 429, "RATE_LIMITED", "Reads of Fragment are busy.")
	default:
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "Could not read this gift's page.")
	}
}
