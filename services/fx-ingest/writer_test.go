package fxingest

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

func TestDSNFromEnvFailLoudAndNoLeak(t *testing.T) {
	if _, err := DSNFromEnv(func(string) string { return "" }); !errors.Is(err, ErrDatabaseConfig) {
		t.Fatalf("empty DSN err = %v, want ErrDatabaseConfig", err)
	}
	if _, err := DSNFromEnv(func(string) string { return "   " }); !errors.Is(err, ErrDatabaseConfig) {
		t.Fatalf("blank DSN err = %v, want ErrDatabaseConfig", err)
	}
	dsn, err := DSNFromEnv(func(name string) string {
		if name != EnvDatabaseURL {
			t.Fatalf("lookup = %q, want %q", name, EnvDatabaseURL)
		}
		return "postgres://example/db"
	})
	if err != nil || dsn != "postgres://example/db" {
		t.Fatalf("dsn=%q err=%v", dsn, err)
	}
}

func TestOpenDBInvalidDSNFailsWithoutLeakingDSN(t *testing.T) {
	// Malformed bracketed host fails at parse/ping time with no network.
	dsn := "postgres://user:sekrit-password@[::1/db"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := OpenDB(ctx, dsn)
	if db != nil {
		t.Fatal("db returned for invalid DSN")
	}
	if !errors.Is(err, ErrDatabaseUnreachable) {
		t.Fatalf("err = %v, want ErrDatabaseUnreachable", err)
	}
	if strings.Contains(err.Error(), "sekrit-password") || strings.Contains(err.Error(), "::1") {
		t.Fatalf("error leaked DSN details: %v", err)
	}
	if _, err := OpenDB(ctx, ""); !errors.Is(err, ErrDatabaseConfig) {
		t.Fatalf("empty DSN err = %v, want ErrDatabaseConfig", err)
	}
	if _, err := NewWriter(nil); !errors.Is(err, ErrDatabaseConfig) {
		t.Fatalf("nil-db writer err = %v, want ErrDatabaseConfig", err)
	}
}

// TestInsertTicksAgainstTestDB runs only with LOCHIN_TEST_DATABASE_URL
// set (disposable DB, migrations 001-006 applied), following the repo
// pattern of libs/projector's fx test. It self-skips when fx_ticks is
// absent (pre-006 database). CI's postgres-integration job must list
// ./services/fx-ingest for this to run there — noted in the evidence
// doc as an integrating-lane CI change, since that list is shared.
func TestInsertTicksAgainstTestDB(t *testing.T) {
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
	var ticksTable bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('fx_ticks') IS NOT NULL`).Scan(&ticksTable); err != nil {
		t.Fatal(err)
	}
	if !ticksTable {
		t.Skip("fx_ticks absent (migration 006 not applied)")
	}

	writer, err := NewWriter(db)
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	cleanup := func() {
		_, _ = db.ExecContext(ctx, `DELETE FROM fx_ticks WHERE currency='GRAM' AND observed_at >= $1 AND observed_at < $2`,
			base, base.Add(time.Hour))
	}
	cleanup()
	defer cleanup()

	tick := func(at time.Time, rate, source string) Tick {
		return mustTick(t, "GRAM", rate, at, source)
	}
	batch := []Tick{
		tick(base, "1950000", "median:feed-a+feed-b"),
		tick(base.Add(time.Second), "1960000", "median:feed-a+feed-b"),
	}
	batch[0].USDExact = "1.950000123"
	res, err := writer.InsertTicks(ctx, batch)
	if err != nil {
		t.Fatal(err)
	}
	if res.Attempted != 2 || res.Written != 2 || res.Conflicts != 0 {
		t.Fatalf("first insert = %+v, want 2 written", res)
	}
	// Idempotent replay: same keys conflict and write nothing (this is
	// what makes -loop file replays and overlapping cycles safe).
	res, err = writer.InsertTicks(ctx, batch)
	if err != nil {
		t.Fatal(err)
	}
	if res.Written != 0 || res.Conflicts != 2 {
		t.Fatalf("replay insert = %+v, want 0 written / 2 conflicts", res)
	}
	// Read back exactly what was stored.
	var rate, source, exact string
	var at time.Time
	if err := db.QueryRowContext(ctx,
		`SELECT usd_micro_per_unit::text, observed_at, source, usd_exact FROM fx_ticks WHERE currency='GRAM' AND observed_at=$1`,
		base).Scan(&rate, &at, &source, &exact); err != nil {
		t.Fatal(err)
	}
	if rate != "1950000" || exact != batch[0].USDExact || source != "median:feed-a+feed-b" || !at.Equal(base) {
		t.Fatalf("stored row = rate %s at %v source %q", rate, at, source)
	}
	// An invalid tick fails the whole batch before anything writes.
	bad := batch[0]
	bad.UsdMicroPerMajorUnit = "0"
	if _, err := writer.InsertTicks(ctx, []Tick{tick(base.Add(2*time.Second), "2000000", "feed-a"), bad}); err == nil {
		t.Fatal("invalid tick batch accepted, want error")
	}
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM fx_ticks WHERE currency='GRAM' AND observed_at=$1`, base.Add(2*time.Second)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("batch was not atomic: %d rows at the valid tick's instant", n)
	}
}
