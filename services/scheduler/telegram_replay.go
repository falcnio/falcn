package scheduler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"

	"github.com/lochin-app/lochin/libs/completeness"
	"github.com/lochin-app/lochin/libs/resalepoll"
	"github.com/lochin-app/lochin/libs/sources"
)

// ErrNoFixtureData distinguishes "the replay fixture has no page for
// this collection" (missing data, fail closed) from a genuinely empty
// complete resale list (an explicit empty fixture entry).
var ErrNoFixtureData = errors.New("no replay fixture data for collection")

// ReplaySource implements resalepoll.Source over sanitized tg-ingest
// fixture pages: normalized listing observations in the exact output
// shape of the Python adapter's normalize_listing (schema_version,
// source, provider, observed_at, gift_id, slug, num, market, currency,
// price_native, listed_at, price_changed_at). It never persists or
// reads any sender/recipient/message/bidder field; strict JSON parsing
// rejects unknown fields so private data cannot enter through a fixture.
//
// Live MTProto polling remains gated on deployed session custody (plan
// 6.2.2): this adapter is replay-only and performs no Telegram auth.
type ReplaySource struct {
	byGift map[string][]sources.Listing
}

var _ resalepoll.Source = (*ReplaySource)(nil)

// NewReplaySource groups validated telegram listings by gift, keeping
// input (stream) order: most-recently-repriced first, as resalepoll
// requires. Duplicate (slug, market) within a collection fails closed.
func NewReplaySource(listings []sources.Listing) (*ReplaySource, error) {
	byGift := map[string][]sources.Listing{}
	seen := map[string]bool{}
	for _, l := range listings {
		if !positiveGiftID(l.GiftID) || l.Market != "telegram" || l.Meta.Source != "telegram" ||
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
	return &ReplaySource{byGift: byGift}, nil
}

// NewReplaySourceFromJSON parses a JSON array of normalized listing
// observations (the adapter normalize_listing shape). Unknown fields
// are rejected; input is bounded to sources.MaxObservationBytes.
func NewReplaySourceFromJSON(data []byte) (*ReplaySource, error) {
	listings, err := decodeListingsJSON(data)
	if err != nil {
		return nil, err
	}
	return NewReplaySource(listings)
}

func decodeListingsJSON(data []byte) ([]sources.Listing, error) {
	if len(data) == 0 || len(data) > sources.MaxObservationBytes {
		return nil, ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var listings []sources.Listing
	if err := dec.Decode(&listings); err != nil {
		return nil, ErrInvalid
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, ErrInvalid
	}
	if listings == nil {
		listings = []sources.Listing{}
	}
	return listings, nil
}

// ResalePage serves fixture pages by numeric-index offset ("" = first
// page). Unknown collections fail closed with ErrNoFixtureData rather
// than returning a complete empty page, which would fabricate removals.
func (s *ReplaySource) ResalePage(ctx context.Context, giftID, offset string, limit int) (resalepoll.Page, error) {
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
		n, err := strconv.Atoi(offset)
		if err != nil || strconv.Itoa(n) != offset || n < 0 || n > len(items) {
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
		page.NextOffset = strconv.Itoa(end)
		page.HasMore = true
	}
	return page, nil
}

// recordedBundle is the minimal sanitized recorded-telegram shape the
// replay loader reads: method records with normalized observations.
type recordedBundle struct {
	Records []struct {
		Method      string          `json:"method"`
		Observation json.RawMessage `json:"observation"`
	} `json:"records"`
}

// CollectionsFromRecordedCatalog converts the recorded catalog
// observation (the tg-ingest sanitizer's normalize_catalog output) into
// completeness planner input. Issued supply stays nil exactly as the
// sanitizer emits it: the catalog method exposes no collectible issued
// count (availability_remains must never become a denominator), so
// every collection surfaces as denominator_unavailable in the planner
// instead of a fabricated gap count. Slug prefixes stay nil: a catalog
// title is never a slug source.
func CollectionsFromRecordedCatalog(data []byte) ([]completeness.Collection, error) {
	if len(data) == 0 || len(data) > sources.MaxObservationBytes {
		return nil, ErrInvalid
	}
	var bundle recordedBundle
	if err := json.Unmarshal(data, &bundle); err != nil {
		return nil, ErrInvalid
	}
	for _, record := range bundle.Records {
		if record.Method != "payments.getStarGifts" {
			continue
		}
		var observation struct {
			Collections []sources.Collection `json:"collections"`
		}
		if err := json.Unmarshal(record.Observation, &observation); err != nil || observation.Collections == nil {
			return nil, ErrInvalid
		}
		out := make([]completeness.Collection, 0, len(observation.Collections))
		seen := map[string]bool{}
		for _, c := range observation.Collections {
			if c.Validate() != nil || seen[c.GiftID] {
				return nil, ErrInvalid
			}
			seen[c.GiftID] = true
			out = append(out, completeness.Collection{
				GiftID: c.GiftID, SlugPrefix: nil, Issued: c.Issued,
				PreviousIssued: nil, KnownNums: nil,
			})
		}
		return out, nil
	}
	return nil, ErrInvalid
}
