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
	if err != nil {
		t.Fatal(err)
	}
	var seeded *CollectionDetail
	for i := range collections.Collections {
		if collections.Collections[i].GiftID == collection.GiftID {
			seeded = &collections.Collections[i]
		}
	}
	if seeded == nil {
		t.Fatalf("seeded collection missing from %+v", collections)
	}
	if seeded.ListedCount != 0 || len(seeded.Floors) != 0 {
		t.Fatalf("pre-listing collection=%+v", seeded)
	}

	// Listing projection: created event → item listings, floors, filters.
	listing := sources.Listing{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: collection.GiftID, Slug: "ItemsBloom-1", Num: 1,
		Market: "telegram", Currency: "STARS", PriceNative: "140000",
		ListedAt: observed.Add(-time.Hour), PriceChangedAt: observed.Add(-time.Minute),
	}
	appendEvent(normalize.ListingCreated(listing, now))
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	item, err = source.Item(ctx, "ItemsBloom-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(item.Listings) != 1 || item.Listings[0].Market != "telegram" || item.Listings[0].Price.Decimal() != "140000" || string(item.Listings[0].Price.Currency()) != "STARS" {
		t.Fatalf("item listings=%+v", item.Listings)
	}
	if item.Collection.ListedCount != 1 || len(item.Collection.Floors) != 1 || item.Collection.Floors[0].Price.Decimal() != "140000" {
		t.Fatalf("nested collection listings=%+v", item.Collection)
	}
	if item.Media == nil || item.Media.Status != "hotlink" ||
		item.Media.PosterURL != "https://nft.fragment.com/gift/itemsbloom-1.webp" ||
		item.Media.LottieURL != "https://nft.fragment.com/gift/itemsbloom-1.lottie.json" {
		t.Fatalf("media=%+v", item.Media)
	}
	collectionDetail, err := source.Collection(ctx, "ItemsBloom")
	if err != nil {
		t.Fatal(err)
	}
	if collectionDetail.ListedCount != 1 || len(collectionDetail.Floors) != 1 || collectionDetail.Floors[0].Price.Decimal() != "140000" {
		t.Fatalf("collection floors=%+v", collectionDetail)
	}
	listedTrue := true
	page, err = source.Items(ctx, ItemQuery{CollectionGiftID: &giftID, Listed: &listedTrue, Limit: 10})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("listed=true page=%+v err=%v", page, err)
	}
	listedFalse := false
	page, err = source.Items(ctx, ItemQuery{CollectionGiftID: &giftID, Listed: &listedFalse, Limit: 10})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("listed=false page=%+v err=%v", page, err)
	}
	page, err = source.Items(ctx, ItemQuery{CollectionGiftID: &giftID, Listed: &listedTrue, MarketIDs: []int{4}, Limit: 10})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("market-filtered page=%+v err=%v", page, err)
	}

	// Search DSL: model + listed, price-sorted, disjunctive model facet.
	result, err := source.Search(ctx, SearchQuery{
		Where: &BoolNode{Op: "and", Nodes: []*BoolNode{
			{Op: "leaf", Leaf: &Leaf{Field: "model", Op: "in", Values: []string{"Alpha", "Bravo"}}},
			{Op: "leaf", Leaf: &Leaf{Field: "listed", Op: "eq", Values: []string{"true"}}},
			{Op: "leaf", Leaf: &Leaf{Field: "listing.price_native", Op: "gte", Values: []string{"100000"}}},
		}},
		Facets:    []FacetRequest{{Field: "model", Limit: 10}, {Field: "market", Limit: 10}},
		SortField: "price",
		Limit:     10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.Items) != 1 || result.Items[0].Slug != "ItemsBloom-1" {
		t.Fatalf("search result=%+v", result)
	}
	if len(result.Facets) != 2 || len(result.Facets[0].Values) != 1 || result.Facets[0].Values[0].Value != "Alpha" || result.Facets[0].Values[0].Count != 1 {
		t.Fatalf("model facet=%+v", result.Facets)
	}
	if len(result.Facets[0].Values[0].Floors) != 1 || result.Facets[0].Values[0].Floors[0].Price.Decimal() != "140000" {
		t.Fatalf("model facet floors=%+v", result.Facets[0].Values[0].Floors)
	}
	if len(result.Facets[1].Values) != 1 || result.Facets[1].Values[0].Value != "telegram" {
		t.Fatalf("market facet=%+v", result.Facets[1])
	}
	// Unknown collection in search is a 404 error, not an empty page.
	_, err = source.Search(ctx, SearchQuery{Where: &BoolNode{Op: "leaf", Leaf: &Leaf{Field: "collection", Op: "eq", Values: []string{"nope"}}}, Limit: 10})
	if err == nil {
		t.Fatal("unknown collection search accepted")
	}

	// Collection attributes with counts/floors, batchGet, and history.
	attrs, err := source.CollectionAttributes(ctx, "ItemsBloom", "model")
	if err != nil {
		t.Fatal(err)
	}
	if len(attrs.Attributes) != 1 || attrs.Attributes[0].Name != "Alpha" || attrs.Attributes[0].ItemCount != 1 ||
		attrs.Attributes[0].ListedCount != 1 || len(attrs.Attributes[0].Floors) != 1 ||
		attrs.Attributes[0].Floors[0].Price.Decimal() != "140000" {
		t.Fatalf("attributes=%+v", attrs)
	}
	batch, err := source.BatchGet(ctx, []string{"ItemsBloom-1", "Nope-9"})
	if err != nil || batch.Found != 1 || len(batch.Entries) != 2 || batch.Entries[0].Item == nil || batch.Entries[1].Item != nil {
		t.Fatalf("batch=%+v err=%v", batch, err)
	}
	history, err := source.History(ctx, "ItemsBloom-1", 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	foundMinted, foundListing := false, false
	for _, e := range history.Events {
		foundMinted = foundMinted || e.EventType == "item.minted"
		foundListing = foundListing || e.EventType == "listing.created"
	}
	if !foundMinted || !foundListing {
		t.Fatalf("history missing events: %+v", history.Events)
	}
}
