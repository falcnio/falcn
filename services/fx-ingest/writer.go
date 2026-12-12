package fxingest

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	_ "github.com/lib/pq" // PostgreSQL driver ("postgres").

	"github.com/lochin-app/lochin/libs/money"
)

// EnvDatabaseURL is the only DSN source. It is fail-loud when unset
// (outside -dry-run) and its value is never logged or embedded in
// errors.
const EnvDatabaseURL = "LOCHIN_DATABASE_URL"

var (
	// ErrDatabaseConfig marks a missing/blank DSN. The message names
	// the variable, never its value.
	ErrDatabaseConfig = errors.New("database configuration required")
	// ErrDatabaseUnreachable marks a DSN that cannot be pinged. It
	// deliberately does not wrap the driver error, whose text may
	// embed host/user details derived from the DSN.
	ErrDatabaseUnreachable = errors.New("database unreachable")
)

// DSNFromEnv reads LOCHIN_DATABASE_URL through getenv (injectable for
// tests) and fails loud when unset or blank.
func DSNFromEnv(getenv func(string) string) (string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	dsn := strings.TrimSpace(getenv(EnvDatabaseURL))
	if dsn == "" {
		return "", fmt.Errorf("%w: %s is unset", ErrDatabaseConfig, EnvDatabaseURL)
	}
	return dsn, nil
}

// OpenDB opens a bounded PostgreSQL pool for dsn and pings it with a
// short timeout. The caller owns Close.
func OpenDB(ctx context.Context, dsn string) (*sql.DB, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, fmt.Errorf("%w: %s is unset", ErrDatabaseConfig, EnvDatabaseURL)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		dbClose(db)
		return nil, fmt.Errorf("%w: database unreachable", ErrDatabaseUnreachable)
	}
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("%w: database unreachable", ErrDatabaseUnreachable)
	}
	return db, nil
}

func dbClose(db *sql.DB) {
	if db != nil {
		_ = db.Close()
	}
}

// insertTickSQL is the one write: fx_ticks rows are immutable
// observations keyed by (currency, observed_at) (migration 006), so a
// re-delivered or replayed tick — same key, any source — is a conflict
// and is skipped, never updated. That keeps replays and overlapping
// cycles harmless without any read-before-write.
const insertTickSQL = `
	INSERT INTO fx_ticks (currency, usd_micro_per_unit, observed_at, source)
	VALUES ($1, $2, $3, $4)
	ON CONFLICT DO NOTHING`

// InsertResult is counts-only write accounting.
type InsertResult struct {
	Attempted int
	Written   int
	Conflicts int // attempted == written + conflicts
}

// Writer persists aggregated ticks. It depends only on *sql.DB so
// tests can use a real disposable database (env-gated) while the
// cycle logic is tested against a fake TickWriter.
type Writer struct {
	db *sql.DB
}

// NewWriter requires a non-nil database handle.
func NewWriter(db *sql.DB) (*Writer, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: nil database", ErrDatabaseConfig)
	}
	return &Writer{db: db}, nil
}

// InsertTicks writes one fetch cycle's ticks in a single transaction:
// either the whole batch lands or none of it does. Every tick is
// re-validated through money.NewFxRate first — an invalid tick fails
// the batch before any statement runs rather than persisting a
// guessed-at rate.
func (w *Writer) InsertTicks(ctx context.Context, ticks []Tick) (InsertResult, error) {
	result := InsertResult{Attempted: len(ticks)}
	if len(ticks) == 0 {
		return result, nil
	}
	validated := make([]Tick, 0, len(ticks))
	for _, tick := range ticks {
		valid, err := money.NewFxRate(string(tick.Currency), tick.UsdMicroPerMajorUnit, normalizeObservedAt(tick.ObservedAt), tick.Source)
		if err != nil {
			return InsertResult{Attempted: len(ticks)}, fmt.Errorf("%w: invalid tick rejected: %v", ErrFeedInvalid, err)
		}
		validated = append(validated, valid)
	}
	tx, err := w.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after Commit
	stmt, err := tx.PrepareContext(ctx, insertTickSQL)
	if err != nil {
		return result, err
	}
	defer stmt.Close() //nolint:errcheck
	for _, tick := range validated {
		res, err := stmt.ExecContext(ctx, string(tick.Currency), tick.UsdMicroPerMajorUnit, tick.ObservedAt, tick.Source)
		if err != nil {
			return result, err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return result, err
		}
		if affected == 1 {
			result.Written++
		} else {
			result.Conflicts++
		}
	}
	if err := tx.Commit(); err != nil {
		return result, err
	}
	return result, nil
}
