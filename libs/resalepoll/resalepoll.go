// Package resalepoll drives one collection resale sweep (plan section
// 6.2.3) over a paged listing source and turns the observed pages into
// listing events via listingdiff. It owns no Telegram session and does
// no I/O itself: the Source is the boundary a production adapter (the
// Python Telethon sidecar emitting sources.Listing pages) implements.
//
// Sweep semantics follow the plan exactly. Pages arrive in the
// source's default order (most recently repriced first). The sweep
// stops early once the leading run of items identical to the previous
// active set reaches the unchanged threshold: everything below is
// unchanged by construction, so an early-terminated sweep is partial
// and must never emit listing.removed. Removals are produced only by a
// complete sweep (all pages consumed), which the delisting sweep also
// provides by comparing a full listed set. On early termination the
// diff's next set is the fetched items plus the previous items that
// were not fetched, so only created/price-changed events can result.
package resalepoll

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/listingdiff"
	"github.com/lochin-app/lochin/libs/sources"
)

var ErrInvalid = errors.New("invalid resale sweep")

// DefaultUnchangedThreshold is the plan's run length (section 6.2.3).
const DefaultUnchangedThreshold = 20

// Page is one resale page in default (most-recently-repriced first)
// order. Offset is the opaque cursor sent with the next request; the
// first page uses the empty offset.
type Page struct {
	Listings   []sources.Listing
	NextOffset string
	HasMore    bool
}

// Source is one collection's resale list, paged by offset.
type Source interface {
	ResalePage(ctx context.Context, giftID, offset string, limit int) (Page, error)
}

// Result is the outcome of one sweep. Complete distinguishes a full
// sweep (removals are authoritative) from an early-terminated one.
type Result struct {
	Events   []events.Event
	Observed []sources.Listing
	Complete bool
	Pages    int
}

// sameListingPrice mirrors listingdiff.samePrice locally (no import cycle
// needed): primary and secondary prices must both match to count unchanged.
func sameListingPrice(a, b sources.Listing) bool {
	if a.Currency != b.Currency || a.PriceNative != b.PriceNative {
		return false
	}
	if (a.Currency2 == nil) != (b.Currency2 == nil) {
		return false
	}
	if a.Currency2 != nil && (*a.Currency2 != *b.Currency2 || a.PriceNative2 == nil || b.PriceNative2 == nil || *a.PriceNative2 != *b.PriceNative2) {
		return false
	}
	return true
}

func positiveGiftID(value string) bool {
	n, err := strconv.ParseInt(value, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == value
}

// Sweep fetches pages for one collection until the source is exhausted
// or the unchanged run reaches threshold, then diffs against previous
// (the caller's active listing set for this collection and market).
// previous and every observed listing must belong to giftID on the
// telegram market; anything else fails closed rather than being
// silently filtered into a false diff. maxPages bounds the loop: a
// source that never ends the page sequence is an error, not a hang.
func Sweep(ctx context.Context, src Source, giftID string, previous []sources.Listing, pageSize, threshold, maxPages int) (Result, error) {
	if src == nil || !positiveGiftID(giftID) || pageSize < 1 || pageSize > sources.MaxPageSize ||
		threshold < 1 || threshold > 10000 || maxPages < 1 {
		return Result{}, ErrInvalid
	}
	for _, l := range previous {
		if l.GiftID != giftID || l.Market != "telegram" {
			return Result{}, ErrInvalid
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
	// run is the trailing consecutive-unchanged count in stream
	// order (plan 6.2.3: "until a run of 20 unchanged items"). It is
	// deliberately not listingdiff.UnchangedRun, which counts only a
	// page-leading run: new items sit at the head of the stream, so a
	// leading-run test anchored at the sweep head would never fire.
	run := 0
	for {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if pages >= maxPages {
			return Result{}, ErrInvalid
		}
		page, err := src.ResalePage(ctx, giftID, offset, pageSize)
		if err != nil {
			return Result{}, err
		}
		pages++
		for _, l := range page.Listings {
			if l.GiftID != giftID || l.Market != "telegram" {
				return Result{}, ErrInvalid
			}
			if before, ok := prevByKey[l.Slug+"\x00"+l.Market]; ok && sameListingPrice(before, l) {
				run++
			} else {
				run = 0
			}
		}
		fetched = append(fetched, page.Listings...)

		if !page.HasMore {
			// Exhausted source: complete even if this page also
			// reached the unchanged threshold.
			complete = true
			break
		}
		if run >= threshold {
			break // early termination: partial sweep, no removals
		}
		if len(page.Listings) == 0 || page.NextOffset == "" || page.NextOffset == offset {
			return Result{}, ErrInvalid // no progress: fail closed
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
	evs, err := listingdiff.Diff(previous, next, fetchedNow(fetched, previous))
	if err != nil {
		return Result{}, ErrInvalid
	}
	return Result{Events: evs, Observed: fetched, Complete: complete, Pages: pages}, nil
}

// fetchedNow returns the validation watermark for listingdiff: the
// latest ObservedAt among the listings being diffed, so a listing
// observed at sweep time validates without a caller-supplied clock
// racing the source. Zero when both sets are empty; Diff then has
// nothing to validate either.
func fetchedNow(fetched, previous []sources.Listing) time.Time {
	var latest time.Time
	for _, l := range fetched {
		if l.Meta.ObservedAt.After(latest) {
			latest = l.Meta.ObservedAt
		}
	}
	for _, l := range previous {
		if l.Meta.ObservedAt.After(latest) {
			latest = l.Meta.ObservedAt
		}
	}
	return latest
}
