package typesenseindexer

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

// TestDBRowSourceFetchAgainstTestDB runs only with
// LOCHIN_TEST_DATABASE_URL set (disposable DB, migrations applied), the
// same gate as the gateway DB tests. Without it the test skips -- no live
// Postgres is contacted in the default suite.
func TestDBRowSourceFetchAgainstTestDB(t *testing.T) {
	dsn := os.Getenv("LOCHIN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("LOCHIN_TEST_DATABASE_URL not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	source, err := NewDBRowSource(db)
	if err != nil {
		t.Fatal(err)
	}
	rows, next, err := source.Fetch(ctx, Cursor{}, 5)
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	for _, row := range rows {
		if row.GiftID <= 0 || row.Slug == "" {
			t.Fatalf("implausible row from projection: %+v", row)
		}
		if !next.Valid || next.GiftID < 0 {
			t.Fatalf("next cursor after rows = %+v", next)
		}
		// Every fetched row must at least classify (map or counted skip);
		// a DB-sourced price_native is NUMERIC(38,0) text by construction.
		if _, err := MapDocument(row); err != nil {
			if _, ok := IsSkipError(err); !ok {
				t.Fatalf("MapDocument(%+v) = %v, want mapped or typed skip", row, err)
			}
		}
	}
}
