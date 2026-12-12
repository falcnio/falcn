package scheduler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
	"github.com/lochin-app/lochin/libs/tonapi"
)

// Live TON enumeration wiring (plan 6.3.1/6.3.4).
//
// What is real: bounded paged enumeration of a TON collection's
// indexed items through libs/tonapi's CaptureCollectionItemsPage
// (GET /v2/nfts/collections/{collection}/items with offset/limit),
// decoded by DecodeCollectionItemsPage which selects only
// address/index/collection per item — owner, preview, metadata and
// every other provider field are never decoded, and a present item
// collection must agree with the requested collection. Given an
// explicit configured gift_id -> collection-address mapping, the
// enumeration returns one page in scheduler TON shape
// (TONEnumerationPage) carrying membership facts only.
//
// What is not real, by evidence: resale prices. No in-repo recorded
// TonAPI fixture evidences a sale/price field in the collection-item
// shape — tests/recorded/ton-nft-comparison (tonapi_nft item:
// address/collection/index/hashes only),
// tests/recorded/tonapi-onchain-share (counts only, privacy
// collection-count-only) and tests/recorded/tonapi-nft-getter
// (getter index/collection only) carry none, and libs/tonapi's
// decoder deliberately carries no price. (The toncenter fixprice
// fixture's full_price_native belongs to a different provider and
// shape — a single-contract getter whose recorded value is a
// completed sale at price 0 — and toncenter deliberately asserts no
// unit for IndexedSale.FullPrice; neither proves a TonAPI
// enumeration price.) TONEnumerationPage therefore has no price
// field at all, and price-bearing sweeps fail closed with
// ErrResalePriceUnavailable. sources.Listing validation requires a
// positive price, so membership facts can never be laundered into
// listings: enumeration sweeps surface counts and emit no events,
// in particular never listing.created.
//
// The int64 provider index is preserved as a decimal string (or
// null) and is never converted into a gift num or slug: recorded
// evidence shows the TonAPI int64 index of ChillFlame-337 is
// -3824455680331982542, which is not a num. No slug is constructed
// from an address or an index.

var (
	// ErrResalePriceUnavailable marks a price-bearing TON resale
	// sweep over the live enumeration source. The enumeration shape
	// evidences no price, so the sweep fails closed with this
	// explicit error instead of fabricating one.
	ErrResalePriceUnavailable = errors.New("TON resale price unavailable from enumeration source")
	// ErrCollectionUnmapped marks a gift with no entry in the
	// explicit configured collection mapping. Unmapped collections
	// are skipped with this reason, never guessed from an address.
	ErrCollectionUnmapped = errors.New("TON collection mapping unavailable for gift")
)

// ResalePriceUnavailableDetail is the operator-facing statement.
const ResalePriceUnavailableDetail = "TonAPI collection enumeration evidences no sale/price field in any in-repo recorded fixture, so live TON resale prices are unavailable; membership enumeration runs without prices and emits no listing events"

// TONCollectionMapping is one explicit gift_id -> TON collection
// association. It is configuration supplied by an operator from
// observed evidence (for example a Telegram item's gift_address
// resolving to its parent collection, plan 6.3.2); it is never
// derived from the address itself.
type TONCollectionMapping struct {
	GiftID            string `json:"gift_id"`
	CollectionAddress string `json:"collection_address"`
}

// TONCollectionMappings is the validated explicit mapping. The zero
// value maps nothing.
type TONCollectionMappings struct {
	byGift       map[string]string
	byCollection map[string]string
}

// validTONCollectionAddress reuses libs/tonapi's canonical-address
// validation through its public page validator (an empty page over
// the address is valid iff the address is canonical raw form).
func validTONCollectionAddress(address string) bool {
	page := tonapi.CollectionPage{
		CollectionAddress: address,
		Limit:             1,
		Items:             []tonapi.CollectionItem{},
	}
	return page.Validate() == nil
}

// NewTONCollectionMappings validates explicit mapping entries:
// canonical positive gift ids, canonical raw collection addresses,
// and no duplicate gift or collection.
func NewTONCollectionMappings(entries []TONCollectionMapping) (TONCollectionMappings, error) {
	out := TONCollectionMappings{
		byGift:       make(map[string]string, len(entries)),
		byCollection: make(map[string]string, len(entries)),
	}
	for _, e := range entries {
		if !positiveGiftID(e.GiftID) || !validTONCollectionAddress(e.CollectionAddress) {
			return TONCollectionMappings{}, ErrInvalid
		}
		if _, dup := out.byGift[e.GiftID]; dup {
			return TONCollectionMappings{}, fmt.Errorf("%w: duplicate gift_id in TON collection mapping", ErrInvalid)
		}
		if _, dup := out.byCollection[e.CollectionAddress]; dup {
			return TONCollectionMappings{}, fmt.Errorf("%w: duplicate collection address in TON collection mapping", ErrInvalid)
		}
		out.byGift[e.GiftID] = e.CollectionAddress
		out.byCollection[e.CollectionAddress] = e.GiftID
	}
	return out, nil
}

// LoadTONCollectionMappingsJSON parses the closed mapping file
// format: a JSON array of {"gift_id", "collection_address"} objects.
// Unknown fields, trailing data and oversize input fail closed.
func LoadTONCollectionMappingsJSON(data []byte) (TONCollectionMappings, error) {
	if len(data) == 0 || len(data) > sources.MaxObservationBytes {
		return TONCollectionMappings{}, ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var entries []TONCollectionMapping
	if err := dec.Decode(&entries); err != nil {
		return TONCollectionMappings{}, ErrInvalid
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return TONCollectionMappings{}, ErrInvalid
	}
	return NewTONCollectionMappings(entries)
}

// CollectionForGift returns the mapped TON collection address for a
// gift_id, if explicitly configured.
func (m TONCollectionMappings) CollectionForGift(giftID string) (string, bool) {
	address, ok := m.byGift[giftID]
	return address, ok
}

// GiftForCollection returns the gift_id mapped to a TON collection
// address, if explicitly configured.
func (m TONCollectionMappings) GiftForCollection(collectionAddress string) (string, bool) {
	giftID, ok := m.byCollection[collectionAddress]
	return giftID, ok
}

// Len returns the number of explicit mappings.
func (m TONCollectionMappings) Len() int { return len(m.byGift) }

// TONCollectionItemsFetcher is the bounded paged collection-items
// reader the live source needs. *tonapi.Client satisfies it.
type TONCollectionItemsFetcher interface {
	CaptureCollectionItemsPage(ctx context.Context, collectionAddress string, offset, limit int) (tonapi.CollectionPage, tonapi.Call, error)
}

var _ TONCollectionItemsFetcher = (*tonapi.Client)(nil)

// TONEnumerationSource is the membership-enumeration boundary. It
// returns scheduler-shaped enumeration pages, never listings.
type TONEnumerationSource interface {
	TONEnumerationPage(ctx context.Context, giftID string, offset, limit int) (TONEnumerationPage, error)
}

var _ TONEnumerationSource = LiveTONSource{}

// TONEnumerationItem is one membership fact: the NFT address and the
// provider's signed int64 index as a decimal string (null when the
// provider did not report one). There is deliberately no slug, num,
// owner or price field: none is evidenced by the enumeration shape,
// and the index is not a gift num.
type TONEnumerationItem struct {
	Address string  `json:"address"`
	Index   *string `json:"index"`
}

func (i TONEnumerationItem) Validate() error {
	return tonapi.CollectionItem{Address: i.Address, Index: i.Index}.Validate()
}

// TONEnumerationPage is one bounded offset page of collection
// membership in scheduler shape. Termination mirrors libs/tonapi:
// a short page proves exhaustion, a full page never does, so
// HasMore is exactly len(Items) == Limit and the provider total is
// recorded when present but never trusted for termination. The
// page carries no price: prices are unavailable from this source
// by construction.
type TONEnumerationPage struct {
	GiftID            string               `json:"gift_id"`
	CollectionAddress string               `json:"collection_address"`
	Offset            int                  `json:"offset"`
	Limit             int                  `json:"limit"`
	Items             []TONEnumerationItem `json:"items"`
	Total             *int64               `json:"total"`
	HasMore           bool                 `json:"has_more"`
	NextOffset        *int                 `json:"next_offset"`
	ObservedAt        time.Time            `json:"observed_at"`
}

const maxTONEnumerationOffset = 100000000

func validTONEnumerationParams(giftID string, offset, limit int) bool {
	return positiveGiftID(giftID) && offset >= 0 && offset <= maxTONEnumerationOffset &&
		limit >= 1 && limit <= tonapi.MaxCollectionItemsLimit
}

// Validate checks the scheduler-shaped page, including per-item
// tonapi validity and within-page address/index uniqueness (the
// libs/tonapi decode rules, re-checked defensively for fakes).
func (p TONEnumerationPage) Validate() error {
	if !validTONEnumerationParams(p.GiftID, p.Offset, p.Limit) ||
		!validTONCollectionAddress(p.CollectionAddress) ||
		p.Items == nil || len(p.Items) > p.Limit {
		return ErrInvalid
	}
	if p.Total != nil && *p.Total < 0 {
		return ErrInvalid
	}
	full := len(p.Items) == p.Limit
	if p.HasMore != full {
		return ErrInvalid
	}
	if full {
		want := p.Offset + len(p.Items)
		if p.NextOffset == nil || *p.NextOffset != want {
			return ErrInvalid
		}
	} else if p.NextOffset != nil {
		return ErrInvalid
	}
	seenAddresses := make(map[string]bool, len(p.Items))
	seenIndexes := make(map[string]bool, len(p.Items))
	for _, item := range p.Items {
		if item.Validate() != nil {
			return ErrInvalid
		}
		if seenAddresses[item.Address] {
			return ErrInvalid
		}
		seenAddresses[item.Address] = true
		if item.Index != nil {
			if seenIndexes[*item.Index] {
				return ErrInvalid
			}
			seenIndexes[*item.Index] = true
		}
	}
	return nil
}

// TONEnumerationPageFromTonAPI converts one validated libs/tonapi
// collection page into scheduler shape. The per-item collection
// (already proven equal to the requested collection by the tonapi
// decode) is represented by the page-level address; owner and every
// other provider field were never decoded and cannot appear here.
func TONEnumerationPageFromTonAPI(giftID string, page tonapi.CollectionPage, call tonapi.Call) (TONEnumerationPage, error) {
	if page.Validate() != nil {
		return TONEnumerationPage{}, ErrInvalid
	}
	out := TONEnumerationPage{
		GiftID:            giftID,
		CollectionAddress: page.CollectionAddress,
		Offset:            page.Offset,
		Limit:             page.Limit,
		Items:             make([]TONEnumerationItem, 0, len(page.Items)),
		Total:             page.Total,
		HasMore:           page.HasMore,
		NextOffset:        page.NextOffset,
		ObservedAt:        call.ObservedAt,
	}
	for _, item := range page.Items {
		converted := TONEnumerationItem{Address: item.Address}
		if item.Index != nil {
			v := *item.Index
			converted.Index = &v
		}
		out.Items = append(out.Items, converted)
	}
	if out.Validate() != nil {
		return TONEnumerationPage{}, ErrInvalid
	}
	return out, nil
}

// TONEnumerationPage serves one bounded enumeration page for a
// mapped gift through the configured tonapi fetcher. An
// unconfigured fetcher fails with ErrLiveEndpointMissing before any
// mapping lookup; an unmapped gift fails with
// ErrCollectionUnmapped without a network call; a configured,
// mapped gift fetches exactly one bounded page.
func (s LiveTONSource) TONEnumerationPage(ctx context.Context, giftID string, offset, limit int) (TONEnumerationPage, error) {
	if err := ctx.Err(); err != nil {
		return TONEnumerationPage{}, err
	}
	if !validTONEnumerationParams(giftID, offset, limit) {
		return TONEnumerationPage{}, ErrInvalid
	}
	if s.Fetcher == nil {
		return TONEnumerationPage{}, ErrLiveEndpointMissing
	}
	collectionAddress, ok := s.Mapping.CollectionForGift(giftID)
	if !ok {
		return TONEnumerationPage{}, ErrCollectionUnmapped
	}
	page, call, err := s.Fetcher.CaptureCollectionItemsPage(ctx, collectionAddress, offset, limit)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return TONEnumerationPage{}, ctxErr
		}
		return TONEnumerationPage{}, err
	}
	if page.CollectionAddress != collectionAddress {
		return TONEnumerationPage{}, ErrSourceProtocol
	}
	return TONEnumerationPageFromTonAPI(giftID, page, call)
}

// TONEnumerationResult is the outcome of one bounded enumeration
// sweep. Items are membership facts only. Complete is true only
// when the source was exhausted (a short page) within the bounds;
// a bound-terminated sweep returns the partial facts with
// Complete=false and no error. On error the result carries the
// pages/items fetched before the failure so callers can surface
// honest partial counts; no result ever carries a price.
type TONEnumerationResult struct {
	GiftID     string
	Items      []TONEnumerationItem
	Pages      int
	Complete   bool
	Total      *int64
	ObservedAt time.Time
}

// TONEnumerate paginates one gift's collection membership through
// src under hard page/item bounds. Page size is clamped to the
// tonapi page limit. Termination follows the page's own HasMore /
// NextOffset (never the provider total), a non-advancing or
// inconsistent cursor fails closed with ErrSourceProtocol, and
// duplicate addresses or indexes across pages fail closed with
// ErrInvalid (within-page duplicates and foreign-collection rows
// are already rejected by the tonapi decode).
func TONEnumerate(ctx context.Context, src TONEnumerationSource, giftID string, pageSize, maxPages, maxItems int) (TONEnumerationResult, error) {
	result := TONEnumerationResult{GiftID: giftID}
	if src == nil || !positiveGiftID(giftID) || pageSize < 1 || maxPages < 1 || maxItems < 1 {
		return result, ErrInvalid
	}
	limit := pageSize
	if limit > tonapi.MaxCollectionItemsLimit {
		limit = tonapi.MaxCollectionItemsLimit
	}
	seenAddresses := map[string]bool{}
	seenIndexes := map[string]bool{}
	offset := 0
	for result.Pages < maxPages {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if len(result.Items) >= maxItems {
			break // item bound reached: partial enumeration, honestly incomplete
		}
		want := limit
		if remaining := maxItems - len(result.Items); remaining < want {
			want = remaining
		}
		page, err := src.TONEnumerationPage(ctx, giftID, offset, want)
		if err != nil {
			return result, err
		}
		result.Pages++
		if page.Validate() != nil || page.GiftID != giftID || page.Offset != offset || page.Limit != want {
			return result, ErrSourceProtocol
		}
		for _, item := range page.Items {
			if seenAddresses[item.Address] {
				return result, ErrInvalid
			}
			seenAddresses[item.Address] = true
			if item.Index != nil {
				if seenIndexes[*item.Index] {
					return result, ErrInvalid
				}
				seenIndexes[*item.Index] = true
			}
		}
		result.Items = append(result.Items, page.Items...)
		result.Total = page.Total
		result.ObservedAt = page.ObservedAt
		if !page.HasMore {
			result.Complete = true
			break
		}
		if len(page.Items) == 0 || page.NextOffset == nil ||
			*page.NextOffset != offset+len(page.Items) || *page.NextOffset <= offset {
			return result, ErrSourceProtocol
		}
		offset = *page.NextOffset
	}
	return result, nil
}
