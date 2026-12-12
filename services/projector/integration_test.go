package projectorrunner

import (
	"context"
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq"

	"github.com/lochin-app/lochin/libs/eventstore"
	libsprojector "github.com/lochin-app/lochin/libs/projector"
)

// TestReplayRecordedFixturesAgainstTestDB is the database-backed proof
// for CI (Phase 1 Lane 4's Postgres job). It runs only with
// LOCHIN_TEST_DATABASE_URL set, against a disposable database with the
// applied migrations (001-004 today; additive migrations such as 005 do
// not change this chain). It replays the real recorded Telegram and
// Toncenter bundles end to end (normalize -> Append -> Apply) and then
// replays again to prove idempotent deduplication. The runner loop
// shares the same Apply surface; ApplyUntilDrained inside Replay is its
// drain path.
//
// Requires a fresh disposable database: event counts below assume an
// empty events table, the same assumption as libs/projector's
// integration tests.
func TestReplayRecordedFixturesAgainstTestDB(t *testing.T) {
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
	store, err := eventstore.New(db)
	if err != nil {
		t.Fatal(err)
	}
	applier, err := libsprojector.New(db)
	if err != nil {
		t.Fatal(err)
	}
	paths := []string{"../../tests/recorded/telegram", "../../tests/recorded/toncenter"}

	summary, err := ReplayPaths(ctx, paths, ReplayOptions{}, store, applier)
	if err != nil {
		t.Fatalf("first replay: %v (summary %+v)", err, summary)
	}
	if summary.PlannedEvents != 153 || summary.EventsAppended != 153 || summary.EventsDeduped != 0 ||
		summary.ProjectorApplied != 153 || summary.ProjectorSkipped != 0 ||
		summary.TonBundles != 3 || summary.TonSkipped != 3 || summary.UnsupportedRecords != 1 {
		t.Fatalf("first replay summary=%+v", summary)
	}

	// The two recorded minted gifts (ChillFlame-151908, ChillFlame-337)
	// are projected, with exact case-sensitive slugs.
	var itemCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM items WHERE slug IN ('ChillFlame-151908','ChillFlame-337')`).Scan(&itemCount); err != nil {
		t.Fatal(err)
	}
	if itemCount != 2 {
		t.Fatalf("projected recorded items=%d, want 2", itemCount)
	}
	var collectionCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM collections WHERE gift_id > 0`).Scan(&collectionCount); err != nil {
		t.Fatal(err)
	}
	if collectionCount != 151 {
		t.Fatalf("projected collections=%d, want 151 recorded catalog rows", collectionCount)
	}

	// Re-run: every append deduplicates and the projector has no work.
	summary, err = ReplayPaths(ctx, paths, ReplayOptions{}, store, applier)
	if err != nil {
		t.Fatalf("second replay: %v (summary %+v)", err, summary)
	}
	if summary.EventsAppended != 0 || summary.EventsDeduped != 153 ||
		summary.ProjectorApplied != 0 || summary.ProjectorSkipped != 0 {
		t.Fatalf("second replay summary=%+v, want full dedupe and no projection", summary)
	}

	// The runner's peeker agrees the projection is caught up.
	peeker, err := NewDBPeeker(db)
	if err != nil {
		t.Fatal(err)
	}
	info, err := peeker.Peek(ctx, DefaultBatchSize)
	if err != nil {
		t.Fatal(err)
	}
	if info.Pending != 0 || info.Lag() != 0 {
		t.Fatalf("peek after replay=%+v, want pending=0 lag=0", info)
	}
}
