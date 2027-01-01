package fxingest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"time"
)

// DefaultInterval is the plan §6.7 cadence: one tick per second.
const DefaultInterval = time.Second

// MinInterval clamps the loop interval: faster than 1s would fabricate
// ticks the feeds did not observe at that cadence, so anything below
// the plan cadence is raised to it rather than honoured.
const MinInterval = time.Second

// NormalizeInterval clamps d to [MinInterval, ...].
func NormalizeInterval(d time.Duration) time.Duration {
	if d < MinInterval {
		return MinInterval
	}
	return d
}

// TickWriter is the write side of one cycle (Writer in production, a
// fake in tests).
type TickWriter interface {
	InsertTicks(ctx context.Context, ticks []Tick) (InsertResult, error)
}

// CycleStats is counts-only accounting for one fetch→aggregate→write
// cycle, safe to log verbatim (no rates, sources, URLs or DSNs).
type CycleStats struct {
	Fetched              int
	Aggregate            AggregateStats
	WouldWrite           int // dry-run only: ticks that would be written
	Written              int
	Conflicts            int
	SkippedDisagreements int
}

// Runner executes cycles against one source. DryRun prints the
// would-write ticks (median applied, same JSON shape as the feeds) to
// DryRunOut instead of touching a database; Writer is then unused.
type Runner struct {
	Source    FeedSource
	Aggregate AggregateConfig
	Writer    TickWriter
	DryRun    bool
	DryRunOut io.Writer // required when DryRun
	Logger    *slog.Logger

	warned bool // single-source warning already emitted (sequential use)
}

func (r *Runner) validate() error {
	if r.Source == nil {
		return fmt.Errorf("%w: nil feed source", ErrFeedConfig)
	}
	if err := r.Aggregate.Validate(); err != nil {
		return err
	}
	if r.DryRun {
		if r.DryRunOut == nil {
			return fmt.Errorf("%w: dry-run output writer required", ErrFeedConfig)
		}
	} else if r.Writer == nil {
		return fmt.Errorf("%w: tick writer required (or -dry-run)", ErrFeedConfig)
	}
	return nil
}

func (r *Runner) log() *slog.Logger {
	if r.Logger != nil {
		return r.Logger
	}
	return slog.Default()
}

// warnSingleSource makes the degraded mode impossible to miss: with
// MinSources=1 the "median" is one feed's word alone.
func (r *Runner) warnSingleSource() {
	if r.Aggregate.MinSources == 1 {
		r.log().Warn("fx-ingest single-source mode: ticks may be written from one feed (median-of-one)",
			"min_sources", 1)
	}
}

// RunOnce performs exactly one fetch→aggregate→write (or dry-run print)
// cycle. Fetch/aggregate/write failures are returned for the caller to
// log by ErrorKind; partial HTTP feed failures do not fail the cycle
// (remaining feeds still formed ticks), matching plan §6.11 fallback.
func (r *Runner) RunOnce(ctx context.Context) (CycleStats, error) {
	if err := r.validate(); err != nil {
		return CycleStats{}, err
	}
	r.warnSingleSourceOnce()
	ticks, err := r.Source.Fetch(ctx)
	if err != nil {
		return CycleStats{}, err
	}
	stats := CycleStats{Fetched: len(ticks)}
	agg, err := Aggregate(ticks, r.Aggregate)
	if err != nil {
		return stats, err
	}
	stats.Aggregate = agg.Stats
	stats.SkippedDisagreements = agg.Stats.Disagreements

	if r.DryRun {
		stats.WouldWrite = len(agg.Ticks)
		for _, tick := range agg.Ticks {
			line, merr := json.Marshal(tickWire{
				Currency:             string(tick.Currency),
				UsdMicroPerMajorUnit: tick.UsdMicroPerMajorUnit,
				USDExact:             tick.USDExact,
				ObservedAt:           tick.ObservedAt.UTC().Format(time.RFC3339Nano),
				Source:               tick.Source,
			})
			if merr != nil {
				return stats, fmt.Errorf("%w: dry-run encode failed", ErrFeedFetch)
			}
			if _, werr := fmt.Fprintf(r.DryRunOut, "%s\n", line); werr != nil {
				return stats, werr
			}
		}
	} else {
		result, err := r.Writer.InsertTicks(ctx, agg.Ticks)
		if err != nil {
			return stats, err
		}
		stats.Written = result.Written
		stats.Conflicts = result.Conflicts
	}
	r.log().Info("fx-ingest cycle complete",
		"fetched", stats.Fetched,
		"buckets", agg.Stats.Buckets,
		"written", stats.Written,
		"would_write", stats.WouldWrite,
		"conflicts", stats.Conflicts,
		"insufficient_sources", agg.Stats.InsufficientSources,
		"disagreements", agg.Stats.Disagreements,
		"conflicting_duplicate_source", agg.Stats.ConflictingDuplicateSource,
		"outliers_dropped", agg.Stats.OutliersDropped,
		"invalid_ticks", agg.Stats.InvalidTicks,
		"dry_run", r.DryRun,
	)
	return stats, nil
}

// warned tracks the once-per-Runner single-source warning. It is a
// plain bool: a Runner is driven by one goroutine (RunOnce/Run are
// sequential), never concurrently.
func (r *Runner) warnSingleSourceOnce() {
	if r.Aggregate.MinSources == 1 && !r.warned {
		r.warned = true
		r.warnSingleSource()
	}
}

// Run loops cycles immediately and then every interval (clamped to
// >= MinInterval) until ctx is cancelled, returning nil on graceful
// shutdown. A failed cycle is logged by kind and the loop continues:
// one bad fetch must not kill a tick writer that the next second may
// recover (§6.11 silence/fallback), and -once is the mode that turns a
// cycle failure into a process exit.
func (r *Runner) Run(ctx context.Context, interval time.Duration) error {
	if err := r.validate(); err != nil {
		return err
	}
	r.warnSingleSourceOnce()
	interval = NormalizeInterval(interval)
	// Do not issue catch-up requests after a slow exchange response.
	for {
		started := time.Now()
		if _, err := r.RunOnce(ctx); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			r.log().Warn("fx-ingest cycle failed", "error_kind", ErrorKind(err))
		}
		timer := time.NewTimer(interval - time.Since(started))
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}
