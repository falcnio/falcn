package fxingest

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"github.com/falcnio/falcn/libs/money"
)

// Aggregation policy defaults. All three are provisional configuration,
// chosen for this lane and revisitable with live-feed evidence:
//
//   - MinSources 2: plan §6.7 "median of at least two independent feeds".
//   - DisagreementBps 100 (1%): after outlier trimming, if the retained
//     sources for a bucket spread by more than this (relative to the
//     lowest retained rate, exact integer comparison), the bucket is
//     skipped and counted as a disagreement instead of writing a rate
//     no consensus supports. Stricter than the plan's 5% outlier line
//     on purpose: with two feeds there is no majority to trust, and a
//     >1% gap between the only two observations is not a median, it is
//     a coin flip.
//   - OutlierBps 500 (5%): plan §6.7 verbatim — with at least three
//     sources, a feed deviating more than 5% from the (initial) median
//     is dropped for that tick and the remaining feeds may still form
//     a tick (§6.11 "fall back to the remaining feeds").
const (
	DefaultMinSources      = 2
	DefaultDisagreementBps = 100
	DefaultOutlierBps      = 500
)

// AggregateConfig is the validated aggregation policy.
type AggregateConfig struct {
	// Only the spot adapter opts in to the direct Kraken USDT quote.
	DirectUSDT      bool
	MinSources      int // distinct sources required per bucket (>=1)
	DisagreementBps int // >spread skipped; 0 = exact agreement required
	OutlierBps      int // >deviation from median dropped (>=3 sources); 0 disables
}

// DefaultAggregateConfig returns the lane defaults above.
func DefaultAggregateConfig() AggregateConfig {
	return AggregateConfig{
		MinSources:      DefaultMinSources,
		DisagreementBps: DefaultDisagreementBps,
		OutlierBps:      DefaultOutlierBps,
	}
}

func (c AggregateConfig) Validate() error {
	if c.MinSources < 1 || c.MinSources > 1000 {
		return fmt.Errorf("%w: min-sources %d out of range", ErrAggregateConfig, c.MinSources)
	}
	if c.DisagreementBps < 0 || c.DisagreementBps > 10000 {
		return fmt.Errorf("%w: disagreement-bps %d out of range", ErrAggregateConfig, c.DisagreementBps)
	}
	if c.OutlierBps < 0 || c.OutlierBps > 10000 {
		return fmt.Errorf("%w: outlier-bps %d out of range", ErrAggregateConfig, c.OutlierBps)
	}
	return nil
}

// AggregateStats is counts-only accounting for one Aggregate run: no
// rates or sources ever appear in it, so it is safe to log verbatim.
type AggregateStats struct {
	InputTicks                 int
	Buckets                    int
	Written                    int
	InsufficientSources        int // buckets below MinSources (before or after trimming)
	Disagreements              int // buckets skipped by the disagreement guard
	ConflictingDuplicateSource int // buckets skipped: one source reported two rates
	DuplicateTicks             int // identical re-deliveries collapsed per source
	OutliersDropped            int // individual sources dropped by the 5% rule
	InvalidTicks               int // inputs failing money.NewFxRate re-validation
}

// AggregateResult is the aggregated ticks plus their accounting.
type AggregateResult struct {
	Ticks []Tick
	Stats AggregateStats
}

type bucketKey struct {
	currency   money.Currency
	observedAt time.Time // normalized: UTC, microsecond resolution
}

type sourceRate struct {
	source string
	rate   *big.Int
	text   string
}

// Aggregate collapses raw feed ticks into at most one tick per
// (currency, observed_at) bucket. Bucketing is exact-instant: feeds
// must report the same observed_at (to microsecond storage resolution,
// across timezones) for their ticks to be one observation of one
// instant; neighbouring instants are separate buckets and are never
// merged or averaged across. This is the strict choice: a fuzzy window
// would fabricate simultaneity the feeds did not report.
//
// Per bucket, in order:
//
//  1. Re-validate every input through money.NewFxRate (defensive: the
//     fields are exported, so callers may hand-build invalid ticks).
//     Invalid inputs are counted and excluded.
//  2. Collapse by source. Identical re-deliveries from one source are
//     deduplicated (counted); one source reporting two different rates
//     for the same bucket makes the bucket contested — skipped whole
//     and counted, because no value from that source can be trusted to
//     vote in a median it contradicts itself on. Independence is
//     counted by distinct source slug, so two endpoints both claiming
//     source "x" are one feed, however they are transported.
//  3. Require at least MinSources distinct sources, else skip
//     (counted insufficient). With MinSources=1 (explicit
//     single-source mode) the sole rate is the tick.
//  4. Outlier trimming (plan §6.7): with >=3 sources, drop any source
//     deviating from the initial median by more than OutlierBps
//     (exact integer comparison against the median). Disabled at 0.
//     Never applied with <3 sources, where "the outlier" is undefined.
//  5. Require MinSources again after trimming, else skip (counted
//     insufficient — the fallback feeds could not form a tick).
//  6. Disagreement guard: if (max-min) relative to min exceeds
//     DisagreementBps, skip the bucket (counted disagreement).
//     Boundary: spread exactly at the threshold passes (the rule is
//     strictly greater), all in exact big-integer arithmetic:
//     (max-min)*10000 > min*bps.
//  7. The tick value is the LOWER median of the retained rates: the
//     middle rate for odd counts, element (n-1)/2 for even counts.
//     Chosen over mean-of-two-middles because the lower median is a
//     rate some feed actually reported; a mean would fabricate an
//     unobserved value and need its own rounding rule. It is
//     deterministic and stable under replays.
//
// Written ticks carry source "median:a+b" (distinct retained source
// slugs, sorted) when >=2 sources contributed, or the sole source slug
// in single-source mode. Output is sorted by (currency, observed_at)
// regardless of input order, so replays are byte-stable.
func Aggregate(ticks []Tick, cfg AggregateConfig) (AggregateResult, error) {
	if err := cfg.Validate(); err != nil {
		return AggregateResult{}, err
	}
	stats := AggregateStats{InputTicks: len(ticks)}

	buckets := make(map[bucketKey][]Tick)
	for _, tick := range ticks {
		valid, err := money.NewFxRate(string(tick.Currency), tick.UsdMicroPerMajorUnit, tick.ObservedAt, tick.Source)
		if err != nil {
			stats.InvalidTicks++
			continue
		}
		valid.ObservedAt = normalizeObservedAt(valid.ObservedAt)
		key := bucketKey{currency: valid.Currency, observedAt: valid.ObservedAt}
		buckets[key] = append(buckets[key], valid)
	}
	stats.Buckets = len(buckets)

	keys := make([]bucketKey, 0, len(buckets))
	for key := range buckets {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].currency != keys[j].currency {
			return keys[i].currency < keys[j].currency
		}
		return keys[i].observedAt.Before(keys[j].observedAt)
	})

	out := make([]Tick, 0, len(keys))
	for _, key := range keys {
		tick, skip := aggregateBucket(key, buckets[key], cfg, &stats)
		if skip {
			continue
		}
		out = append(out, tick)
	}
	stats.Written = len(out)
	return AggregateResult{Ticks: out, Stats: stats}, nil
}

func aggregateBucket(key bucketKey, ticks []Tick, cfg AggregateConfig, stats *AggregateStats) (Tick, bool) {
	// Collapse by source.
	bySource := make(map[string]sourceRate, len(ticks))
	contested := false
	for _, tick := range ticks {
		rate, ok := new(big.Int).SetString(tick.UsdMicroPerMajorUnit, 10)
		if !ok {
			stats.InvalidTicks++
			continue
		}
		if prev, seen := bySource[tick.Source]; seen {
			if prev.text != tick.UsdMicroPerMajorUnit {
				contested = true
			} else {
				stats.DuplicateTicks++
			}
			continue
		}
		bySource[tick.Source] = sourceRate{source: tick.Source, rate: rate, text: tick.UsdMicroPerMajorUnit}
	}
	if contested {
		stats.ConflictingDuplicateSource++
		return Tick{}, true
	}

	retained := make([]sourceRate, 0, len(bySource))
	for _, sr := range bySource {
		retained = append(retained, sr)
	}
	if cfg.DirectUSDT && key.currency == money.USDT && len(retained) == 1 && retained[0].source == krakenUSDT {
		return ticks[0], false
	}
	if len(retained) < cfg.MinSources {
		stats.InsufficientSources++
		return Tick{}, true
	}
	sortByRate(retained)

	// Plan §6.7 outlier trimming against the initial median.
	if cfg.OutlierBps > 0 && len(retained) >= 3 {
		median := retained[(len(retained)-1)/2].rate
		kept := retained[:0]
		for _, sr := range retained {
			if deviatesBeyond(sr.rate, median, cfg.OutlierBps) {
				stats.OutliersDropped++
				continue
			}
			kept = append(kept, sr)
		}
		retained = kept
		if len(retained) < cfg.MinSources {
			stats.InsufficientSources++
			return Tick{}, true
		}
		sortByRate(retained)
	}

	// Disagreement guard on the retained spread, relative to the
	// lowest retained rate: (max-min)*10000 > min*bps.
	min, max := retained[0].rate, retained[len(retained)-1].rate
	spread := new(big.Int).Sub(max, min)
	lhs := new(big.Int).Mul(spread, big.NewInt(10000))
	rhs := new(big.Int).Mul(min, big.NewInt(int64(cfg.DisagreementBps)))
	if lhs.Cmp(rhs) > 0 {
		stats.Disagreements++
		return Tick{}, true
	}

	median := retained[(len(retained)-1)/2]
	label := medianSourceLabel(retained)
	tick, err := money.NewFxRate(string(key.currency), median.text, key.observedAt, label)
	if err != nil {
		// Unreachable for retained rates re-validated above and the
		// bounded label alphabet, but fail closed rather than emit.
		stats.InvalidTicks++
		return Tick{}, true
	}
	return tick, false
}

func sortByRate(rates []sourceRate) {
	sort.Slice(rates, func(i, j int) bool {
		if c := rates[i].rate.Cmp(rates[j].rate); c != 0 {
			return c < 0
		}
		return rates[i].source < rates[j].source
	})
}

// deviatesBeyond reports |v-med|*10000 > med*bps, exactly.
func deviatesBeyond(v, med *big.Int, bps int) bool {
	diff := new(big.Int).Sub(v, med)
	diff.Abs(diff)
	lhs := new(big.Int).Mul(diff, big.NewInt(10000))
	rhs := new(big.Int).Mul(med, big.NewInt(int64(bps)))
	return lhs.Cmp(rhs) > 0
}

func medianSourceLabel(retained []sourceRate) string {
	if len(retained) == 1 {
		return retained[0].source
	}
	names := make([]string, 0, len(retained))
	for _, sr := range retained {
		names = append(names, sr.source)
	}
	sort.Strings(names)
	return "median:" + strings.Join(names, "+")
}
