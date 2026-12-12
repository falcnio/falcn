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

// ErrLiveEndpointMissing is returned by LiveTONSource. The existing
// libs/toncenter clients expose only single-binding reads:
//
//   - CaptureSale: one GET /api/v3/nft/sales?address=<one contract>,
//     decoded by DecodeIndexedSale which requires at most one row and
//     an exact contract+NFT binding match.
//   - CaptureFixPriceGetter: one account's get_fix_price_data_v4 getter.
//   - CaptureAuction / CaptureGetgemsAuctionGetter / CaptureTelemint:
//     likewise single-contract/single-account reads.
//
// No exported client method lists resale listings for a collection
// (or NFT) with pagination, Client.get is private, and there is no
// collection-address -> gift_id mapping input. The precise missing
// pieces for a live adapter are: (1) an exported bounded paged query
// (sales filtered by collection/NFT with limit+offset) over a provider
// resale index, (2) that collection mapping, and (3) approval to read
// IndexedSale.FullPrice as GRAM nano-units — toncenter deliberately
// does not assert its unit/scale, and is_complete alone never means
// sale.completed. Until those exist, live TON resale enumeration fails
// closed here instead of fabricating pages. No unofficial venue
// tokens/APIs and no HTML scraping are used anywhere in this package.
var ErrLiveEndpointMissing = errors.New("live paged TON resale endpoint unavailable in toncenter clients")

// LiveEndpointMissingDetail is the operator-facing statement of the gap.
const LiveEndpointMissingDetail = "toncenter clients expose only single-binding reads (CaptureSale, CaptureFixPriceGetter, CaptureAuction, CaptureGetgemsAuctionGetter, CaptureTelemint); no paged collection-scoped resale-list query is exported"

// TONSource is the paged TON resale boundary a live adapter must fill.
// Pages carry validated sources.Listing values (source "ton", market
// getgems/fragment) in most-recently-repriced-first order, exactly like
// resalepoll.Page but without resalepoll.Sweep's telegram-market
// constraint (see TONSweep).
type TONSource interface {
	TONPage(ctx context.Context, giftID, offset string, limit int) (resalepoll.Page, error)
}

// LiveTONSource is the live TON adapter placeholder. It holds no
// client calls until the paged endpoint exists; TONPage always fails
// closed with ErrLiveEndpointMissing.
type LiveTONSource struct {
	// Client is retained so a future paged method has its transport;
	// it is never called by TONPage today.
	Client *toncenter.Client
}

var _ TONSource = LiveTONSource{}

func (s LiveTONSource) TONPage(ctx context.Context, giftID, offset string, limit int) (resalepoll.Page, error) {
	if err := ctx.Err(); err != nil {
		return resalepoll.Page{}, err
	}
	return resalepoll.Page{}, ErrLiveEndpointMissing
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
