package gateway

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/eventstore"
	"github.com/lochin-app/lochin/libs/normalize"
	"github.com/lochin-app/lochin/libs/projector"
	"github.com/lochin-app/lochin/libs/sources"
)

// Runs only with LOCHIN_TEST_DATABASE_URL set (disposable DB, migrations
// 001-004 applied).
func TestDBItemSourceReadsProjectedState(t *testing.T) {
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
	source, err := NewDBItemSource(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	observed := now.Add(-time.Minute)
	title := "Items Bloom"
	issued10, total100 := uint32(10), uint32(100)
	collection := sources.Collection{GiftID: "5000000000000000003", Title: &title, Issued: &issued10, Total: &total100}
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
		GiftID: collection.GiftID, Slug: "ItemsBloom-1", Num: 1,
		Attributes: sources.Attributes{
			Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: &permille15}, DocumentID: "6000000000000000001"},
			Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000002"},
			Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: &backdrop77, Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
		},
	}
	appendEvent(normalize.ItemMinted(gift, events.OriginUpgrade, now))
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"gift-5000000000000000003", "5000000000000000003", "ItemsBloom"} {
		c, err := source.Collection(ctx, id)
		if err != nil || c.GiftID != collection.GiftID {
			t.Fatalf("collection by %q: %+v err=%v", id, c, err)
		}
	}
	if _, err := source.Collection(ctx, "nope"); err == nil {
		t.Fatal("unknown collection accepted")
	}
	item, err := source.Item(ctx, "ItemsBloom-1")
	if err != nil {
		t.Fatal(err)
	}
	if item.Collection.SlugPrefix == nil || *item.Collection.SlugPrefix != "ItemsBloom" ||
		item.Attributes.Model.Name != "Alpha" || item.Attributes.Backdrop.Colors["center"] != "#2c2c2c" ||
		item.Owner.Kind != "hidden" || item.State != "in_telegram" {
		t.Fatalf("item=%+v", item)
	}
	if _, err := source.Item(ctx, "itemsbloom-1"); err == nil {
		t.Fatal("case-insensitive slug accepted")
	}
	giftID := int64(5000000000000000003)
	page, err := source.Items(ctx, ItemQuery{CollectionGiftID: &giftID, Models: []string{"Alpha"}, Limit: 10})
	if err != nil || len(page.Items) != 1 || page.Items[0].Slug != "ItemsBloom-1" {
		t.Fatalf("items page=%+v err=%v", page, err)
	}
	page, err = source.Items(ctx, ItemQuery{Models: []string{"Nope"}, Limit: 10})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("non-matching model page=%+v err=%v", page, err)
	}
	collections, err := source.Collections(ctx, nil, 10)
	if err != nil || len(collections.Collections) != 1 {
		t.Fatalf("collections=%+v err=%v", collections, err)
	}
}
