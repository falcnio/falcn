package scheduler

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/lochin-app/lochin/libs/completeness"
	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/eventstore"
	"github.com/lochin-app/lochin/libs/normalize"
	"github.com/lochin-app/lochin/libs/projector"
	"github.com/lochin-app/lochin/libs/sources"
)

// TestPostgresSnapshotAndSinkRoundTrip runs only with
// LOCHIN_TEST_DATABASE_URL set (disposable DB, migrations applied),
// following the gateway coverage_db_test pattern. Like the other
// DB-gated tests it expects a freshly migrated disposable database per
// run (the CI job drops/creates before each package): the sink events
// appended here project into the previous-listing set, so a second run
// against the same database would see its own first-run effects. Fixed
// timestamps keep event ids deterministic within a run. Locally (no
// env) it skips honestly.
func TestPostgresSnapshotAndSinkRoundTrip(t *testing.T) {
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

	now := time.Date(2026, 12, 12, 2, 0, 0, 0, time.UTC)
	observed := now.Add(-time.Hour)
	const giftID = "5000000000000000099"
	const unknownGiftID = "5000000000000000100"
	title := "Scheduler DB Bloom"
	issued4, total100 := uint32(4), uint32(100)

	appendEvent := func(e events.Event) events.Event {
		stored, _, err := store.Append(ctx, e, now)
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	mustEvent := func(e events.Event, err error) events.Event {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return e
	}

	collection := sources.Collection{GiftID: giftID, Title: &title, Issued: nil, Total: nil}
	appendEvent(mustEvent(normalize.CollectionAdded(collection, observed, now)))
	supplied := collection
	supplied.Issued, supplied.Total = &issued4, &total100
	appendEvent(mustEvent(normalize.SupplyChanged(collection, supplied, observed, now)))

	unknownTitle := "Scheduler Unknown Bloom"
	unknown := sources.Collection{GiftID: unknownGiftID, Title: &unknownTitle}
	appendEvent(mustEvent(normalize.CollectionAdded(unknown, observed, now)))

	permille, tier := uint16(15), uint32(77)
	mintedGift := func(num uint32) sources.Gift {
		return sources.Gift{
			Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
			GiftID: giftID, Slug: fmt.Sprintf("SchedulerDBBloom-%d", num), Num: num,
			Attributes: sources.Attributes{
				Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: &permille}, DocumentID: "6000000000000000091"},
				Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000092"},
				Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: &tier, Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
			},
		}
	}
	for _, num := range []uint32{1, 2, 4} {
		appendEvent(mustEvent(normalize.ItemMinted(mintedGift(num), events.OriginUpgrade, now)))
	}

	listing1 := sources.Listing{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: now.Add(-time.Hour)},
		GiftID: giftID, Slug: "SchedulerDBBloom-1", Num: 1,
		Market: "telegram", Currency: "STARS", PriceNative: "100",
		ListedAt: now.Add(-24 * time.Hour), PriceChangedAt: now.Add(-2 * time.Hour),
	}
	appendEvent(mustEvent(normalize.ListingCreated(listing1, now)))
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}

	loader, err := NewPostgresSnapshotSource(db, DBSnapshotConfig{})
	if err != nil {
		t.Fatal(err)
	}
	snap, err := loader.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var main, unknownCol *completeness.Collection
	cols := snap.Collections
	for i := range cols {
		switch cols[i].GiftID {
		case giftID:
			main = &cols[i]
		case unknownGiftID:
			unknownCol = &cols[i]
		}
	}
	if main == nil || unknownCol == nil {
		t.Fatalf("seeded collections missing from snapshot: %+v", cols)
	}
	if main.SlugPrefix == nil || *main.SlugPrefix != "SchedulerDBBloom" {
		t.Fatalf("slug prefix = %v, want observed SchedulerDBBloom", main.SlugPrefix)
	}
	if main.Issued == nil || *main.Issued != 4 {
		t.Fatalf("issued = %v, want 4", main.Issued)
	}
	if main.PreviousIssued != nil {
		t.Fatal("previous issued invented from projected state")
	}
	if !reflect.DeepEqual(main.KnownNums, []uint32{1, 2, 4}) {
		t.Fatalf("known nums = %v, want [1 2 4] (in-supply intervals 1-2,4)", main.KnownNums)
	}
	if unknownCol.Issued != nil || len(unknownCol.KnownNums) != 0 || unknownCol.SlugPrefix != nil {
		t.Fatalf("null denominator fabricated: %+v", unknownCol)
	}
	prev := snap.PreviousTelegram[giftID]
	if len(prev) != 1 || prev[0].Slug != "SchedulerDBBloom-1" || prev[0].PriceNative != "100" ||
		prev[0].Meta.Source != "telegram" || prev[0].Market != "telegram" {
		t.Fatalf("previous telegram = %+v", prev)
	}
	if info := loader.LastInfo(); info.CheckpointSeq == 0 || info.Collections < 2 ||
		info.KnownNums < 3 || info.PreviousTelegram < 1 {
		t.Fatalf("last info = %+v", info)
	}
	// Planner semantics over the loaded pair: gap {3} is P2 backfill with
	// the observed-prefix slug; the null-denominator collection skips.
	plan, err := completeness.Compute(now, []completeness.Collection{*main, *unknownCol}, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Gaps != 1 || len(plan.Work) != 1 || plan.Work[0].Num != 3 ||
		plan.Work[0].Priority != completeness.PriorityBackfill ||
		plan.Work[0].Slug == nil || *plan.Work[0].Slug != "SchedulerDBBloom-3" {
		t.Fatalf("plan = %+v", plan)
	}
	if len(plan.Skipped) != 1 || plan.Skipped[0].GiftID != unknownGiftID ||
		plan.Skipped[0].Reason != "denominator_unavailable" {
		t.Fatalf("skipped = %+v", plan.Skipped)
	}

	// Sink round-trip: valid created, typed-invalid, exact redelivery,
	// then a valid price change — the invalid event must not abort the
	// events after it, and must be counted by type/kind.
	sink, err := NewDBEventSink(store, DBSinkConfig{BatchSize: 2, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	listing2 := listing1
	listing2.Meta.ObservedAt = now.Add(-30 * time.Minute)
	listing2.Slug, listing2.Num, listing2.PriceNative = "SchedulerDBBloom-2", 2, "200"
	created2, err := normalize.ListingCreated(listing2, now)
	if err != nil {
		t.Fatal(err)
	}
	updated1 := listing1
	updated1.Meta.ObservedAt = now.Add(-30 * time.Minute)
	updated1.PriceNative, updated1.PriceChangedAt = "150", now.Add(-time.Hour)
	oldPrice := "100"
	changed1, err := normalize.ListingPriceChanged(updated1, &oldPrice, now)
	if err != nil {
		t.Fatal(err)
	}
	invalidID, err := events.ID("telegram", "scheduler-db-invalid-typed")
	if err != nil {
		t.Fatal(err)
	}
	invalid := events.Event{
		Envelope: events.Envelope{
			EventID: invalidID, EventType: "listing.created", AssetType: events.Gift,
			EventTime: observed, IngestedAt: observed, Source: "telegram",
			Finality: events.Final, SchemaVersion: 1,
		},
		Payload: json.RawMessage(`{"gift_id":"5000000000000000099","unexpected_field":1}`),
	}
	result, err := sink.EmitBatch(ctx, []events.Event{created2, invalid, created2, changed1})
	if err != nil {
		t.Fatal(err)
	}
	if result.Emitted != 3 || result.Deduped != 1 || result.Rejected != 1 {
		t.Fatalf("batch = %+v, want emitted=3 deduped=1 rejected=1", result)
	}
	if len(result.Errors) != 1 || result.Errors[0].EventType != "listing.created" ||
		result.Errors[0].Kind != "invalid_payload" || result.Errors[0].Count != 1 {
		t.Fatalf("batch errors = %+v", result.Errors)
	}
	for _, id := range []string{created2.EventID, changed1.EventID} {
		stored, ok, err := store.Lookup(ctx, id)
		if err != nil || !ok || stored.Seq == 0 {
			t.Fatalf("lookup %s: ok=%v stored seq=%d err=%v", id, ok, stored.Seq, err)
		}
	}
	if _, ok, err := store.Lookup(ctx, invalidID); err != nil || ok {
		t.Fatalf("invalid event persisted: ok=%v err=%v", ok, err)
	}
}
