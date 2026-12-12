// Package migrate applies the numbered SQL migrations in ops/postgres
// (NNN_name.sql) to a PostgreSQL database in order, idempotently.
//
// The runner records a SHA-256 checksum per applied migration in
// schema_migrations.checksum (a nullable column this runner adds if
// missing; databases migrated by hand with psql before the runner existed
// have NULL checksums and are adopted on first runner contact -- see Plan).
// A recorded checksum that no longer matches the file on disk is drift:
// Apply refuses to run at all rather than applying some files and not
// others. The runner never drops databases or tables and never resets
// volumes; it only applies forward migrations and updates its own
// bookkeeping column. Dropping a disposable test database is the caller's
// explicit job (see ops/check-foundation.sh).
//
// Checksums are computed over LF-normalized file bytes so a migration
// applied from a Linux CI checkout (LF) verifies identically from a
// Windows checkout with core.autocrlf=true (CRLF). Execution uses the
// file bytes as-is; PostgreSQL accepts either line ending.
package migrate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	// ErrChecksumDrift marks an applied migration whose recorded checksum
	// no longer matches the file on disk.
	ErrChecksumDrift = errors.New("migration checksum drift")
	// ErrUnknownApplied marks a schema_migrations row with no matching
	// migration file in the directory (database ahead of the checkout).
	ErrUnknownApplied = errors.New("applied migration has no file")
	ErrInvalid        = errors.New("invalid migration set or database")
)

// Migration is one numbered .sql file ready to apply.
type Migration struct {
	Number   int
	Version  string // file name without .sql, e.g. "003_events"
	Path     string
	Checksum string // sha256 hex of LF-normalized bytes
	SQL      []byte
}

var migrationName = regexp.MustCompile(`^([0-9]{3})_[a-z0-9_]+\.sql$`)

// Discover reads dir, validates the NNN_name.sql naming contract, checks
// for duplicate numbers, reads file contents, and returns migrations
// sorted by number. Non-.sql files are ignored; a .sql file that does not
// match the pattern is an error rather than a silent skip.
func Discover(dir string) ([]Migration, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("%w: read migration directory: %w", ErrInvalid, err)
	}
	var migrations []Migration
	byNumber := map[int]string{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		match := migrationName.FindStringSubmatch(entry.Name())
		if match == nil {
			return nil, fmt.Errorf("%w: migration file %q does not match NNN_name.sql", ErrInvalid, entry.Name())
		}
		number, err := strconv.Atoi(match[1])
		if err != nil {
			return nil, fmt.Errorf("%w: migration file %q: %w", ErrInvalid, entry.Name(), err)
		}
		if prior, duplicate := byNumber[number]; duplicate {
			return nil, fmt.Errorf("%w: duplicate migration number %03d (%s and %s)", ErrInvalid, number, prior, entry.Name())
		}
		byNumber[number] = entry.Name()
		path := filepath.Join(dir, entry.Name())
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("%w: read %s: %w", ErrInvalid, path, err)
		}
		if len(bytes.TrimSpace(content)) == 0 {
			return nil, fmt.Errorf("%w: migration file %q is empty", ErrInvalid, entry.Name())
		}
		version := strings.TrimSuffix(entry.Name(), ".sql")
		migrations = append(migrations, Migration{
			Number: number, Version: version, Path: path,
			Checksum: ChecksumBytes(content), SQL: content,
		})
	}
	if len(migrations) == 0 {
		return nil, fmt.Errorf("%w: no NNN_name.sql migrations in %s", ErrInvalid, dir)
	}
	sort.Slice(migrations, func(i, j int) bool {
		if migrations[i].Number != migrations[j].Number {
			return migrations[i].Number < migrations[j].Number
		}
		return migrations[i].Version < migrations[j].Version
	})
	return migrations, nil
}

// ChecksumBytes returns the sha256 hex digest of b with CRLF and lone CR
// line endings normalized to LF (see package documentation).
func ChecksumBytes(b []byte) string {
	normalized := bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	normalized = bytes.ReplaceAll(normalized, []byte("\r"), []byte("\n"))
	digest := sha256.Sum256(normalized)
	return hex.EncodeToString(digest[:])
}

// Action is what Apply will do for one migration.
type Action int

const (
	ActionApply Action = iota // not recorded: execute the file
	ActionSkip                // recorded with matching checksum: do nothing
	ActionAdopt               // recorded by psql with no checksum: backfill checksum only
)

func (a Action) String() string {
	switch a {
	case ActionApply:
		return "apply"
	case ActionSkip:
		return "skip"
	case ActionAdopt:
		return "adopt"
	}
	return "unknown"
}

// PlannedMigration pairs a migration with its planned Action.
type PlannedMigration struct {
	Migration Migration
	Action    Action
}

// Plan decides, purely, what Apply should do per migration. applied maps
// schema_migrations.version to its recorded checksum: present with a nil
// (or empty) value means a legacy row applied before checksums existed;
// absent means not applied. Plan is all-or-nothing: on checksum drift or
// an applied version with no file it returns an error and no plan, so a
// refused run applies nothing at all.
func Plan(migrations []Migration, applied map[string]*string) ([]PlannedMigration, error) {
	ordered := append([]Migration(nil), migrations...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Number < ordered[j].Number })
	known := make(map[string]bool, len(ordered))
	plan := make([]PlannedMigration, 0, len(ordered))
	for _, migration := range ordered {
		known[migration.Version] = true
		recorded, ok := applied[migration.Version]
		switch {
		case !ok:
			plan = append(plan, PlannedMigration{Migration: migration, Action: ActionApply})
		case recorded == nil || *recorded == "":
			plan = append(plan, PlannedMigration{Migration: migration, Action: ActionAdopt})
		case *recorded != migration.Checksum:
			return nil, fmt.Errorf("%w: %s recorded %s, file %s; restore the applied file or add a new forward migration",
				ErrChecksumDrift, migration.Version, *recorded, migration.Checksum)
		default:
			plan = append(plan, PlannedMigration{Migration: migration, Action: ActionSkip})
		}
	}
	for version := range applied {
		if !known[version] {
			return nil, fmt.Errorf("%w: %s (database is ahead of this checkout)", ErrUnknownApplied, version)
		}
	}
	return plan, nil
}

// ApplyDir discovers migrations in dir and applies them to db.
func ApplyDir(ctx context.Context, db *sql.DB, dir string) ([]PlannedMigration, error) {
	migrations, err := Discover(dir)
	if err != nil {
		return nil, err
	}
	return Apply(ctx, db, migrations)
}

// Apply runs the plan for migrations against db under an advisory lock,
// so concurrent runners serialize instead of racing the same file. Each
// file is executed verbatim (migrations carry their own BEGIN/COMMIT, as
// when applied with psql) with a no-argument Exec, which lib/pq sends via
// the simple query protocol that permits multiple statements. After a
// file succeeds, its checksum is recorded in schema_migrations (the
// migration's own INSERT provides the version row; files that omit it get
// one from the runner).
func Apply(ctx context.Context, db *sql.DB, migrations []Migration) ([]PlannedMigration, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: database is required", ErrInvalid)
	}
	if len(migrations) == 0 {
		return nil, fmt.Errorf("%w: no migrations to apply", ErrInvalid)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock(hashtext('lochin.schema_migrations'))`); err != nil {
		return nil, fmt.Errorf("lock migrations: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(ctx, `SELECT pg_advisory_unlock(hashtext('lochin.schema_migrations'))`)
	}()

	applied, err := loadApplied(ctx, conn)
	if err != nil {
		return nil, err
	}
	plan, err := Plan(migrations, applied)
	if err != nil {
		return nil, err
	}
	for _, planned := range plan {
		switch planned.Action {
		case ActionSkip:
			continue
		case ActionAdopt:
			if err := recordChecksum(ctx, conn, planned.Migration); err != nil {
				return nil, err
			}
		case ActionApply:
			if _, err := conn.ExecContext(ctx, string(planned.Migration.SQL)); err != nil {
				// Best effort: a failed file may leave its BEGIN open on
				// this connection; roll back so the advisory unlock and
				// connection close see a clean session.
				_, _ = conn.ExecContext(ctx, `ROLLBACK`)
				return nil, fmt.Errorf("apply %s: %w", planned.Migration.Version, err)
			}
			if err := recordChecksum(ctx, conn, planned.Migration); err != nil {
				return nil, err
			}
		}
	}
	return plan, nil
}

type connLike interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func loadApplied(ctx context.Context, conn connLike) (map[string]*string, error) {
	var exists bool
	if err := conn.QueryRowContext(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check schema_migrations: %w", err)
	}
	applied := map[string]*string{}
	if !exists {
		return applied, nil
	}
	if err := ensureChecksumColumn(ctx, conn); err != nil {
		return nil, err
	}
	rows, err := conn.QueryContext(ctx, `SELECT version, checksum FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("read schema_migrations: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var version string
		var checksum sql.NullString
		if err := rows.Scan(&version, &checksum); err != nil {
			return nil, err
		}
		if checksum.Valid && checksum.String != "" {
			value := checksum.String
			applied[version] = &value
		} else {
			applied[version] = nil
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return applied, nil
}

func ensureChecksumColumn(ctx context.Context, conn connLike) error {
	// ADD COLUMN IF NOT EXISTS keeps this a no-op after the first runner
	// contact; the column is nullable so legacy rows stay valid.
	if _, err := conn.ExecContext(ctx, `ALTER TABLE schema_migrations ADD COLUMN IF NOT EXISTS checksum TEXT`); err != nil {
		return fmt.Errorf("add schema_migrations.checksum: %w", err)
	}
	return nil
}

func recordChecksum(ctx context.Context, conn connLike, migration Migration) error {
	if err := ensureChecksumColumn(ctx, conn); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, `
		INSERT INTO schema_migrations (version, checksum) VALUES ($1, $2)
		ON CONFLICT (version) DO UPDATE SET checksum = EXCLUDED.checksum
		WHERE schema_migrations.checksum IS NULL`, migration.Version, migration.Checksum); err != nil {
		return fmt.Errorf("record %s: %w", migration.Version, err)
	}
	var recorded sql.NullString
	if err := conn.QueryRowContext(ctx, `SELECT checksum FROM schema_migrations WHERE version=$1`, migration.Version).Scan(&recorded); err != nil {
		return fmt.Errorf("verify %s recorded: %w", migration.Version, err)
	}
	if !recorded.Valid || recorded.String != migration.Checksum {
		return fmt.Errorf("%w: %s recorded %q after apply, want %s", ErrChecksumDrift, migration.Version, recorded.String, migration.Checksum)
	}
	return nil
}
