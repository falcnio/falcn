// Package projectorrunner is the production assembly for the Postgres
// event log -> projector pipeline (plan section 5.3 `projector`, section
// 7.7 event catalog, section 12.2 changefeed ordering): a checkpointed
// loop that repeatedly applies the next bounded batch of durable events
// through libs/projector, plus the offline fixture replay that feeds
// recorded observations through normalize -> eventstore.Append ->
// projector.Apply (see replay.go).
//
// This package owns no event application logic of its own. Checkpoint
// reads here are observability only (pending/lag counts for logs and the
// idle decision); libs/projector remains the single writer of projection
// state and of the checkpoint advance, inside its own transaction. If a
// batch call fails, the runner backs off and retries: it never skips
// ahead on its own, because skipping would silently break the checkpoint
// contract. Whether a failing event aborts the batch or is quarantined
// and counted skipped is entirely the projector's decision behind the
// Apply API; the runner only reacts to the (applied, skipped, err)
// result.
package projectorrunner

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
)

var ErrInvalid = errors.New("invalid projector runner configuration")

const (
	DefaultBatchSize      = 500
	MaxBatchSize          = 5000
	DefaultPollInterval   = time.Second
	DefaultBackoffInitial = 500 * time.Millisecond
	DefaultBackoffMax     = 30 * time.Second

	envDatabaseURL    = "LOCHIN_DATABASE_URL"
	envBatchSize      = "LOCHIN_PROJECTOR_BATCH_SIZE"
	envPollInterval   = "LOCHIN_PROJECTOR_POLL_INTERVAL"
	envBackoffInitial = "LOCHIN_PROJECTOR_BACKOFF_INITIAL"
	envBackoffMax     = "LOCHIN_PROJECTOR_BACKOFF_MAX"
)

// Applier is the libs/projector Apply surface the runner drives. One call
// applies up to limit events after the checkpoint in one transaction and
// returns how many changed state vs were skipped.
type Applier interface {
	Apply(ctx context.Context, limit int) (applied, skipped int, err error)
}

// PendingInfo is the observability snapshot read before an Apply call.
type PendingInfo struct {
	CheckpointSeq uint64
	Pending       int
	LastSeq       uint64
}

// Lag is LastSeq - CheckpointSeq, guarded against underflow.
func (p PendingInfo) Lag() uint64 {
	if p.LastSeq <= p.CheckpointSeq {
		return 0
	}
	return p.LastSeq - p.CheckpointSeq
}

// Peeker reports how many events sit after the projector checkpoint.
// It is optional: a nil Peeker makes the runner call Apply directly and
// treat a zero-count batch as idle.
type Peeker interface {
	Peek(ctx context.Context, batchSize int) (PendingInfo, error)
}

// Config carries env-only runner settings (plan section 5.3 env-gated
// service pattern, following cmd/gateway). DatabaseURL is deliberately
// never logged.
type Config struct {
	DatabaseURL    string
	BatchSize      int
	PollInterval   time.Duration
	BackoffInitial time.Duration
	BackoffMax     time.Duration
	Logger         *slog.Logger
}

// ConfigFromEnv parses the LOCHIN_* environment. Missing optional values
// take the defaults above; malformed values fail loud with the variable
// name (never its value, and never the database URL).
func ConfigFromEnv() (Config, error) {
	return ConfigFromLookup(os.Getenv)
}

// ConfigFromLookup is ConfigFromEnv with an injectable lookup for tests.
func ConfigFromLookup(getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	cfg := Config{
		DatabaseURL:    getenv(envDatabaseURL),
		BatchSize:      DefaultBatchSize,
		PollInterval:   DefaultPollInterval,
		BackoffInitial: DefaultBackoffInitial,
		BackoffMax:     DefaultBackoffMax,
	}
	if raw := getenv(envBatchSize); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			return Config{}, ErrInvalid
		}
		cfg.BatchSize = value
	}
	var err error
	if cfg.PollInterval, err = parseDurationEnv(getenv, envPollInterval, cfg.PollInterval); err != nil {
		return Config{}, err
	}
	if cfg.BackoffInitial, err = parseDurationEnv(getenv, envBackoffInitial, cfg.BackoffInitial); err != nil {
		return Config{}, err
	}
	if cfg.BackoffMax, err = parseDurationEnv(getenv, envBackoffMax, cfg.BackoffMax); err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(false); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func parseDurationEnv(getenv func(string) string, name string, fallback time.Duration) (time.Duration, error) {
	raw := getenv(name)
	if raw == "" {
		return fallback, nil
	}
	value, err := time.ParseDuration(raw)
	if err != nil {
		return 0, ErrInvalid
	}
	return value, nil
}

// Validate checks the bounded numeric settings. When requireDB is true an
// empty DatabaseURL is an error: the runner and the non-dry-run replay
// modes fail loud without LOCHIN_DATABASE_URL instead of fabricating a
// connected state (the gateway's foundation-mode honesty, inverted for a
// worker whose only job is the database pipeline).
func (c Config) Validate(requireDB bool) error {
	if requireDB && strings.TrimSpace(c.DatabaseURL) == "" {
		return ErrInvalid
	}
	if c.BatchSize <= 0 || c.BatchSize > MaxBatchSize {
		return ErrInvalid
	}
	if c.PollInterval <= 0 || c.BackoffInitial <= 0 || c.BackoffMax < c.BackoffInitial {
		return ErrInvalid
	}
	return nil
}

// ErrorKind reduces an error to a log-safe class token. Structured logs
// from this package carry event ids, sequence numbers and counts only;
// raw driver/server error text is never logged because it is not
// guaranteed free of row values.
func ErrorKind(err error) string {
	if err == nil {
		return ""
	}
	var perr *pq.Error
	if errors.As(err, &perr) && perr.Code != "" {
		return "sqlstate_" + string(perr.Code)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return "context"
	}
	return "operation_failed"
}

// DBPeeker is the small same-schema read query used for pending/lag
// observability. libs/eventstore exposes Append/Lookup/LastSeq but no
// "batch after checkpoint" read, and libs/projector deliberately keeps
// its checkpoint keys private; the checkpoint row identity below follows
// the same SQL literals already used by libs/snapshotstats and the
// gateway read models. This peeker never writes state.
type DBPeeker struct {
	db *sql.DB
}

func NewDBPeeker(db *sql.DB) (*DBPeeker, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	return &DBPeeker{db: db}, nil
}

// Peek returns the catalog-items v1 checkpoint, the pending count capped
// at batchSize (so a full batch reads as exactly batchSize), and the
// highest allocated event sequence.
func (p *DBPeeker) Peek(ctx context.Context, batchSize int) (PendingInfo, error) {
	if p == nil || p.db == nil || batchSize <= 0 || batchSize > MaxBatchSize {
		return PendingInfo{}, ErrInvalid
	}
	var info PendingInfo
	err := p.db.QueryRowContext(ctx, `
		SELECT last_seq FROM projection_checkpoints
		WHERE projection='catalog-items' AND version=1 AND partition_key='all'`).Scan(&info.CheckpointSeq)
	if errors.Is(err, sql.ErrNoRows) {
		info.CheckpointSeq = 0
	} else if err != nil {
		return PendingInfo{}, err
	}
	if err := p.db.QueryRowContext(ctx, `
		SELECT count(*) FROM (SELECT 1 FROM events WHERE seq > $1 ORDER BY seq LIMIT $2) AS pending_batch`,
		info.CheckpointSeq, batchSize).Scan(&info.Pending); err != nil {
		return PendingInfo{}, err
	}
	err = p.db.QueryRowContext(ctx, `SELECT last_seq FROM event_sequence WHERE id`).Scan(&info.LastSeq)
	if errors.Is(err, sql.ErrNoRows) {
		info.LastSeq = 0
	} else if err != nil {
		return PendingInfo{}, err
	}
	if info.LastSeq < info.CheckpointSeq {
		info.LastSeq = info.CheckpointSeq
	}
	return info, nil
}

// Runner is the checkpointed apply loop.
type Runner struct {
	applier Applier
	peeker  Peeker
	cfg     Config
	logger  *slog.Logger
	sleep   func(ctx context.Context, d time.Duration) bool
}

// NewRunner builds a Runner. peeker may be nil (Apply-only mode).
func NewRunner(applier Applier, peeker Peeker, cfg Config) (*Runner, error) {
	if applier == nil {
		return nil, ErrInvalid
	}
	if err := cfg.Validate(false); err != nil {
		return nil, err
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Runner{applier: applier, peeker: peeker, cfg: cfg, logger: logger, sleep: sleepContext}, nil
}

// Run loops until ctx is done: peek (when configured), apply one bounded
// batch, repeat immediately while batches are non-empty, poll-sleep when
// idle, and exponential-backoff (capped) on peek/apply errors. A clean
// ctx cancellation returns nil so signal shutdown exits 0; the in-flight
// Apply transaction, if any, rolls back in libs/projector and the batch
// is simply retried by the next process start.
func (r *Runner) Run(ctx context.Context) error {
	if r == nil || r.applier == nil {
		return ErrInvalid
	}
	backoff := r.cfg.BackoffInitial
	for {
		if ctx.Err() != nil {
			return nil
		}
		var info PendingInfo
		if r.peeker != nil {
			peeked, err := r.peeker.Peek(ctx, r.cfg.BatchSize)
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				r.logger.Warn("projector peek failed; backing off",
					"error_kind", ErrorKind(err), "backoff_ms", backoff.Milliseconds(),
					"batch_size", r.cfg.BatchSize)
				if !r.sleep(ctx, backoff) {
					return nil
				}
				backoff = nextBackoff(backoff, r.cfg)
				continue
			}
			info = peeked
			if info.Pending == 0 {
				r.logger.Debug("projector idle",
					"checkpoint_seq", info.CheckpointSeq, "last_seq", info.LastSeq, "lag", info.Lag())
				if !r.sleep(ctx, r.cfg.PollInterval) {
					return nil
				}
				continue
			}
		}
		applied, skipped, err := r.applier.Apply(ctx, r.cfg.BatchSize)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			r.logger.Error("projector apply failed; backing off",
				"error_kind", ErrorKind(err), "backoff_ms", backoff.Milliseconds(),
				"batch_size", r.cfg.BatchSize,
				"checkpoint_seq", info.CheckpointSeq, "pending", info.Pending, "lag", info.Lag())
			if !r.sleep(ctx, backoff) {
				return nil
			}
			backoff = nextBackoff(backoff, r.cfg)
			continue
		}
		backoff = r.cfg.BackoffInitial
		r.logger.Info("projector batch applied",
			"applied", applied, "skipped", skipped,
			"checkpoint_seq", info.CheckpointSeq, "pending", info.Pending, "lag", info.Lag(),
			"batch_size", r.cfg.BatchSize)
		if applied+skipped == 0 && !r.sleep(ctx, r.cfg.PollInterval) {
			return nil
		}
	}
}

// ApplyUntilDrained applies batches until a call reports no work. It is
// the one-shot drain used by replay and by the binary's -once mode; an
// error returns the partial totals accumulated so far.
func ApplyUntilDrained(ctx context.Context, applier Applier, batchSize int) (applied, skipped int, err error) {
	if applier == nil || batchSize <= 0 || batchSize > MaxBatchSize {
		return 0, 0, ErrInvalid
	}
	for {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return applied, skipped, ctxErr
		}
		batchApplied, batchSkipped, applyErr := applier.Apply(ctx, batchSize)
		applied += batchApplied
		skipped += batchSkipped
		if applyErr != nil {
			return applied, skipped, applyErr
		}
		if batchApplied+batchSkipped == 0 {
			return applied, skipped, nil
		}
	}
}

func nextBackoff(current time.Duration, cfg Config) time.Duration {
	next := current * 2
	if next < cfg.BackoffInitial {
		next = cfg.BackoffInitial
	}
	if next > cfg.BackoffMax {
		next = cfg.BackoffMax
	}
	return next
}

// sleepContext reports false when ctx ends before the timer fires.
func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
