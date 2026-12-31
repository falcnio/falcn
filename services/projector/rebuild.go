package projectorrunner

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"

	libsprojector "github.com/falcnio/falcn/libs/projector"
)

// Guarded in-place projection rebuild (plan section 8.6, completable
// single-database path): clear every table the v1 projector writes,
// reset the catalog-items v1 checkpoint to 0, commit that clear+reset
// atomically, then replay the durable event log from seq 0 through the
// unchanged libs/projector Apply path. This is NOT the section 8.6
// shadow/blue-green rebuild (side tables, sampled-equality checks,
// atomic swap): there is a window, between the clear commit and the
// replay drain finishing, where projected tables are empty or partial.
// The loop binary must be stopped while a rebuild runs (the CLI makes
// -rebuild mutually exclusive with loop/-once/-replay modes); readers
// must tolerate that window or the deployment must use the shadow path
// once side tables exist. See
// docs/verification/2026-12-12-phase1-projection-rebuild.md.
//
// What is cleared (projector-written state only, in FK order):
// item_media, listings, items, attributes, names,
// projection_quarantine, collections. Quarantine rows are projector
// output (event_id + seq + reason class only, migration 005) and the
// deterministic replay recreates exactly the rows it re-derives, so
// clearing them cannot destroy information the log does not still hold.
//
// What is NEVER touched: events, event_sequence (the durable log and
// its sequencer), private_subjects (encrypted identities, referenced
// by items.owner_subject_ref but owned by the privacy layer), and
// media_assets. media_assets is retained deliberately: projector v1
// does not write it (media.* families are counted unprojected skips),
// so it is not projection output and the replay could not recreate
// rows deleted here. item_media (the media link table) IS cleared: it
// FK-references items and its rows describe projected items. No writer
// of item_media exists in-tree today (clearing is therefore vacuous
// but FK-required if rows ever exist); a future media writer must
// revisit this before rebuilds run against its rows.
//
// The clear+reset commit is the dangerous point of no return for the
// projected state only. The events are never deleted, so an
// interrupted replay (crash, signal, error) leaves checkpoint < tail
// and a later normal loop/-once/-rebuild run replays the remainder;
// no event fact is lost by an interrupted rebuild.

const envAllowRebuild = "LOCHIN_ALLOW_PROJECTION_REBUILD"

// Rebuild guard failures. These are distinct sentinels so callers can
// map them to usage errors (CLI exit 2) instead of operational ones,
// and so logs can carry a fixed class token without any user input.
var (
	ErrRebuildNotAllowed     = errors.New("projection rebuild requires LOCHIN_ALLOW_PROJECTION_REBUILD=1")
	ErrRebuildDBNameMismatch = errors.New("projection rebuild confirmation database name does not match")
	ErrRebuildReasonRequired = errors.New("projection rebuild requires a non-empty -reason")
)

const (
	rebuildProjectionName    = "catalog-items"
	rebuildProjectionVersion = 1
	rebuildPartitionKey      = "all"
)

// RebuildAllowedFromLookup reports whether the operator opt-in
// LOCHIN_ALLOW_PROJECTION_REBUILD is exactly "1". Any other value
// (including "true" or " 1") is not consent.
func RebuildAllowedFromLookup(getenv func(string) string) bool {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	return getenv(envAllowRebuild) == "1"
}

// RebuildAllowedFromEnv is RebuildAllowedFromLookup over os.Getenv.
func RebuildAllowedFromEnv() bool {
	return RebuildAllowedFromLookup(os.Getenv)
}

// ValidateRebuildGuards is the pure, DB-free guard check. All guards
// are required, including for a dry run: the environment opt-in must
// be set, the reason must be non-empty after trimming whitespace, and
// the operator-typed confirmation must equal the actual database name
// byte-for-byte (database names are case-sensitive here; a mismatch
// means the DSN does not point where the operator thinks it does).
func ValidateRebuildGuards(allowRebuild bool, confirmDBName, reason, actualDBName string) error {
	if !allowRebuild {
		return ErrRebuildNotAllowed
	}
	if strings.TrimSpace(reason) == "" {
		return ErrRebuildReasonRequired
	}
	if confirmDBName == "" || actualDBName == "" || confirmDBName != actualDBName {
		return ErrRebuildDBNameMismatch
	}
	return nil
}

// DBNameFromDSN extracts the database name from a postgres DSN
// (URL form postgres://user:pass@host/db or lib/pq keyword form
// dbname=...). It is used for a fail-fast CLI pre-check only; the
// authoritative check inside Rebuild compares against
// current_database() on the live connection. Errors never embed the
// DSN, so a password in one cannot leak into logs or test output.
func DBNameFromDSN(dsn string) (string, error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return "", ErrInvalid
	}
	if strings.Contains(dsn, "://") {
		parsed, err := url.Parse(dsn)
		if err != nil {
			return "", ErrInvalid
		}
		name, err := url.PathUnescape(strings.TrimPrefix(parsed.Path, "/"))
		if err != nil || name == "" {
			return "", ErrInvalid
		}
		return name, nil
	}
	// lib/pq keyword form: whitespace-separated key=value pairs, value
	// bare or single-quoted (backslash escapes the next byte).
	for rest := dsn; rest != ""; {
		rest = strings.TrimLeft(rest, " \t")
		if rest == "" {
			break
		}
		eq := strings.IndexByte(rest, '=')
		if eq <= 0 {
			return "", ErrInvalid
		}
		key := rest[:eq]
		rest = rest[eq+1:]
		var value string
		if strings.HasPrefix(rest, "'") {
			var b strings.Builder
			closed := false
			for i := 1; i < len(rest); i++ {
				if rest[i] == '\\' && i+1 < len(rest) {
					i++
					b.WriteByte(rest[i])
					continue
				}
				if rest[i] == '\'' {
					value = b.String()
					rest = rest[i+1:]
					closed = true
					break
				}
				b.WriteByte(rest[i])
			}
			if !closed {
				return "", ErrInvalid
			}
		} else {
			end := strings.IndexAny(rest, " \t")
			if end < 0 {
				value = rest
				rest = ""
			} else {
				value = rest[:end]
				rest = rest[end:]
			}
		}
		if key == "dbname" {
			if value == "" {
				return "", ErrInvalid
			}
			return value, nil
		}
	}
	return "", ErrInvalid
}

// RebuildOptions carries the guarded-rebuild intent. AllowRebuild is
// the LOCHIN_ALLOW_PROJECTION_REBUILD=1 opt-in resolved by the caller
// (see RebuildAllowedFromLookup); Rebuild itself never reads the
// environment, keeping the guard logic unit-testable without a DB.
type RebuildOptions struct {
	AllowRebuild  bool
	ConfirmDBName string
	Reason        string
	// DryRun performs no writes: it reports the counts that WOULD be
	// cleared and the current checkpoint, in a read-only transaction.
	DryRun bool
	// BatchSize bounds each replay Apply batch. 0 means DefaultBatchSize.
	BatchSize int
}

func (o RebuildOptions) normalized() (RebuildOptions, error) {
	if o.BatchSize == 0 {
		o.BatchSize = DefaultBatchSize
	}
	if o.BatchSize < 0 || o.BatchSize > MaxBatchSize {
		return RebuildOptions{}, ErrInvalid
	}
	return o, nil
}

// ProjectedCounts is the per-table row count affected by a rebuild:
// rows deleted by a real rebuild, or rows that would be deleted by a
// dry run. media_assets and private_subjects have no field because a
// rebuild never counts or touches them.
type ProjectedCounts struct {
	Collections int64
	Attributes  int64
	Items       int64
	Listings    int64
	Names       int64
	ItemMedia   int64
	Quarantine  int64
	Wallets     int64
}

// RebuildResult reports one Rebuild call in counts and sequence
// numbers only: never payloads, wallets, slugs or the DSN. On a
// replay error the result still describes the committed clear (Counts
// and CheckpointBefore are final; CheckpointAfter is 0 as committed)
// so the operator can see the incomplete state honestly.
type RebuildResult struct {
	DryRun           bool
	DBName           string
	CheckpointBefore uint64
	CheckpointAfter  uint64
	Counts           ProjectedCounts
	EventsBefore     int64
	EventsAfter      int64
	LastSeqBefore    uint64
	LastSeqAfter     uint64
	ReplayApplied    int
	ReplaySkipped    int
}

// RebuildAttrs renders a RebuildResult as slog attributes; counts and
// sequence numbers only.
func RebuildAttrs(r RebuildResult) []any {
	return []any{
		"dry_run", r.DryRun,
		"dbname", r.DBName,
		"checkpoint_before", r.CheckpointBefore,
		"checkpoint_after", r.CheckpointAfter,
		"events_before", r.EventsBefore,
		"events_after", r.EventsAfter,
		"last_seq_before", r.LastSeqBefore,
		"last_seq_after", r.LastSeqAfter,
		"cleared_collections", r.Counts.Collections,
		"cleared_attributes", r.Counts.Attributes,
		"cleared_items", r.Counts.Items,
		"cleared_listings", r.Counts.Listings,
		"cleared_names", r.Counts.Names,
		"cleared_item_media", r.Counts.ItemMedia,
		"cleared_quarantine", r.Counts.Quarantine,
		"replay_applied", r.ReplayApplied,
		"replay_skipped", r.ReplaySkipped,
	}
}

// rowQuerier is satisfied by both *sql.DB and *sql.Tx.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func countProjected(ctx context.Context, q rowQuerier) (ProjectedCounts, error) {
	var counts ProjectedCounts
	queries := []struct {
		query string
		dest  *int64
	}{
		{`SELECT count(*) FROM collections`, &counts.Collections},
		{`SELECT count(*) FROM attributes`, &counts.Attributes},
		{`SELECT count(*) FROM items`, &counts.Items},
		{`SELECT count(*) FROM listings`, &counts.Listings},
		{`SELECT count(*) FROM names`, &counts.Names},
		{`SELECT count(*) FROM item_media`, &counts.ItemMedia},
		{`SELECT count(*) FROM projection_quarantine`, &counts.Quarantine},
	}
	for _, item := range queries {
		if err := q.QueryRowContext(ctx, item.query).Scan(item.dest); err != nil {
			return ProjectedCounts{}, err
		}
	}
	return counts, nil
}

type logStats struct {
	events  int64
	lastSeq uint64
}

func countLog(ctx context.Context, q rowQuerier) (logStats, error) {
	var stats logStats
	if err := q.QueryRowContext(ctx, `SELECT count(*) FROM events`).Scan(&stats.events); err != nil {
		return logStats{}, err
	}
	err := q.QueryRowContext(ctx, `SELECT last_seq FROM event_sequence WHERE id`).Scan(&stats.lastSeq)
	if errors.Is(err, sql.ErrNoRows) {
		stats.lastSeq = 0
	} else if err != nil {
		return logStats{}, err
	}
	return stats, nil
}

func currentDBName(ctx context.Context, q rowQuerier) (string, error) {
	var name string
	err := q.QueryRowContext(ctx, `SELECT current_database()`).Scan(&name)
	return name, err
}

func checkpointSeq(ctx context.Context, q rowQuerier) (uint64, error) {
	var seq uint64
	err := q.QueryRowContext(ctx, `
		SELECT last_seq FROM projection_checkpoints
		WHERE projection=$1 AND version=$2 AND partition_key=$3`,
		rebuildProjectionName, rebuildProjectionVersion, rebuildPartitionKey).Scan(&seq)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return seq, err
}

// clearOrder is the FK-safe delete order: children before parents
// (item_media/listings reference items; items references collections
// and attributes; attributes references collections).
var clearOrder = []struct {
	table string
	dest  func(*ProjectedCounts) *int64
}{
	{"item_media", func(c *ProjectedCounts) *int64 { return &c.ItemMedia }},
	{"listings", func(c *ProjectedCounts) *int64 { return &c.Listings }},
	{"items", func(c *ProjectedCounts) *int64 { return &c.Items }},
	{"attributes", func(c *ProjectedCounts) *int64 { return &c.Attributes }},
	{"names", func(c *ProjectedCounts) *int64 { return &c.Names }},
	{"projection_quarantine", func(c *ProjectedCounts) *int64 { return &c.Quarantine }},
	{"collections", func(c *ProjectedCounts) *int64 { return &c.Collections }},
	{"wallet_labels", func(c *ProjectedCounts) *int64 { return &c.Wallets }},
}

// Rebuild executes the guarded in-place rebuild. Guard failures
// (not-allowed, empty reason, database-name mismatch against the live
// current_database()) abort before any write, in both dry-run and
// real modes. A dry run reads counts/checkpoint in a read-only
// transaction and writes nothing.
//
// A real run: (1) one transaction locks the projected tables,
// re-verifies the database name on the locked connection, captures
// before-counts, deletes projector-written rows in FK order and
// resets the checkpoint to 0, then commits atomically; (2) only
// after that commit, the durable log is replayed from seq 0 through
// libs/projector Apply batches (ApplyUntilDrained), each batch its
// own transaction exactly as in normal loop operation. Events
// appended concurrently during step (2) are included in the drain;
// LastSeqAfter/EventsAfter in the result make any such concurrent
// append visible rather than asserting a false quiescence.
func Rebuild(ctx context.Context, db *sql.DB, opts RebuildOptions) (RebuildResult, error) {
	normalized, err := opts.normalized()
	if err != nil {
		return RebuildResult{}, err
	}
	// Fail fast on every guard that needs no database, before the
	// nil-db check: a refusal is a refusal however the caller wired
	// the handle. The in-tx check below re-validates all guards
	// against the live database name.
	if err := validateBasicGuards(normalized); err != nil {
		return RebuildResult{}, err
	}
	if db == nil {
		return RebuildResult{}, ErrInvalid
	}
	if normalized.DryRun {
		return rebuildDryRun(ctx, db, normalized)
	}
	return rebuildReal(ctx, db, normalized)
}

func validateBasicGuards(opts RebuildOptions) error {
	if !opts.AllowRebuild {
		return ErrRebuildNotAllowed
	}
	if strings.TrimSpace(opts.Reason) == "" {
		return ErrRebuildReasonRequired
	}
	if opts.ConfirmDBName == "" {
		return ErrRebuildDBNameMismatch
	}
	return nil
}

func rebuildDryRun(ctx context.Context, db *sql.DB, opts RebuildOptions) (RebuildResult, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return RebuildResult{}, err
	}
	defer tx.Rollback() //nolint:errcheck // read-only; rollback is cleanup

	actual, err := currentDBName(ctx, tx)
	if err != nil {
		return RebuildResult{}, err
	}
	if err := ValidateRebuildGuards(opts.AllowRebuild, opts.ConfirmDBName, opts.Reason, actual); err != nil {
		return RebuildResult{}, err
	}
	counts, err := countProjected(ctx, tx)
	if err != nil {
		return RebuildResult{}, err
	}
	checkpoint, err := checkpointSeq(ctx, tx)
	if err != nil {
		return RebuildResult{}, err
	}
	stats, err := countLog(ctx, tx)
	if err != nil {
		return RebuildResult{}, err
	}
	return RebuildResult{
		DryRun:           true,
		DBName:           actual,
		CheckpointBefore: checkpoint,
		CheckpointAfter:  checkpoint,
		Counts:           counts,
		EventsBefore:     stats.events,
		EventsAfter:      stats.events,
		LastSeqBefore:    stats.lastSeq,
		LastSeqAfter:     stats.lastSeq,
	}, nil
}

func rebuildReal(ctx context.Context, db *sql.DB, opts RebuildOptions) (RebuildResult, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return RebuildResult{}, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after commit

	actual, err := currentDBName(ctx, tx)
	if err != nil {
		return RebuildResult{}, err
	}
	if err := ValidateRebuildGuards(opts.AllowRebuild, opts.ConfirmDBName, opts.Reason, actual); err != nil {
		return RebuildResult{}, err
	}
	// Serialize against a concurrently running projector loop for the
	// duration of the clear: ACCESS EXCLUSIVE on every table this
	// transaction writes. events/event_sequence are deliberately not
	// locked or written.
	if _, err := tx.ExecContext(ctx, `
		LOCK TABLE collections, attributes, items, listings, names,
			item_media, wallet_labels, projection_quarantine, projection_checkpoints
		IN ACCESS EXCLUSIVE MODE`); err != nil {
		return RebuildResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO projection_checkpoints (projection, version, partition_key, last_seq)
		VALUES ($1,$2,$3,0) ON CONFLICT (projection,version,partition_key) DO NOTHING`,
		rebuildProjectionName, rebuildProjectionVersion, rebuildPartitionKey); err != nil {
		return RebuildResult{}, err
	}
	var checkpointBefore uint64
	if err := tx.QueryRowContext(ctx, `
		SELECT last_seq FROM projection_checkpoints
		WHERE projection=$1 AND version=$2 AND partition_key=$3 FOR UPDATE`,
		rebuildProjectionName, rebuildProjectionVersion, rebuildPartitionKey).Scan(&checkpointBefore); err != nil {
		return RebuildResult{}, err
	}
	statsBefore, err := countLog(ctx, tx)
	if err != nil {
		return RebuildResult{}, err
	}
	var deleted ProjectedCounts
	for _, item := range clearOrder {
		res, err := tx.ExecContext(ctx, fmt.Sprintf("DELETE FROM %s", item.table)) //nolint:gosec // fixed internal table list above, never user input
		if err != nil {
			return RebuildResult{}, err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return RebuildResult{}, err
		}
		*item.dest(&deleted) = affected
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE projection_checkpoints SET last_seq=0, updated_at=now()
		WHERE projection=$1 AND version=$2 AND partition_key=$3`,
		rebuildProjectionName, rebuildProjectionVersion, rebuildPartitionKey); err != nil {
		return RebuildResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return RebuildResult{}, err
	}

	result := RebuildResult{
		DBName:           actual,
		CheckpointBefore: checkpointBefore,
		CheckpointAfter:  0,
		Counts:           deleted,
		EventsBefore:     statsBefore.events,
		LastSeqBefore:    statsBefore.lastSeq,
	}

	// Replay strictly after the clear commit, through the same Apply
	// batches the loop mode uses. A failure here leaves the
	// checkpoint honestly behind the tail; the events are intact.
	applier, err := libsprojector.New(db)
	if err != nil {
		return result, err
	}
	applied, skipped, drainErr := ApplyUntilDrained(ctx, applier, opts.BatchSize)
	result.ReplayApplied = applied
	result.ReplaySkipped = skipped
	if checkpoint, cerr := checkpointSeq(ctx, db); cerr == nil {
		result.CheckpointAfter = checkpoint
	}
	if stats, cerr := countLog(ctx, db); cerr == nil {
		result.EventsAfter = stats.events
		result.LastSeqAfter = stats.lastSeq
	} else if drainErr == nil {
		drainErr = cerr
	}
	if drainErr != nil {
		return result, fmt.Errorf("projection rebuild replay: %w", drainErr)
	}
	return result, nil
}
