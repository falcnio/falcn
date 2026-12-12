package scheduler

import (
	"context"
	"errors"
	"time"
)

// Continuous loop mode (plan 6.2.3 polling cadences, 6.10).
//
// RunLoop executes SweepOnce passes — each pass reloads its
// snapshot through Deps.Snapshots (the DB snapshot source queries
// projected PostgreSQL fresh on every Snapshot call), replans with
// completeness.Compute, runs bounded sweeps per plan and emits to
// Deps.Sink — until the context is cancelled (graceful shutdown via
// signal context in the command) or MaxPasses is reached.
//
// Scheduling discipline:
//   - A successful pass is followed by an Interval wait.
//   - A failed pass (SweepOnce returned an error, e.g. a DB snapshot
//     load failure) is followed by exponential backoff:
//     BackoffBase, 2x, 4x, ... capped at BackoffMax. Consecutive
//     failures back off further; any success resets the sequence.
//     The loop never hot-spins on a failing dependency.
//   - Per-task failures inside an otherwise successful pass do not
//     return an error from SweepOnce; they surface in the pass
//     Report (and the command's per-pass summary counts) and the
//     next pass runs at the normal interval.
//   - Pass failures are never returned and never silent: every pass
//     is reported through OnPass with its Report and its error
//     (pass-level), from which callers log a safe kind via
//     PassErrorKind. Only context cancellation (or a Sleep error
//     unrelated to cancellation) ends the loop with an error.
//
// Waits happen after each pass (fixed delay, not a ticker), so a
// long pass cannot bunch catch-up passes. Sleep and the pass
// callback are injectable so tick scheduling, backoff and shutdown
// are testable with a fake clock and no real waiting.
type LoopOptions struct {
	// Interval overrides Config.LoopInterval when > 0.
	Interval time.Duration
	// BackoffBase is the first failure wait (0 = Interval).
	BackoffBase time.Duration
	// BackoffMax caps the failure wait (0 = 5m, at least BackoffBase).
	BackoffMax time.Duration
	// Sleep waits between passes (nil = real timer honoring ctx).
	Sleep func(ctx context.Context, d time.Duration) error
	// OnPass is called after every pass with its Report and the
	// pass-level error (nil on success).
	OnPass func(report Report, err error)
	// MaxPasses bounds the number of passes when > 0 (0 = run until
	// ctx is cancelled). Reaching it returns nil.
	MaxPasses int
}

const defaultLoopBackoffMax = 5 * time.Minute

func (o LoopOptions) withDefaults(interval time.Duration) (LoopOptions, error) {
	out := o
	if out.Interval < 0 || out.BackoffBase < 0 || out.BackoffMax < 0 || out.MaxPasses < 0 {
		return LoopOptions{}, ErrInvalid
	}
	if out.BackoffBase == 0 {
		out.BackoffBase = interval
	}
	if out.BackoffMax == 0 {
		out.BackoffMax = defaultLoopBackoffMax
		if out.BackoffMax < out.BackoffBase {
			out.BackoffMax = out.BackoffBase
		}
	}
	if out.BackoffMax < out.BackoffBase {
		return LoopOptions{}, ErrInvalid
	}
	if out.Sleep == nil {
		out.Sleep = func(ctx context.Context, d time.Duration) error {
			if d <= 0 {
				return ctx.Err()
			}
			timer := time.NewTimer(d)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
				return nil
			}
		}
	}
	return out, nil
}

// backoffFor returns the wait after the failures-th consecutive
// failed pass: base * 2^(failures-1), capped, overflow-safe.
func (o LoopOptions) backoffFor(failures int) time.Duration {
	wait := o.BackoffBase
	for i := 1; i < failures; i++ {
		if wait >= o.BackoffMax {
			return o.BackoffMax
		}
		wait *= 2
		if wait <= 0 {
			return o.BackoffMax
		}
	}
	if wait > o.BackoffMax {
		return o.BackoffMax
	}
	return wait
}

// RunLoop runs SweepOnce passes with interval pacing and failure
// backoff until ctx is cancelled or MaxPasses passes complete.
// Cancellation returns ctx.Err(); reaching MaxPasses returns nil.
func RunLoop(ctx context.Context, cfg Config, deps Deps, opts LoopOptions) error {
	cfg = cfg.withDefaults()
	if opts.Interval < 0 {
		return ErrInvalid
	}
	if opts.Interval > 0 {
		cfg.LoopInterval = opts.Interval
	}
	if err := cfg.validate(); err != nil {
		return err
	}
	opts, err := opts.withDefaults(cfg.LoopInterval)
	if err != nil {
		return err
	}
	passes := 0
	failures := 0
	for {
		report, passErr := SweepOnce(ctx, cfg, deps)
		passes++
		if opts.OnPass != nil {
			opts.OnPass(report, passErr)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if opts.MaxPasses > 0 && passes >= opts.MaxPasses {
			return nil
		}
		var wait time.Duration
		if passErr == nil {
			failures = 0
			wait = cfg.LoopInterval
		} else {
			failures++
			wait = opts.backoffFor(failures)
		}
		if err := opts.Sleep(ctx, wait); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

// PassErrorKind reduces a pass-level error to a log-safe token for
// per-pass summaries. It never embeds the underlying error text,
// which for database/driver failures can carry host or credential
// details derived from a DSN.
func PassErrorKind(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled):
		return "context_canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "context_deadline"
	case errors.Is(err, ErrLiveEndpointMissing):
		return "live_endpoint_missing"
	case errors.Is(err, ErrResalePriceUnavailable):
		return "resale_price_unavailable"
	case errors.Is(err, ErrCollectionUnmapped):
		return "collection_unmapped"
	case errors.Is(err, ErrSnapshotNotReady):
		return "snapshot_not_ready"
	case errors.Is(err, ErrSnapshotTooLarge):
		return "snapshot_too_large"
	case errors.Is(err, ErrDatabaseConfig):
		return "database_config"
	case errors.Is(err, ErrDatabaseUnreachable):
		return "database_unreachable"
	case errors.Is(err, ErrSourceMissing):
		return "source_missing"
	case errors.Is(err, ErrInvalid):
		return "invalid"
	default:
		return "operation_failed"
	}
}
