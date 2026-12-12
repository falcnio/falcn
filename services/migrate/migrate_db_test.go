package migrate

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "github.com/lib/pq"
)

// repoMigrationsDir walks up from the test working directory to the repo
// root (the directory holding ops/postgres/001_foundation.sql).
func repoMigrationsDir(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		candidate := filepath.Join(dir, "ops", "postgres")
		if _, err := os.Stat(filepath.Join(candidate, "001_foundation.sql")); err == nil {
			return candidate
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("ops/postgres not found above working directory")
		}
		dir = parent
	}
}

// Integration test: runs only with LOCHIN_TEST_DATABASE_URL pointing at a
// disposable database that already has migrations 001-005 applied (for
// example by this runner). It proves a second runner pass is a no-op. It
// refuses to apply pending migrations itself: a not-yet-migrated database
// is skipped, not mutated, beyond legacy checksum adoption bookkeeping.
func TestApplyIdempotentOnFullyMigratedDisposableDB(t *testing.T) {
	dsn := os.Getenv("LOCHIN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("LOCHIN_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	migrations, err := Discover(repoMigrationsDir(t))
	if err != nil {
		t.Fatal(err)
	}
	applied, err := loadApplied(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := Plan(migrations, applied)
	if err != nil {
		t.Fatal(err)
	}
	for _, planned := range plan {
		if planned.Action == ActionApply {
			t.Skipf("disposable DB not fully migrated (%s pending); apply with the migrate cmd first", planned.Migration.Version)
		}
	}
	if _, err := Apply(ctx, db, migrations); err != nil {
		t.Fatal(err)
	}
	plan, err = Apply(ctx, db, migrations)
	if err != nil {
		t.Fatal(err)
	}
	for _, planned := range plan {
		if planned.Action != ActionSkip {
			t.Fatalf("%s: second pass action=%s, want skip", planned.Migration.Version, planned.Action)
		}
	}
	applied, err = loadApplied(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	for _, migration := range migrations {
		recorded := applied[migration.Version]
		if recorded == nil || *recorded != migration.Checksum {
			t.Fatalf("%s: recorded checksum=%v, want %s", migration.Version, recorded, migration.Checksum)
		}
	}
}
