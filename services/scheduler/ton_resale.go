package scheduler

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lochin-app/lochin/libs/listingdiff"
	"github.com/lochin-app/lochin/libs/resalepoll"
	"github.com/lochin-app/lochin/libs/sources"
	"github.com/lochin-app/lochin/libs/toncenter"
)

// ErrLiveEndpointMissing is returned by a LiveTONSource with no
// configured collection-items fetcher (for example the zero value).
// A configured source (ton_live.go) enumerates collection membership
// for real through libs/tonapi's bounded paged reader, so this error
// now means only "no live enumeration endpoint is configured in this
// process", not "no paged endpoint exists". Price-bearing resale
// sweeps through such a configured source fail with
// ErrResalePriceUnavailable instead (see ton_live.go): the TonAPI
// sale shape documents prices but carries no slug/num, so no
// slug-bearing listing can be populated honestly from it; priced
// observations surface through enriched enumeration (ton_sale.go).
// No unofficial venue tokens/APIs and no HTML scraping are used
// anywhere in this package.
var ErrLiveEndpointMissing = errors.New("live TON collection enumeration not configured (no TonAPI fetcher)")

// LiveEndpointMissingDetail is the operator-facing statement of the gap.
const LiveEndpointMissingDetail = "live TON enumeration requires a configured TonAPI collection-items fetcher (external credentials) — none configured in this process; slug-bearing TON listings remain unavailable (see ErrResalePriceUnavailable)"

// TONSource is the paged TON resale boundary a live adapter must fill.
// Pages carry validated sources.Listing values (source "ton", market
// getgems/fragment) in most-recently-repriced-first order, exactly like
// resalepoll.Page but without resalepoll.Sweep's telegram-market
// constraint (see TONSweep).
type TONSource interface {
	TONPage(ctx context.Context, giftID, offset string, limit int) (resalepoll.Page, error)
}

// LiveTONSource is the live TON adapter. With no Fetcher configured
// (the zero value) it fails closed with ErrLiveEndpointMissing and
// makes no network call, preserving the historical placeholder
// behavior. With a Fetcher and an explicit gift_id ->
// collection-address mapping it enumerates real collection
// membership through libs/tonapi (TONEnumerationPage, ton_live.go).
// With a SaleFetcher also configured, enumeration pages are
// enriched per item with priced sale observations (ton_sale.go) and
// SaleChecked reports true; price-bearing TONPage calls still fail
// closed with ErrResalePriceUnavailable for mapped gifts and
// ErrCollectionUnmapped for unmapped ones, because neither the
// enumeration shape nor the documented sale shape carries a
// slug/num from which a sources.Listing could be built honestly
// (TONSaleToListing takes caller-observed slug/num instead).
type LiveTONSource struct {
	// Fetcher is the bounded paged collection-items reader
	// (*tonapi.Client satisfies it). Nil means enumeration is not
	// configured in this process.
	Fetcher TONCollectionItemsFetcher
	// SaleFetcher is the bounded per-item sale reader
	// (*tonapi.Client satisfies it). Nil means enumeration runs
	// unenriched: SaleChecked stays false and no price is reported.
	SaleFetcher TONSaleFetcher
	// SaleLimiter, when non-nil, spaces sale-fetch starts (the
	// sweep injects its shared limiter into a copy of this source).
	SaleLimiter *Limiter
	// SaleTimeout, when > 0, bounds each sale fetch.
	SaleTimeout time.Duration
	// Mapping is the explicit configured gift_id -> TON collection
	// mapping. The zero value maps nothing: every gift is unmapped
	// and skipped, never guessed from an address.
	Mapping TONCollectionMappings
}

var _ TONSource = LiveTONSource{}

// TONPage is the price-bearing resale page path. It never returns a
// fabricated listing: unconfigured sources fail with
// ErrLiveEndpointMissing, unmapped gifts with
// ErrCollectionUnmapped, and mapped gifts with
// ErrResalePriceUnavailable (statically, without a network call —
// the documented TonAPI sale shape evidences prices but carries no
// slug/num, so no slug-bearing listing can be built from it; priced
// observations surface through enriched enumeration instead).
func (s LiveTONSource) TONPage(ctx context.Context, giftID, offset string, limit int) (resalepoll.Page, error) {
	if err := ctx.Err(); err != nil {
		return resalepoll.Page{}, err
	}
	if !positiveGiftID(giftID) {
		return resalepoll.Page{}, ErrInvalid
	}
	if s.Fetcher == nil {
		return resalepoll.Page{}, ErrLiveEndpointMissing
	}
	if _, ok := s.Mapping.CollectionForGift(giftID); !ok {
		return resalepoll.Page{}, ErrCollectionUnmapped
	}
	return resalepoll.Page{}, ErrResalePriceUnavailable
}

// ResalePage gives LiveTONSource the resalepoll.Source signature. It
// exists so interface inventories are explicit; resalepoll.Sweep would
// reject any non-telegram listing anyway, so the scheduler drives TON
// through TONSweep, never resalepoll.Sweep.
func (s LiveTONSource) ResalePage(ctx context.Context, giftID, offset string, limit int) (resalepoll.Page, error) {
	return s.TONPage(ctx, giftID, offset, limit)
}

var _ resalepoll.Source = LiveTONSource{}

// FixtureTONSource is the recorded-fixture-backed TONSource: validated
// TON listings grouped by gift, paged exactly like ReplaySource.
type FixtureTONSource struct {
	byGift map[string][]sources.Listing
}

var (
	_ TONSource         = (*FixtureTONSource)(nil)
	_ resalepoll.Source = (*FixtureTONSource)(nil)
)

func NewFixtureTONSource(listings []sources.Listing) (*FixtureTONSource, error) {
	byGift := map[string][]sources.Listing{}
	seen := map[string]bool{}
	for _, l := range listings {
		if !positiveGiftID(l.GiftID) || l.Meta.Source != "ton" ||
			(l.Market != "getgems" && l.Market != "fragment") ||
			l.Validate(l.Meta.ObservedAt) != nil {
			return nil, ErrInvalid
		}
		key := l.GiftID + "\x00" + l.Slug + "\x00" + l.Market
		if seen[key] {
			return nil, fmt.Errorf("%w: duplicate fixture listing %s", ErrInvalid, l.Slug)
		}
		seen[key] = true
		byGift[l.GiftID] = append(byGift[l.GiftID], l)
	}
	return &FixtureTONSource{byGift: byGift}, nil
}

func NewFixtureTONSourceFromJSON(data []byte) (*FixtureTONSource, error) {
	listings, err := decodeListingsJSON(data)
	if err != nil {
		return nil, err
	}
	return NewFixtureTONSource(listings)
}

// TONPage serves fixture pages by numeric-index offset. Unknown
// collections fail closed with ErrNoFixtureData (missing data is not a
// complete empty market).
func (s *FixtureTONSource) TONPage(ctx context.Context, giftID, offset string, limit int) (resalepoll.Page, error) {
	if err := ctx.Err(); err != nil {
		return resalepoll.Page{}, err
	}
	if !positiveGiftID(giftID) || limit < 1 || limit > sources.MaxPageSize {
		return resalepoll.Page{}, ErrInvalid
	}
	items, ok := s.byGift[giftID]
	if !ok {
		return resalepoll.Page{}, ErrNoFixtureData
	}
	start := 0
	if offset != "" {
		n := 0
		for _, c := range offset {
			if c < '0' || c > '9' {
				return resalepoll.Page{}, ErrInvalid
			}
			n = n*10 + int(c-'0')
			if n > len(items) {
				return resalepoll.Page{}, ErrInvalid
			}
		}
		if len(offset) > 1 && offset[0] == '0' {
			return resalepoll.Page{}, ErrInvalid
		}
		start = n
	}
	end := start + limit
	if end > len(items) {
		end = len(items)
	}
	page := resalepoll.Page{Listings: append([]sources.Listing(nil), items[start:end]...)}
	if end < len(items) {
		page.NextOffset = fmt.Sprintf("%d", end)
		page.HasMore = true
	}
	return page, nil
}

// ResalePage exposes the resalepoll.Source signature over the same
// fixture pages. Note resalepoll.Sweep rejects non-telegram markets;
// this method exists for interface completeness, and the scheduler
// uses TONPage+TONSweep for TON diffs.
func (s *FixtureTONSource) ResalePage(ctx context.Context, giftID, offset string, limit int) (resalepoll.Page, error) {
	return s.TONPage(ctx, giftID, offset, limit)
}

// IndexedSaleToListing maps one active indexed fixed-price sale fact
// to a listing observation. It fails closed unless the sale is known
// active (is_complete explicitly false) with a positive exact price;
// completion is never inferred as sale.completed here. ListedAt comes
// from the provider creation time when present; PriceChangedAt is the
// observation time (first-seen semantics, as in the tg-ingest listing
// normalizer). Callers must only pass currency GRAM, the provisional
// TON native convention; the function refuses any other currency.
func IndexedSaleToListing(sale toncenter.IndexedSale, giftID, slug string, num uint32, market, currency string, observedAt time.Time) (sources.Listing, error) {
	if sale.Validate() != nil || sale.IsComplete == nil || *sale.IsComplete ||
		sale.FullPrice == nil || *sale.FullPrice == "0" || currency != "GRAM" ||
		(market != "getgems" && market != "fragment") || observedAt.IsZero() {
		return sources.Listing{}, ErrInvalid
	}
	listedAt := observedAt
	if sale.CreatedAtUnix != nil {
		listedAt = time.Unix(int64(*sale.CreatedAtUnix), 0).UTC()
		if listedAt.After(observedAt) {
			return sources.Listing{}, ErrInvalid
		}
	}
	listing := sources.Listing{
		Meta:           sources.Meta{SchemaVersion: 1, Source: "ton", Provider: "toncenter", ObservedAt: observedAt},
		GiftID:         giftID,
		Slug:           slug,
		Num:            num,
		Market:         market,
		Currency:       currency,
		PriceNative:    *sale.FullPrice,
		ListedAt:       listedAt,
		PriceChangedAt: observedAt,
	}
	if listing.Validate(observedAt) != nil {
		return sources.Listing{}, ErrInvalid
	}
	return listing, nil
}

// TONSweep mirrors resalepoll.Sweep semantics for TON-market listings:
// default-order pages, early stop after a run of unchanged listings,
// removals only on a complete sweep. Both maxPages and maxItems bound
// accumulation; exceeding either fails closed with no events. Previous
// and observed listings must belong to giftID, carry source "ton" and
// a getgems/fragment market.
func TONSweep(ctx context.Context, src TONSource, giftID string, previous []sources.Listing, pageSize, threshold, maxPages, maxItems int) (resalepoll.Result, error) {
	if src == nil || !positiveGiftID(giftID) || pageSize < 1 || pageSize > sources.MaxPageSize ||
		threshold < 1 || threshold > 10000 || maxPages < 1 || maxItems < 1 {
		return resalepoll.Result{}, ErrInvalid
	}
	for _, l := range previous {
		if l.GiftID != giftID || l.Meta.Source != "ton" || (l.Market != "getgems" && l.Market != "fragment") {
			return resalepoll.Result{}, ErrInvalid
		}
	}
	prevByKey := make(map[string]sources.Listing, len(previous))
	for _, l := range previous {
		prevByKey[l.Slug+"\x00"+l.Market] = l
	}
	var fetched []sources.Listing
	offset := ""
	complete := false
	pages := 0
	run := 0
	for {
		if err := ctx.Err(); err != nil {
			return resalepoll.Result{}, err
		}
		if pages >= maxPages {
			return resalepoll.Result{}, ErrInvalid
		}
		page, err := src.TONPage(ctx, giftID, offset, pageSize)
		if err != nil {
			return resalepoll.Result{}, err
		}
		pages++
		if len(page.Listings) > pageSize {
			return resalepoll.Result{}, ErrSourceProtocol
		}
		for _, l := range page.Listings {
			if l.GiftID != giftID || l.Meta.Source != "ton" || (l.Market != "getgems" && l.Market != "fragment") {
				return resalepoll.Result{}, ErrInvalid
			}
			if before, ok := prevByKey[l.Slug+"\x00"+l.Market]; ok &&
				before.Currency == l.Currency && before.PriceNative == l.PriceNative {
				run++
			} else {
				run = 0
			}
		}
		fetched = append(fetched, page.Listings...)
		if len(fetched) > maxItems {
			return resalepoll.Result{}, ErrTooManyItems
		}
		if !page.HasMore {
			complete = true
			break
		}
		if run >= threshold {
			break // early termination: partial, no removals
		}
		if len(page.Listings) == 0 || page.NextOffset == "" || page.NextOffset == offset {
			return resalepoll.Result{}, ErrInvalid
		}
		offset = page.NextOffset
	}
	next := fetched
	if !complete {
		seen := make(map[string]bool, len(fetched))
		for _, l := range fetched {
			seen[l.Slug+"\x00"+l.Market] = true
		}
		for _, l := range previous {
			if !seen[l.Slug+"\x00"+l.Market] {
				next = append(next, l)
			}
		}
	}
	evs, err := listingdiff.Diff(previous, next, latestObserved(fetched, previous))
	if err != nil {
		return resalepoll.Result{}, ErrInvalid
	}
	return resalepoll.Result{Events: evs, Observed: fetched, Complete: complete, Pages: pages}, nil
}

func latestObserved(sets ...[]sources.Listing) time.Time {
	var latest time.Time
	for _, set := range sets {
		for _, l := range set {
			if l.Meta.ObservedAt.After(latest) {
				latest = l.Meta.ObservedAt
			}
		}
	}
	return latest
}
