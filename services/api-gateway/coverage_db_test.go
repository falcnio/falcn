package gateway

import (
	"context"
	"database/sql"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/coverage"
	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/eventstore"
	"github.com/lochin-app/lochin/libs/normalize"
	"github.com/lochin-app/lochin/libs/projector"
	"github.com/lochin-app/lochin/libs/sources"
)

// Runs only with LOCHIN_TEST_DATABASE_URL set (disposable DB, migrations
// 001-004 applied, projector checkpoint present after seeding).
func TestDBcoverageSourceReadsProjectedState(t *testing.T) {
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
	proj, err := projector.New(db)
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewDBcoverageSource(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := source.Ready(ctx); err == nil {
		t.Fatal("ready claimed before any projection checkpoint")
	}

	now := time.Now().UTC().Truncate(time.Second)
	observed := now.Add(-time.Minute)
	title := "Coverage Bloom"
	issued10, issued11, total100 := uint32(10), uint32(11), uint32(100)
	collection := sources.Collection{GiftID: "5000000000000000002", Title: &title, Issued: &issued10, Total: &total100}
	appendEvent := func(e events.Event) events.Event {
		stored, _, err := store.Append(ctx, e, now)
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	addedEvent, err := normalize.CollectionAdded(collection, observed, now)
	if err != nil {
		t.Fatal(err)
	}
	appendEvent(addedEvent)
	supplyNext := collection
	supplyNext.Issued = &issued11
	supplyEvent, err := normalize.SupplyChanged(collection, supplyNext, observed, now)
	if err != nil {
		t.Fatal(err)
	}
	appendEvent(supplyEvent)
	permille15, permilleTier := uint16(15), uint32(77)
	gift := sources.Gift{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: collection.GiftID, Slug: "CoverageBloom-1", Num: 1,
		Attributes: sources.Attributes{
			Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: &permille15}, DocumentID: "6000000000000000001"},
			Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000002"},
			Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: &permilleTier, Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
		},
	}
	mintedEvent, err := normalize.ItemMinted(gift, events.OriginUpgrade, now)
	if err != nil {
		t.Fatal(err)
	}
	minted := appendEvent(mintedEvent)
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if err := source.Ready(ctx); err != nil {
		t.Fatalf("not ready after projection: %v", err)
	}
	snap, err := source.Coverage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snap.IndexSeq != minted.Seq || snap.LagMS < 0 {
		t.Fatalf("snapshot seq=%d lag=%d, want seq=%d", snap.IndexSeq, snap.LagMS, minted.Seq)
	}
	if snap.Report.Totals.Issued == nil || *snap.Report.Totals.Issued != 11 ||
		snap.Report.Totals.Known == nil || *snap.Report.Totals.Known != 1 ||
		snap.Report.Totals.GapCount == nil || *snap.Report.Totals.GapCount != 10 {
		t.Fatalf("totals=%+v", snap.Report.Totals)
	}
	if len(snap.Report.Collections) != 1 || snap.Report.Collections[0].ID != "gift-5000000000000000002" {
		t.Fatalf("collections=%+v", snap.Report.Collections)
	}

	// Supply becoming unavailable nulls the denominator end to end.
	supplyUnknown := supplyNext
	supplyUnknown.Issued = nil
	unknownEvent, err := normalize.SupplyChanged(supplyNext, supplyUnknown, observed, now)
	if err != nil {
		t.Fatal(err)
	}
	appendEvent(unknownEvent)
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	snap, err = source.Coverage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Report.Totals.Issued != nil || snap.Report.Totals.Known != nil || snap.Report.Collections[0].Issued != nil {
		t.Fatalf("null denominator fabricated totals: %+v / %+v", snap.Report.Totals, snap.Report.Collections[0])
	}
}

func u32ptr(v uint32) *uint32 { return &v }
func u64ptr(v uint64) *uint64 { return &v }

// TestBuildCoverageReportMatchesLibCoverage proves the SQL-aggregate path
// (distinct in-supply counts) is equivalent to libs/coverage.Calculate fed
// the corresponding known-num sets, including null-denominator and zero
// denominator semantics. The lib side receives nums 1..known, whose
// distinct in-supply count equals the SQL count; issued==nil collections
// feed arbitrary nums because lib counts stay null regardless.
func TestBuildCoverageReportMatchesLibCoverage(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	numsUpTo := func(n uint64) []uint32 {
		out := make([]uint32, 0, n)
		for i := uint64(1); i <= n; i++ {
			out = append(out, uint32(i))
		}
		return out
	}
	cases := []struct {
		name string
		rows []coverageAggRow
		lib  []coverage.Collection
	}{
		{
			name: "complete multi collection",
			rows: []coverageAggRow{
				{reportID: "b", issued: u32ptr(3), known: u64ptr(2)},
				{reportID: "a", issued: u32ptr(1), known: u64ptr(1)},
			},
			lib: []coverage.Collection{
				{ID: "b", Issued: u32ptr(3), KnownNums: numsUpTo(2)},
				{ID: "a", Issued: u32ptr(1), KnownNums: numsUpTo(1)},
			},
		},
		{
			name: "null denominator nulls totals",
			rows: []coverageAggRow{
				{reportID: "known", issued: u32ptr(10), known: u64ptr(2)},
				{reportID: "unknown", issued: nil, known: nil},
			},
			lib: []coverage.Collection{
				{ID: "known", Issued: u32ptr(10), KnownNums: numsUpTo(2)},
				{ID: "unknown", Issued: nil, KnownNums: []uint32{1, 2, 3}},
			},
		},
		{
			name: "zero issued is complete with null ratio",
			rows: []coverageAggRow{{reportID: "z", issued: u32ptr(0), known: u64ptr(0)}},
			lib:  []coverage.Collection{{ID: "z", Issued: u32ptr(0)}},
		},
		{name: "empty universe", rows: nil, lib: nil},
		{
			name: "no known items",
			rows: []coverageAggRow{{reportID: "c", issued: u32ptr(5), known: u64ptr(0)}},
			lib:  []coverage.Collection{{ID: "c", Issued: u32ptr(5)}},
		},
	}
	for _, tc := range cases {
		got, err := buildCoverageReport(now, tc.rows)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		want, err := coverage.Calculate(now, tc.lib)
		if err != nil {
			t.Fatalf("%s lib: %v", tc.name, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s:\n got %+v\nwant %+v", tc.name, got, want)
		}
	}
	// Duplicate IDs error in both implementations.
	if _, err := buildCoverageReport(now, []coverageAggRow{{reportID: "dup"}, {reportID: "dup"}}); err == nil {
		t.Fatal("duplicate collection id accepted by SQL-aggregate path")
	}
	// Known exceeding issued cannot come from the SQL filter; reject
	// defensively instead of underflowing the gap.
	if _, err := buildCoverageReport(now, []coverageAggRow{{reportID: "c", issued: u32ptr(1), known: u64ptr(2)}}); err == nil {
		t.Fatal("known > issued accepted")
	}
	if _, err := buildCoverageReport(time.Time{}, nil); err == nil {
		t.Fatal("zero watermark accepted")
	}
}
