// Package listingdiff turns successive resale snapshots into listing events
// (plan section 6.2.3). It is pure decision logic over validated listing
// observations: no I/O, no source access. The poller that feeds it live
// pages is later work; early-termination semantics live here so they are
// testable offline.
package listingdiff

import (
	"errors"
	"sort"
	"time"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/normalize"
	"github.com/lochin-app/lochin/libs/sources"
)

var ErrInvalid = errors.New("invalid listing snapshot for diffing")

type key struct {
	slug   string
	market string
}

func keyOf(l sources.Listing) key { return key{l.Slug, l.Market} }

func indexListings(listings []sources.Listing, now time.Time) (map[key]sources.Listing, error) {
	out := make(map[key]sources.Listing, len(listings))
	for _, l := range listings {
		if err := l.Validate(now); err != nil {
			return nil, ErrInvalid
		}
		k := keyOf(l)
		if _, exists := out[k]; exists {
			return nil, ErrInvalid
		}
		out[k] = l
	}
	return out, nil
}

func samePrice(a, b sources.Listing) bool {
	return a.PriceNative == b.PriceNative && a.Currency == b.Currency
}

// Diff compares a previous active listing set with a newly observed complete
// active set for the same scope and emits created/price-changed/removed
// events in deterministic (slug, market) order. Removed listings use reason
// delisted (the sweep cannot distinguish sold/cancelled/expired) with the
// last observed price carried. Identical listings emit nothing.
func Diff(previous, next []sources.Listing, now time.Time) ([]events.Event, error) {
	prev, err := indexListings(previous, now)
	if err != nil {
		return nil, err
	}
	current, err := indexListings(next, now)
	if err != nil {
		return nil, err
	}
	var out []events.Event
	keys := make([]key, 0, len(prev)+len(current))
	for k := range prev {
		keys = append(keys, k)
	}
	for k := range current {
		if _, ok := prev[k]; !ok {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].slug != keys[j].slug {
			return keys[i].slug < keys[j].slug
		}
		return keys[i].market < keys[j].market
	})
	for _, k := range keys {
		before, hadBefore := prev[k]
		after, hasAfter := current[k]
		switch {
		case !hadBefore && hasAfter:
			event, err := normalize.ListingCreated(after, now)
			if err != nil {
				return nil, ErrInvalid
			}
			out = append(out, event)
		case hadBefore && hasAfter && !samePrice(before, after):
			event, err := normalize.ListingPriceChanged(after, &before.PriceNative, now)
			if err != nil {
				return nil, ErrInvalid
			}
			out = append(out, event)
		case hadBefore && !hasAfter:
			// Removal is discovered at diff time, so the event is stamped
			// at `now` (the new snapshot's wall-clock bound).
			event, err := normalize.ListingRemoved(before.GiftID, before.Slug, before.Num, before.Market, events.ListingRemovedDelisted, &before.PriceNative, before.Meta.Source, now, now)
			if err != nil {
				return nil, ErrInvalid
			}
			out = append(out, event)
		}
	}
	return out, nil
}

// UnchangedRun counts leading page items identical (slug, market, currency,
// price) to the previous active set, stopping at the first new/changed item.
// The resale sweep terminates after a run of unchanged items (plan 6.2.3
// default order is most-recently-repriced first), so the poller stops when
// this reaches its threshold (20).
func UnchangedRun(previous, page []sources.Listing, now time.Time) (int, error) {
	prev, err := indexListings(previous, now)
	if err != nil {
		return 0, err
	}
	run := 0
	for _, item := range page {
		if err := item.Validate(now); err != nil {
			return 0, ErrInvalid
		}
		before, ok := prev[keyOf(item)]
		if !ok || !samePrice(before, item) {
			break
		}
		run++
	}
	return run, nil
}
