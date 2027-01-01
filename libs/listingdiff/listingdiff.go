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

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/normalize"
	"github.com/falcnio/falcn/libs/sources"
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
	if a.PriceNative != b.PriceNative || a.Currency != b.Currency {
		return false
	}
	// Secondary (second-currency) price participates: a change there
	// alone is still a price change of the same single listing.
	if (a.Currency2 == nil) != (b.Currency2 == nil) {
		return false
	}
	if a.Currency2 != nil && (*a.Currency2 != *b.Currency2 || a.PriceNative2 == nil || b.PriceNative2 == nil || *a.PriceNative2 != *b.PriceNative2) {
		return false
	}
	return true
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
			event, err := normalize.ListingPriceChangedWithSecondary(after, &before.PriceNative, before.PriceNative2, now)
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

// MassMissGuardTripped reports the >20% unseen guard for one
// collection's diff (see DiffSweepComplete).
func MassMissGuardTripped(previous, next []sources.Listing) bool {
	if len(previous) == 0 {
		return false
	}
	seen := make(map[key]bool, len(next))
	for _, l := range next {
		seen[keyOf(l)] = true
	}
	unseen := 0
	for _, l := range previous {
		if !seen[keyOf(l)] {
			unseen++
		}
	}
	return unseen*5 > len(previous)
}

// DiffSweepComplete diffs one collection's previous active set against a
// COMPLETE, error-free sweep (owner direction 2026-12-13): a listing not
// seen in two consecutive complete sweeps is deactivated. Miss tracking:
// unseen listings emit a same-price refresh carrying MissedCount+1 on the
// first miss and listing.removed on the second; seen listings with a
// nonzero prior miss emit a same-price refresh carrying MissedCount=0.
// Prices always ride along unchanged on refresh events. If more than 20%
// of previous listings are unseen the sweep is suspect: nothing is
// deactivated or miss-incremented (seen listings still diff normally).
func DiffSweepComplete(previous, next []sources.Listing, now time.Time) ([]events.Event, error) {
	return diffSweep(previous, next, now, true)
}

// DiffSweepCompleteUnguarded is DiffSweepComplete without the mass-miss guard,
// for a time-limited clean-up of removals that piled up (owner direction
// 2027-01-01). Removal still takes two consecutive misses.
func DiffSweepCompleteUnguarded(previous, next []sources.Listing, now time.Time) ([]events.Event, error) {
	return diffSweep(previous, next, now, false)
}

func diffSweep(previous, next []sources.Listing, now time.Time, guarded bool) ([]events.Event, error) {
	prev, err := indexListings(previous, now)
	if err != nil {
		return nil, ErrInvalid
	}
	current, err := indexListings(next, now)
	if err != nil {
		return nil, ErrInvalid
	}
	// Mass-miss guard: if more than 20% of previously active listings are
	// unseen, the sweep itself is suspect (visibility/filter change) —
	// deactivate nothing. Seen listings still diff normally; unseen
	// listings produce no refresh and no removal this round.
	guardMassMiss := guarded && MassMissGuardTripped(previous, next)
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
		case hadBefore && hasAfter:
			if !samePrice(before, after) {
				zero := 0
				event, err := normalize.ListingPriceChangedFull(after, &before.PriceNative, before.PriceNative2, &zero, now)
				if err != nil {
					return nil, ErrInvalid
				}
				out = append(out, event)
			} else if before.MissedCount > 0 {
				zero := 0
				event, err := normalize.ListingPriceChangedFull(after, &before.PriceNative, before.PriceNative2, &zero, now)
				if err != nil {
					return nil, ErrInvalid
				}
				out = append(out, event)
			}
		case hadBefore && !hasAfter:
			if guardMassMiss {
				continue
			}
			misses := before.MissedCount + 1
			if misses >= 2 {
				event, err := normalize.ListingRemoved(before.GiftID, before.Slug, before.Num, before.Market, events.ListingRemovedDelisted, &before.PriceNative, before.Meta.Source, now, now)
				if err != nil {
					return nil, ErrInvalid
				}
				out = append(out, event)
			} else {
				// Miss refresh: ONLY missed_count changes. The listing
				// copy keeps its original observed/listed/changed times
				// (no ObservedAt bump); the projector's missed>0 branch
				// touches nothing but missed_count + last_seq.
				refresh := before
				event, err := normalize.ListingPriceChangedFull(refresh, &before.PriceNative, before.PriceNative2, &misses, now)
				if err != nil {
					return nil, ErrInvalid
				}
				out = append(out, event)
			}
		}
	}
	return out, nil
}

// cmpDecimalInt compares canonical positive integer strings numerically.
func cmpDecimalInt(a, b string) int {
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// DiffFloorPass diffs a sort_by_price first page against the previous
// active set (floor-refresh pass, owner direction 2026-12-13). Seen
// listings create/price-change normally (clearing any stale flag via
// the projector). Unseen listings get NO removal and NO miss increment;
// a previous STARS-primary listing cheaper than the dearest STARS price
// actually present on the page should have been on the page if still
// listed at that price, so it is marked stale instead.
func DiffFloorPass(previous, next []sources.Listing, now time.Time) ([]events.Event, error) {
	prev, err := indexListings(previous, now)
	if err != nil {
		return nil, ErrInvalid
	}
	current, err := indexListings(next, now)
	if err != nil {
		return nil, ErrInvalid
	}
	// Telegram sort_by_price orders by the unified STARS price
	// (measured 2026-12-13: STARS-price subsequence has zero descents,
	// per-currency GRAM amounts do not). The page cutoff for STARS
	// stale marking is therefore the maximum STARS price actually
	// present on the page in either price slot.
	var maxStars *string
	for _, l := range next {
		var p *string
		if l.Currency == "STARS" {
			p = &l.PriceNative
		} else if l.Currency2 != nil && *l.Currency2 == "STARS" {
			p = l.PriceNative2
		}
		if p != nil && (maxStars == nil || cmpDecimalInt(*p, *maxStars) > 0) {
			v := *p
			maxStars = &v
		}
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
		case hadBefore && hasAfter:
			if !samePrice(before, after) || before.IsStale {
				zero := 0
				event, err := normalize.ListingPriceChangedFull(after, &before.PriceNative, before.PriceNative2, &zero, now)
				if err != nil {
					return nil, ErrInvalid
				}
				out = append(out, event)
			}
		case hadBefore && !hasAfter:
			if before.Currency == "STARS" && maxStars != nil && cmpDecimalInt(before.PriceNative, *maxStars) < 0 {
				event, err := normalize.ListingStaleMarked(before, now)
				if err != nil {
					return nil, ErrInvalid
				}
				out = append(out, event)
			}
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
