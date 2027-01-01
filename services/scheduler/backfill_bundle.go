package scheduler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strconv"
	"time"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/ids"
	"github.com/falcnio/falcn/libs/listingdiff"
	"github.com/falcnio/falcn/libs/normalize"
	"github.com/falcnio/falcn/libs/sources"
)

// Full-universe backfill bundle (plan 6.9 backfill order steps 1-3): the
// Python tg-ingest runner sweeps every resale page to exhaustion, probes
// each missing number 1..issued with getUniqueStarGift, and writes one
// closed bundle per run. This loader turns a bundle into events in the
// only safe order — catalog/supply, then item.minted for every observed
// gift, then listing diffs — so a listing can never precede its item
// (the projector's unknown-item skip is unreachable by construction for
// bundle input, and the loader fails closed if a bundle violates it).
//
// Completeness is explicit: Complete=true means the resale sweep was
// exhausted (not page/item-bound truncated) AND every gap probe finished
// (found or STARGIFT_SLUG_INVALID). A partial bundle diffs listings
// against fetched-plus-previous, so it can emit created/price-changed
// only, never a fabricated removal (audit 2026-12-12 partial-dump defect).
// Supply events come from the previous projected denominators:
// -db-snapshot supplies them from PostgreSQL; without a snapshot the
// previous supply is unknown (nil), which SupplyChanged treats as a
// first observation, never as zero.

// MaxBundleBytes bounds one bundle file in memory. The runner writes
// per-run bundles (split by --collections for large universes); 512 MiB
// holds ~1M gift observations. Loading past the bound fails closed.
const MaxBundleBytes = 1 << 29

var ErrBundleTooLarge = errors.New("backfill bundle exceeds size bound")

// BackfillCollection is one catalog entry in a bundle. Issued/Total are
// the observed denominators (nil = unavailable); SlugPrefix is the
// observed case-sensitive slug prefix or nil when never observed.
type BackfillCollection struct {
	GiftID     string  `json:"gift_id"`
	Title      *string `json:"title"`
	Issued     *uint32 `json:"issued"`
	Total      *uint32 `json:"total"`
	SlugPrefix *string `json:"slug_prefix"`
	// SweepComplete marks a collection whose resale list was read to
	// exhaustion with zero skips and zero errors this run. Only such
	// collections use the two-consecutive-miss deactivation rule;
	// legacy bundles without the field (false) keep the previous
	// complete/partial diff semantics.
	SweepComplete bool `json:"sweep_complete"`
	// FloorPass marks a sort_by_price first-page refresh: created/
	// price-changed for seen listings, stale-marking (never removal)
	// for cheaper unseen STARS listings. Mutually exclusive with
	// SweepComplete semantics — floor takes precedence when set.
	FloorPass bool `json:"floor_pass"`
	// FloorOrderOk records the runner's per-page ascending-order
	// verification. Stale marking happens only when true; unverified
	// collections fall back to partial diff (no marks, no removals).
	FloorOrderOk bool `json:"floor_order_ok"`
}

// BackfillInvalidNum records one STARGIFT_SLUG_INVALID probe outcome.
type BackfillInvalidNum struct {
	GiftID     string    `json:"gift_id"`
	Num        uint32    `json:"num"`
	ObservedAt time.Time `json:"observed_at"`
}

// BackfillBundle is the closed runner output shape.
type BackfillBundle struct {
	Catalog       *sources.Catalog     `json:"catalog,omitempty"`
	SchemaVersion int                  `json:"schema_version"`
	ObservedAt    time.Time            `json:"observed_at"`
	Complete      bool                 `json:"complete"`
	Collections   []BackfillCollection `json:"collections"`
	Gifts         []sources.Gift       `json:"gifts"`
	Listings      []sources.Listing    `json:"listings"`
	InvalidNums   []BackfillInvalidNum `json:"invalid_nums"`
	// GuardOff switches the mass-miss guard off for this apply. It is set by
	// the operator (MassMissGuardOff), never read from a bundle file.
	GuardOff bool `json:"-"`
}

// MassMissGuardOff reports whether the mass-miss guard is switched off at now.
// until is empty (guard on) or the RFC 3339 time at which the switch runs out.
func MassMissGuardOff(until string, now time.Time) (bool, error) {
	if until == "" {
		return false, nil
	}
	end, err := time.Parse(time.RFC3339, until)
	if err != nil {
		return false, ErrInvalid
	}
	return now.Before(end), nil
}

// LoadBackfillBundle parses and structurally validates a bundle without
// a clock: per-observation validation happens in BundleEvents against
// the caller's watermark. Unknown fields fail closed.
func LoadBackfillBundle(data []byte) (BackfillBundle, error) {
	if len(data) > MaxBundleBytes {
		return BackfillBundle{}, ErrBundleTooLarge
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var bundle BackfillBundle
	if err := dec.Decode(&bundle); err != nil {
		return BackfillBundle{}, ErrInvalid
	}
	// A second Decode must hit EOF: success or a syntax error both mean
	// trailing garbage after the bundle value.
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return BackfillBundle{}, ErrInvalid
	}
	if bundle.SchemaVersion != 1 || bundle.ObservedAt.IsZero() ||
		bundle.Collections == nil || bundle.Gifts == nil || bundle.Listings == nil || bundle.InvalidNums == nil {
		return BackfillBundle{}, ErrInvalid
	}
	return bundle, nil
}

func giftIDNumLess(a, b string) bool {
	na, _ := strconv.ParseInt(a, 10, 64)
	nb, _ := strconv.ParseInt(b, 10, 64)
	return na < nb
}

// BackfillReport counts one bundle conversion. Counts are observations,
// never claims about the upstream universe beyond this bundle.
type BackfillReport struct {
	Complete         bool           `json:"complete"`
	Collections      int            `json:"collections"`
	Gifts            int            `json:"gifts"`
	Burned           int            `json:"burned"`
	ListingsObserved int            `json:"listings_observed"`
	InvalidProbed    int            `json:"invalid_probed"`
	Events           int            `json:"events"`
	EventsByType     map[string]int `json:"events_by_type"`
	// MassMissGuardCollections counts sweep-complete collections where
	// >20% of previous listings were unseen: nothing was deactivated
	// or miss-incremented for them this round (recorded in apply log).
	MassMissGuardCollections int `json:"mass_miss_guard_collections"`
	// MassMissGuardOffCollections counts those over 20% that were diffed
	// anyway because the guard is switched off.
	MassMissGuardOffCollections int `json:"mass_miss_guard_off_collections"`
}

// BundleEvents converts a validated bundle into ordered events:
// collection_added + supply_changed per collection, item.minted per
// gift, then listing.created/price_changed(/removed iff Complete) via
// listingdiff. previousSupply/previousListings come from the projected
// snapshot (nil maps/empty slices mean first observation). now is the
// validation watermark and must be >= bundle.ObservedAt.
func BundleEvents(bundle BackfillBundle, previousSupply map[string]sources.Collection, previousListings []sources.Listing, now time.Time) ([]events.Event, BackfillReport, error) {
	report := BackfillReport{Complete: bundle.Complete, EventsByType: map[string]int{}}
	if bundle.SchemaVersion != 1 || bundle.ObservedAt.IsZero() || now.IsZero() || now.Before(bundle.ObservedAt) {
		return nil, report, ErrInvalid
	}
	if bundle.Collections == nil || bundle.Gifts == nil || bundle.Listings == nil || bundle.InvalidNums == nil {
		return nil, report, ErrInvalid
	}

	collections := append([]BackfillCollection(nil), bundle.Collections...)
	sort.Slice(collections, func(i, j int) bool { return giftIDNumLess(collections[i].GiftID, collections[j].GiftID) })
	byGift := make(map[string]BackfillCollection, len(collections))
	for _, c := range collections {
		if !positiveGiftID(c.GiftID) {
			return nil, report, ErrInvalid
		}
		if _, dup := byGift[c.GiftID]; dup {
			return nil, report, ErrInvalid
		}
		if c.Issued != nil && *c.Issued > 2147483647 || c.Total != nil && *c.Total > 2147483647 ||
			c.Issued != nil && c.Total != nil && *c.Total < *c.Issued {
			return nil, report, ErrInvalid
		}
		if c.SlugPrefix != nil {
			if _, err := ids.GiftSlugFor(*c.SlugPrefix, 1); err != nil {
				return nil, report, ErrInvalid
			}
		}
		byGift[c.GiftID] = c
	}

	gifts := append([]sources.Gift(nil), bundle.Gifts...)
	sort.Slice(gifts, func(i, j int) bool {
		if gifts[i].GiftID != gifts[j].GiftID {
			return giftIDNumLess(gifts[i].GiftID, gifts[j].GiftID)
		}
		return gifts[i].Num < gifts[j].Num
	})
	giftKeys := make(map[string]bool, len(gifts))
	// Supply derived from gift observations must agree per collection
	// when derivation is needed (bundle collection denominator nil).
	// A disagreement means supply moved mid-sweep; the runner then
	// supplies the collection-level denominator explicitly (max seen)
	// and the next run reconciles, so derivation is the only consumer
	// that must fail closed on disagreement.
	derivedIssued := map[string]*uint32{}
	derivedTotal := map[string]*uint32{}
	derivedBadIssued := map[string]bool{}
	derivedBadTotal := map[string]bool{}
	for _, g := range gifts {
		if g.Validate(now) != nil {
			return nil, report, ErrInvalid
		}
		coll, ok := byGift[g.GiftID]
		if !ok {
			return nil, report, ErrInvalid
		}
		slug, _ := ids.ParseGiftSlug(g.Slug)
		if coll.SlugPrefix != nil && slug.Prefix != *coll.SlugPrefix {
			return nil, report, ErrInvalid
		}
		key := g.GiftID + "\x00" + g.Slug
		if giftKeys[key] {
			return nil, report, ErrInvalid
		}
		giftKeys[key] = true
		if g.Issued != nil {
			if derivedIssued[g.GiftID] != nil && *derivedIssued[g.GiftID] != *g.Issued {
				derivedBadIssued[g.GiftID] = true
			}
			derivedIssued[g.GiftID] = g.Issued
		}
		if g.Total != nil {
			if derivedTotal[g.GiftID] != nil && *derivedTotal[g.GiftID] != *g.Total {
				derivedBadTotal[g.GiftID] = true
			}
			derivedTotal[g.GiftID] = g.Total
		}
	}

	listings := append([]sources.Listing(nil), bundle.Listings...)
	for _, l := range listings {
		if l.Validate(now) != nil || l.Market != "telegram" || l.Meta.Source != "telegram" {
			return nil, report, ErrInvalid
		}
		if _, ok := byGift[l.GiftID]; !ok || !giftKeys[l.GiftID+"\x00"+l.Slug] {
			// Minted-before-listing invariant, enforced at load: a bundle
			// listing without its gift would be silently dropped by the
			// projector's unknown-item outcome.
			return nil, report, ErrInvalid
		}
	}

	for _, inv := range bundle.InvalidNums {
		coll, ok := byGift[inv.GiftID]
		if !ok || inv.Num == 0 || inv.ObservedAt.IsZero() || inv.ObservedAt.After(now) {
			return nil, report, ErrInvalid
		}
		if coll.Issued != nil && inv.Num > *coll.Issued {
			return nil, report, ErrInvalid
		}
		if giftKeys[inv.GiftID+"\x00"+slugForInvalid(coll, inv.Num)] {
			return nil, report, ErrInvalid
		}
	}

	var out []events.Event
	emit := func(ev events.Event) {
		out = append(out, ev)
		report.EventsByType[ev.EventType]++
	}

	if catalog := bundle.Catalog; catalog != nil {
		if catalog.Validate(now) != nil || catalog.ObservedAt.After(bundle.ObservedAt) {
			return nil, report, ErrInvalid
		}
		for _, entry := range catalog.Collections {
			if entry.Original == nil {
				continue
			}
			ev, err := normalize.OriginalObserved(entry, catalog.ObservedAt, now)
			if err != nil {
				return nil, report, ErrInvalid
			}
			emit(ev)
		}
	}

	for _, c := range collections {
		current := sources.Collection{GiftID: c.GiftID, Title: c.Title, Issued: c.Issued, Total: c.Total}
		if current.Issued == nil {
			if derivedBadIssued[c.GiftID] {
				return nil, report, ErrInvalid
			}
			current.Issued = derivedIssued[c.GiftID]
		}
		if current.Total == nil {
			if derivedBadTotal[c.GiftID] {
				return nil, report, ErrInvalid
			}
			current.Total = derivedTotal[c.GiftID]
		}
		if err := current.Validate(); err != nil {
			return nil, report, ErrInvalid
		}
		added, err := normalize.CollectionAdded(current, bundle.ObservedAt, now)
		if err != nil {
			return nil, report, ErrInvalid
		}
		emit(added)
		previous := sources.Collection{GiftID: c.GiftID}
		if prev, ok := previousSupply[c.GiftID]; ok {
			previous = prev
			previous.GiftID = c.GiftID
		}
		if err := previous.Validate(); err != nil {
			return nil, report, ErrInvalid
		}
		supply, err := normalize.SupplyChanged(previous, current, bundle.ObservedAt, now)
		if err == nil {
			emit(supply)
		} else if !errors.Is(err, normalize.ErrNoEvent) {
			return nil, report, ErrInvalid
		}
	}
	report.Collections = len(collections)

	for _, g := range gifts {
		origin := events.OriginUpgrade
		if g.Crafted {
			origin = events.OriginCraft
		}
		ev, err := normalize.ItemMinted(g, origin, now)
		if err != nil {
			return nil, report, ErrInvalid
		}
		emit(ev)
		report.Gifts++
		if g.Burned {
			report.Burned++
		}
	}

	// Listing diffs scoped per bundle collection: previous listings of
	// collections outside the bundle are untouched (never removed by a
	// bundle that did not observe them). Collections flagged
	// sweep_complete (exhausted, skip/error-free read) use the
	// two-consecutive-miss rule; legacy-complete bundles keep immediate
	// removals; partial bundles merge previous-unseen (no removals).
	// Watermark is the caller now (not bundle time) so re-emitting the
	// same bundle after it was already applied stays valid: previous
	// listings then carry confirmed_at from the first application.
	listingsByGift := map[string][]sources.Listing{}
	for _, l := range listings {
		listingsByGift[l.GiftID] = append(listingsByGift[l.GiftID], l)
	}
	previousByGift := map[string][]sources.Listing{}
	for _, l := range previousListings {
		if _, ok := byGift[l.GiftID]; ok {
			previousByGift[l.GiftID] = append(previousByGift[l.GiftID], l)
		}
	}
	for _, coll := range collections {
		prevC := previousByGift[coll.GiftID]
		nextC := listingsByGift[coll.GiftID]
		var diffEvents []events.Event
		var err error
		switch {
		case coll.FloorPass && coll.FloorOrderOk:
			diffEvents, err = listingdiff.DiffFloorPass(prevC, nextC, now)
		case coll.FloorPass && !coll.FloorOrderOk:
			// Order unverified for this collection: partial semantics
			// (created/changed for seen, no stale marks, no removals).
			seen := make(map[string]bool, len(nextC))
			for _, l := range nextC {
				seen[l.Slug+"\x00"+l.Market] = true
			}
			merged := append([]sources.Listing(nil), nextC...)
			for _, l := range prevC {
				if !seen[l.Slug+"\x00"+l.Market] {
					merged = append(merged, l)
				}
			}
			diffEvents, err = listingdiff.Diff(prevC, merged, now)
		case coll.SweepComplete:
			diff := listingdiff.DiffSweepComplete
			if listingdiff.MassMissGuardTripped(prevC, nextC) {
				if bundle.GuardOff {
					report.MassMissGuardOffCollections++
					diff = listingdiff.DiffSweepCompleteUnguarded
				} else {
					report.MassMissGuardCollections++
				}
			}
			diffEvents, err = diff(prevC, nextC, now)
		case bundle.Complete:
			diffEvents, err = listingdiff.Diff(prevC, nextC, now)
		default:
			seen := make(map[string]bool, len(nextC))
			for _, l := range nextC {
				seen[l.Slug+"\x00"+l.Market] = true
			}
			merged := append([]sources.Listing(nil), nextC...)
			for _, l := range prevC {
				if !seen[l.Slug+"\x00"+l.Market] {
					merged = append(merged, l)
				}
			}
			diffEvents, err = listingdiff.Diff(prevC, merged, now)
		}
		if err != nil {
			return nil, report, ErrInvalid
		}
		for _, ev := range diffEvents {
			emit(ev)
		}
	}
	report.ListingsObserved = len(listings)
	report.InvalidProbed = len(bundle.InvalidNums)
	report.Events = len(out)
	return out, report, nil
}

func slugForInvalid(coll BackfillCollection, num uint32) string {
	if coll.SlugPrefix == nil {
		return ""
	}
	slug, err := ids.GiftSlugFor(*coll.SlugPrefix, num)
	if err != nil {
		return ""
	}
	return slug
}

// EmitBackfillBundle converts and emits a bundle through emitTaskEvents
// (DB sink batching/dedupe applies). A conversion failure emits nothing.
func EmitBackfillBundle(ctx context.Context, sink EventSink, bundle BackfillBundle, previousSupply map[string]sources.Collection, previousListings []sources.Listing, now time.Time) (BackfillReport, SinkBatchResult, error) {
	evs, report, err := BundleEvents(bundle, previousSupply, previousListings, now)
	if err != nil {
		return report, SinkBatchResult{}, err
	}
	outcome, abortErr := emitTaskEvents(ctx, sink, evs)
	if abortErr != nil {
		return report, outcome, abortErr
	}
	return report, outcome, nil
}
