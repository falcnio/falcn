package snapshotstats

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/eventstore"
	"github.com/lochin-app/lochin/libs/normalize"
	"github.com/lochin-app/lochin/libs/projector"
	"github.com/lochin-app/lochin/libs/sources"
)

// Runs only with LOCHIN_TEST_DATABASE_URL set (migrations 001-004 applied).
func TestComputeSnapshot(t *testing.T) {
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
	now := time.Now().UTC().Truncate(time.Second)
	observed := now.Add(-time.Minute)
	title := "Snap Bloom"
	issued10, total100 := uint32(10), uint32(100)
	collection := sources.Collection{GiftID: "5000000000000000007", Title: &title, Issued: &issued10, Total: &total100}
	appendEvent := func(e events.Event, err error) {
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.Append(ctx, e, now); err != nil {
			t.Fatal(err)
		}
	}
	appendEvent(normalize.CollectionAdded(collection, observed, now))
	permille15, backdrop77 := uint16(15), uint32(77)
	gift := sources.Gift{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: collection.GiftID, Slug: "SnapBloom-1", Num: 1,
		Attributes: sources.Attributes{
			Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: &permille15}, DocumentID: "6000000000000000001"},
			Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000002"},
			Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: &backdrop77, Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
		},
	}
	appendEvent(normalize.ItemMinted(gift, events.OriginUpgrade, now))
	listing := sources.Listing{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: collection.GiftID, Slug: "SnapBloom-1", Num: 1,
		Market: "telegram", Currency: "STARS", PriceNative: "140000",
		ListedAt: observed.Add(-time.Hour), PriceChangedAt: observed.Add(-time.Minute),
	}
	appendEvent(normalize.ListingCreated(listing, now))
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	snap, err := Compute(ctx, db, now)
	if err != nil {
		t.Fatal(err)
	}
	if snap.SeqCut < 3 {
		t.Fatalf("seq_cut=%d", snap.SeqCut)
	}
	var found *CollectionStats
	for i := range snap.Collections {
		if snap.Collections[i].GiftID == "5000000000000000007" {
			found = &snap.Collections[i]
		}
	}
	if found == nil {
		t.Fatalf("seeded collection missing: %+v", snap.Collections)
	}
	c := *found
	if c.ItemsKnown != 1 || c.ListedCount != 1 ||
		len(c.Floors) != 1 || c.Floors[0].PriceNative != "140000" || c.Floors[0].Currency != "STARS" {
		t.Fatalf("collection=%+v", c)
	}
	if snap.Totals.ItemsKnown < 1 || snap.Totals.ListedCount < 1 {
		t.Fatalf("totals=%+v", snap.Totals)
	}
}
