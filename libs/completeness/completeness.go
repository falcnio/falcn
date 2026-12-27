// Package completeness is the pure decision core of the completeness
// engine (plan section 6.9). It turns one catalog snapshot (issued supply
// plus known item numbers per collection) into bounded probe work:
// newly issued numbers are P1_MINT, remaining gaps are P2_BACKFILL, and
// numbers already failed with STARGIFT_SLUG_INVALID follow the retry
// schedule (1 min, 10 min, 1 h) before becoming COVERAGE_GAP incidents.
//
// The package does no I/O and persists nothing. A scheduler owns the
// snapshot, the absent-attempt records, enqueueing, and probing; this
// planner only decides what is eligible at a given watermark. Missing
// data stays explicit: a null issued denominator yields no work and no
// fabricated gap count, and a slug is emitted only from an observed
// collection prefix (ids.GiftSlugFor), never guessed from a title.
package completeness

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/lochin-app/lochin/libs/ids"
)

var ErrInvalid = errors.New("invalid completeness snapshot")

// Retry delays after the 1st, 2nd and 3rd STARGIFT_SLUG_INVALID failure
// (plan section 6.9). After the third failure has waited out its delay
// the number becomes an incident instead of being probed again: supply
// may lag, or the item may be burned or hidden, and a human decides.
var retryDelays = []time.Duration{time.Minute, 10 * time.Minute, time.Hour}

// Collection is one catalog entry at a planning watermark.
type Collection struct {
	GiftID string
	// SlugPrefix is the prefix of an observed gift slug for this
	// collection, case preserved. Nil means unobserved: work items for
	// the collection carry a nil slug and cannot be probed by slug
	// until a sweep observes one.
	SlugPrefix *string
	// Issued is the observed issued supply. Nil is unavailable, never
	// zero: the collection is skipped, not planned.
	Issued *uint32
	// Total is the observed total supply, carried for supply-diff callers
	// (catalog.supply_changed needs both denominators). The planner never
	// uses it as a denominator (plan 6.9: expected = Issued). Nil when
	// unavailable.
	Total *uint32
	// PreviousIssued is the denominator at the previous planning pass.
	// Nil means the baseline is unknown, so no increase is claimed and
	// every gap is ordinary backfill.
	PreviousIssued *uint32
	KnownNums      []uint32
}

// AbsentAttempt records consecutive STARGIFT_SLUG_INVALID responses for
// one (collection, num) that is still within issued supply.
type AbsentAttempt struct {
	GiftID       string
	Num          uint32
	Failures     int
	LastFailedAt time.Time
}

type Priority string

const (
	PriorityMint     Priority = "P1_MINT"
	PriorityBackfill Priority = "P2_BACKFILL"
)

// WorkItem is one number to probe with getUniqueStarGift(slug).
type WorkItem struct {
	GiftID   string   `json:"gift_id"`
	Num      uint32   `json:"num"`
	Slug     *string  `json:"slug"`
	Priority Priority `json:"priority"`
}

// Incident is a number that exhausted its absent retries (plan 6.9).
type Incident struct {
	GiftID   string  `json:"gift_id"`
	Num      uint32  `json:"num"`
	Slug     *string `json:"slug"`
	Failures int     `json:"failures"`
	Reason   string  `json:"reason"` // always COVERAGE_GAP
}

// SkippedCollection records a collection the planner could not plan.
type SkippedCollection struct {
	GiftID string `json:"gift_id"`
	Reason string `json:"reason"` // denominator_unavailable
}

// Plan is the bounded result of one planning pass. Work is ordered
// P1_MINT before P2_BACKFILL, then by gift id and number, and never
// exceeds the requested limit. Gaps counts every missing number in
// denominator-known collections, including work beyond the limit, so
// it reconciles with the coverage endpoint's gap_count.
type Plan struct {
	Work      []WorkItem          `json:"work"`
	Incidents []Incident          `json:"incidents"`
	Skipped   []SkippedCollection `json:"skipped"`
	Gaps      uint64              `json:"gaps"`
	Deferred  int                 `json:"deferred"`
}

func positiveGiftID(value string) bool {
	n, err := strconv.ParseInt(value, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == value
}

func giftIDLess(a, b string) bool {
	na, _ := strconv.ParseInt(a, 10, 64)
	nb, _ := strconv.ParseInt(b, 10, 64)
	return na < nb
}

type attemptKey struct {
	giftID string
	num    uint32
}

// attemptState classifies one absent number at the watermark.
type attemptState int

const (
	attemptEligible attemptState = iota
	attemptDeferred
	attemptIncident
)

func classify(a AbsentAttempt, now time.Time) attemptState {
	if a.Failures <= 0 {
		return attemptEligible
	}
	if a.Failures >= len(retryDelays) {
		// Third (or later) failure: one final delay, then an incident
		// unless the number has since been observed.
		if now.Sub(a.LastFailedAt) >= retryDelays[len(retryDelays)-1] {
			return attemptIncident
		}
		return attemptDeferred
	}
	if now.Sub(a.LastFailedAt) < retryDelays[a.Failures-1] {
		return attemptDeferred
	}
	return attemptEligible
}

// Compute computes eligible probe work for one pass. limit bounds the
// returned work items only; incidents are always reported in full.
func Compute(now time.Time, collections []Collection, attempts []AbsentAttempt, limit int) (Plan, error) {
	if now.IsZero() || limit <= 0 {
		return Plan{}, ErrInvalid
	}
	sorted := append([]Collection(nil), collections...)
	sort.Slice(sorted, func(i, j int) bool { return giftIDLess(sorted[i].GiftID, sorted[j].GiftID) })

	seen := make(map[string]bool, len(sorted))
	for _, c := range sorted {
		if !positiveGiftID(c.GiftID) || seen[c.GiftID] {
			return Plan{}, fmt.Errorf("%w: missing or duplicate gift id %q", ErrInvalid, c.GiftID)
		}
		seen[c.GiftID] = true
	}

	attemptByKey := make(map[attemptKey]AbsentAttempt, len(attempts))
	for _, a := range attempts {
		if !positiveGiftID(a.GiftID) || !seen[a.GiftID] || a.Num == 0 || a.Failures < 0 ||
			(a.Failures > 0 && (a.LastFailedAt.IsZero() || a.LastFailedAt.After(now))) {
			return Plan{}, fmt.Errorf("%w: invalid absent attempt for %s-%d", ErrInvalid, a.GiftID, a.Num)
		}
		key := attemptKey{a.GiftID, a.Num}
		if _, dup := attemptByKey[key]; dup {
			return Plan{}, fmt.Errorf("%w: duplicate absent attempt for %s-%d", ErrInvalid, a.GiftID, a.Num)
		}
		attemptByKey[key] = a
	}

	out := Plan{Work: []WorkItem{}, Incidents: []Incident{}, Skipped: []SkippedCollection{}}

	// Per-collection gap intervals, computed once so both priority
	// passes and the exact gap total share them.
	type prepared struct {
		collection Collection
		gaps       [][2]uint32 // inclusive [lo, hi] ranges within 1..issued
		known      map[uint32]bool
	}
	var ready []prepared
	for _, c := range sorted {
		if c.Issued == nil {
			out.Skipped = append(out.Skipped, SkippedCollection{GiftID: c.GiftID, Reason: "denominator_unavailable"})
			continue
		}
		issued := *c.Issued
		known := make(map[uint32]bool, len(c.KnownNums))
		var inSupply []uint32
		for _, n := range c.KnownNums {
			if n >= 1 && n <= issued && !known[n] {
				known[n] = true
				inSupply = append(inSupply, n)
			}
		}
		sort.Slice(inSupply, func(i, j int) bool { return inSupply[i] < inSupply[j] })
		var gaps [][2]uint32
		prev := uint32(0)
		for _, n := range inSupply {
			if n > prev+1 {
				gaps = append(gaps, [2]uint32{prev + 1, n - 1})
			}
			prev = n
		}
		if issued > prev {
			gaps = append(gaps, [2]uint32{prev + 1, issued})
		}
		for _, g := range gaps {
			out.Gaps += uint64(g[1]-g[0]) + 1
		}
		ready = append(ready, prepared{collection: c, gaps: gaps, known: known})
	}

	slugFor := func(c Collection, num uint32) (*string, error) {
		if c.SlugPrefix == nil {
			return nil, nil
		}
		slug, err := ids.GiftSlugFor(*c.SlugPrefix, num)
		if err != nil {
			return nil, fmt.Errorf("%w: unobserved slug prefix for gift %s", ErrInvalid, c.GiftID)
		}
		return &slug, nil
	}

	// Incidents and deferrals come from the attempt records, but only
	// for numbers still missing: an observed item supersedes its
	// absent record, and a null denominator cannot judge absence.
	for _, p := range ready {
		for key, a := range attemptByKey {
			if key.giftID != p.collection.GiftID || p.known[key.num] || key.num > *p.collection.Issued {
				continue
			}
			switch classify(a, now) {
			case attemptIncident:
				slug, err := slugFor(p.collection, key.num)
				if err != nil {
					return Plan{}, err
				}
				out.Incidents = append(out.Incidents, Incident{
					GiftID: a.GiftID, Num: a.Num, Slug: slug,
					Failures: a.Failures, Reason: "COVERAGE_GAP",
				})
			case attemptDeferred:
				out.Deferred++
			}
		}
	}
	sort.Slice(out.Incidents, func(i, j int) bool {
		if out.Incidents[i].GiftID != out.Incidents[j].GiftID {
			return giftIDLess(out.Incidents[i].GiftID, out.Incidents[j].GiftID)
		}
		return out.Incidents[i].Num < out.Incidents[j].Num
	})

	// Mint numbers are those issued after the previous pass. Ranges
	// are clamped to the mint/backfill split per gap interval instead
	// of testing every missing number, so a pass costs O(known) plus
	// O(returned work), not O(issued). Without a baseline nothing is
	// claimed as a mint and every gap is backfill.
	emitRange := func(p prepared, priority Priority, lo, hi uint32) error {
		for num := lo; ; num++ {
			if len(out.Work) >= limit {
				return nil
			}
			if a, ok := attemptByKey[attemptKey{p.collection.GiftID, num}]; ok &&
				classify(a, now) != attemptEligible {
				// deferred or incident: not probe work
			} else {
				slug, err := slugFor(p.collection, num)
				if err != nil {
					return err
				}
				out.Work = append(out.Work, WorkItem{
					GiftID: p.collection.GiftID, Num: num, Slug: slug, Priority: priority,
				})
			}
			if num == hi { // also guards num++ overflow at MaxUint32
				return nil
			}
		}
	}

	// Pass 1: mints (numbers above the previous denominator).
	for _, p := range ready {
		prev := p.collection.PreviousIssued
		if prev == nil {
			continue
		}
		for _, g := range p.gaps {
			lo := g[0]
			if *prev >= lo {
				if *prev == ^uint32(0) {
					continue
				}
				lo = *prev + 1
			}
			if lo <= g[1] {
				if err := emitRange(p, PriorityMint, lo, g[1]); err != nil {
					return Plan{}, err
				}
			}
		}
	}
	// Pass 2: ordinary backfill gaps (at or below the previous
	// denominator, or all gaps when there is no baseline).
	for _, p := range ready {
		for _, g := range p.gaps {
			hi := g[1]
			if p.collection.PreviousIssued != nil && *p.collection.PreviousIssued < hi {
				hi = *p.collection.PreviousIssued
			}
			if g[0] <= hi {
				if err := emitRange(p, PriorityBackfill, g[0], hi); err != nil {
					return Plan{}, err
				}
			}
		}
	}
	return out, nil
}
