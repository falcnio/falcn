package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/eventstore"
	"github.com/falcnio/falcn/libs/freshness"
	"github.com/falcnio/falcn/libs/normalize"
	"github.com/falcnio/falcn/libs/projector"
	"github.com/falcnio/falcn/libs/sources"
)

// Runs only with LOCHIN_TEST_DATABASE_URL set (disposable DB, migrations
// 001-005 applied).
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
	appendEvent(normalize.SupplyChanged(sources.Collection{GiftID: collection.GiftID}, collection, observed, now))
	collection.Original = &events.OriginalGift{DocumentID: "6000000000000000009", MIMEType: "application/x-tgsticker", Stars: "250"}
	appendEvent(normalize.OriginalObserved(collection, observed, now))
	older := collection
	older.Original = &events.OriginalGift{DocumentID: "6000000000000000008", MIMEType: "image/webp", Stars: "100"}
	appendEvent(normalize.OriginalObserved(older, observed.Add(-time.Minute), now))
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
	if item.Freshness == nil || item.Freshness.AgeMS == nil {
		t.Fatalf("item freshness missing: %+v", item.Freshness)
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
	if item.Listings[0].Freshness == nil || item.Listings[0].Freshness.AgeMS == nil {
		t.Fatalf("listing freshness missing: %+v", item.Listings[0].Freshness)
	}
	if item.Collection.ListedCount != 1 || len(item.Collection.Floors) != 1 || item.Collection.Floors[0].Price.Decimal() != "140000" {
		t.Fatalf("nested collection listings=%+v", item.Collection)
	}
	withOffers, err := source.Search(ctx, SearchQuery{
		Where: &BoolNode{Op: "leaf", Leaf: &Leaf{Field: "collection", Op: "eq", Values: []string{collection.GiftID}}},
		Limit: 10, IncludeOffers: true,
	})
	if err != nil || len(withOffers.Items) != 1 || withOffers.Items[0].Slug != gift.Slug ||
		len(withOffers.Items[0].Offers) != 1 || withOffers.Items[0].Offers[0].Price.Decimal() != "140000" {
		t.Fatalf("search with offers: %+v %v", withOffers, err)
	}
	for _, id := range []string{"ItemsBloom", "gift-" + collection.GiftID, collection.GiftID} {
		original, err := source.CollectionOriginal(ctx, id)
		if err != nil || original.Original == nil || original.Original.OriginalGift != *collection.Original || !original.Original.ObservedAt.Equal(observed) {
			t.Fatalf("original for %s: %+v %v", id, original, err)
		}
	}
	grid, err := source.CollectionGrid(ctx, true)
	if err != nil || grid.seq == 0 {
		t.Fatalf("grid: %v", err)
	}
	found := false
	for _, card := range grid.Collections {
		if card.GiftID == collection.GiftID {
			found = true
			if card.Models == nil || *card.Models != 1 || card.Patterns == nil || *card.Patterns != 1 ||
				card.Backdrops == nil || *card.Backdrops != 1 || card.Issued == nil || *card.Issued != issued10 ||
				card.Original == nil || card.Original.OriginalGift != *collection.Original {
				t.Fatalf("grid card: %+v", card)
			}
		}
	}
	if !found {
		t.Fatal("listed collection missing from grid")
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
	page, err = source.Items(ctx, ItemQuery{CollectionGiftID: &giftID, Listed: &listedTrue, Limit: 10, IncludeOffers: true})
	if err != nil || len(page.Items) != 1 || len(page.Items[0].Offers) != 1 || page.Items[0].Offers[0].Price.Decimal() != "140000" || page.indexSeq == nil {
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
		Facets:       []FacetRequest{{Field: "model", Limit: 10}, {Field: "market", Limit: 10}},
		SortField:    "price",
		SortCurrency: "STARS",
		Limit:        10,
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

// Runs only with LOCHIN_TEST_DATABASE_URL set. Regression coverage for:
// market filter alone (MEDIUM-6), DESC price keyset pagination across equal
// prices (HIGH-3, old tuple "<" skipped item 2 below), currency-coherent
// price sort + total (HIGH-4), and single-snapshot search reads.
func TestDBItemSourcePriceSortPaginationAndMarketAlone(t *testing.T) {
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
	title := "Price Bloom"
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
	listing := func(num int, market, currency, price string) sources.Listing {
		return sources.Listing{
			Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
			GiftID: collection.GiftID, Slug: fmt.Sprintf("PriceBloom-%d", num), Num: uint32(num),
			Market: market, Currency: currency, PriceNative: price,
			ListedAt: observed.Add(-time.Hour), PriceChangedAt: observed.Add(-time.Minute),
		}
	}
	for num := 1; num <= 4; num++ {
		gift := sources.Gift{
			Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
			GiftID: collection.GiftID, Slug: fmt.Sprintf("PriceBloom-%d", num), Num: uint32(num),
			Attributes: sources.Attributes{
				Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: &permille15}, DocumentID: "6000000000000000001"},
				Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000002"},
				Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: &backdrop77, Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
			},
		}
		appendEvent(normalize.ItemMinted(gift, events.OriginUpgrade, now))
	}
	// Items 1-2 share the STARS price 100 (equal-key pagination), item 3 is
	// STARS 200, item 4 has only a GRAM listing whose native amount (1 nano)
	// must never be compared against STARS minor units.
	appendEvent(normalize.ListingCreated(listing(1, "telegram", "STARS", "100"), now))
	appendEvent(normalize.ListingCreated(listing(2, "telegram", "STARS", "100"), now))
	appendEvent(normalize.ListingCreated(listing(3, "telegram", "STARS", "200"), now))
	appendEvent(normalize.ListingCreated(listing(4, "getgems", "GRAM", "1"), now))
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}

	slugsOf := func(items []ItemSummary) []string {
		out := make([]string, 0, len(items))
		for _, item := range items {
			out = append(out, item.Slug)
		}
		return out
	}
	equal := func(a, b []string) bool {
		if len(a) != len(b) {
			return false
		}
		for i := range a {
			if a[i] != b[i] {
				return false
			}
		}
		return true
	}

	// Market alone (no listed predicate) must filter. Scoped to this
	// collection: DB tests in this package share one database.
	giftID := int64(5000000000000000007)
	page, err := source.Items(ctx, ItemQuery{CollectionGiftID: &giftID, MarketIDs: []int{1}, Limit: 10})
	if err != nil || !equal(slugsOf(page.Items), []string{"PriceBloom-1", "PriceBloom-2", "PriceBloom-3"}) {
		t.Fatalf("market=telegram alone: %v err=%v", slugsOf(page.Items), err)
	}
	page, err = source.Items(ctx, ItemQuery{CollectionGiftID: &giftID, MarketIDs: []int{3}, Limit: 10})
	if err != nil || !equal(slugsOf(page.Items), []string{"PriceBloom-4"}) {
		t.Fatalf("market=getgems alone: %v err=%v", slugsOf(page.Items), err)
	}
	listedFalse := false
	page, err = source.Items(ctx, ItemQuery{CollectionGiftID: &giftID, Listed: &listedFalse, MarketIDs: []int{1}, Limit: 10})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("listed=false+market conjunction: %v err=%v", slugsOf(page.Items), err)
	}

	searchPrice := func(currency string, desc bool, limit int, cursor *SearchCursor) SearchResult {
		result, err := source.Search(ctx, SearchQuery{
			Where:     &BoolNode{Op: "leaf", Leaf: &Leaf{Field: "collection", Op: "eq", Values: []string{"PriceBloom"}}},
			SortField: "price", SortDesc: desc, SortCurrency: currency, Limit: limit, Cursor: cursor,
		})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	nextCursor := func(result SearchResult) *SearchCursor {
		if result.NextCursor == nil {
			return nil
		}
		cursor, err := decodeSearchCursor(*result.NextCursor)
		if err != nil {
			t.Fatal(err)
		}
		return cursor
	}

	// ASC pagination across the equal STARS price 100 key.
	first := searchPrice("STARS", false, 2, nil)
	if first.Total != 3 || !equal(slugsOf(first.Items), []string{"PriceBloom-1", "PriceBloom-2"}) {
		t.Fatalf("asc page1 total=%d slugs=%v", first.Total, slugsOf(first.Items))
	}
	second := searchPrice("STARS", false, 2, nextCursor(first))
	if second.Total != 3 || !equal(slugsOf(second.Items), []string{"PriceBloom-3"}) || second.NextCursor != nil {
		t.Fatalf("asc page2 total=%d slugs=%v cursor=%v", second.Total, slugsOf(second.Items), second.NextCursor)
	}

	// DESC pagination: after (200) then (100, num=1) the next row is
	// (100, num=2). The old tuple "< cursor" skipped it.
	first = searchPrice("STARS", true, 2, nil)
	if first.Total != 3 || !equal(slugsOf(first.Items), []string{"PriceBloom-3", "PriceBloom-1"}) {
		t.Fatalf("desc page1 total=%d slugs=%v", first.Total, slugsOf(first.Items))
	}
	second = searchPrice("STARS", true, 2, nextCursor(first))
	if second.Total != 3 || !equal(slugsOf(second.Items), []string{"PriceBloom-2"}) || second.NextCursor != nil {
		t.Fatalf("desc page2 (equal-price skip regression) total=%d slugs=%v", second.Total, slugsOf(second.Items))
	}

	// GRAM basis sees only item 4; its native 1 is never ranked vs STARS.
	gram := searchPrice("GRAM", false, 10, nil)
	if gram.Total != 1 || !equal(slugsOf(gram.Items), []string{"PriceBloom-4"}) {
		t.Fatalf("gram sort total=%d slugs=%v", gram.Total, slugsOf(gram.Items))
	}

	// USD basis sorts by projected price_usd_micro across native
	// currencies. Seed projected USD values directly (the projector FX
	// population is covered in libs/projector): item 3 cheapest USD,
	// item 4 has no USD price and must be excluded from page and total.
	for slug, usd := range map[string]int64{"PriceBloom-1": 300, "PriceBloom-2": 200, "PriceBloom-3": 100} {
		if _, err := db.ExecContext(ctx, `
			UPDATE listings SET price_usd_micro=$2 WHERE item_id=(SELECT item_id FROM items WHERE slug=$1)`, slug, usd); err != nil {
			t.Fatal(err)
		}
	}
	usdPage1 := searchPrice("USD", false, 2, nil)
	if usdPage1.Total != 3 || !equal(slugsOf(usdPage1.Items), []string{"PriceBloom-3", "PriceBloom-2"}) {
		t.Fatalf("usd asc page1 total=%d slugs=%v", usdPage1.Total, slugsOf(usdPage1.Items))
	}
	usdPage2 := searchPrice("USD", false, 2, nextCursor(usdPage1))
	if usdPage2.Total != 3 || !equal(slugsOf(usdPage2.Items), []string{"PriceBloom-1"}) || usdPage2.NextCursor != nil {
		t.Fatalf("usd asc page2 total=%d slugs=%v cursor=%v", usdPage2.Total, slugsOf(usdPage2.Items), usdPage2.NextCursor)
	}
	usdDesc := searchPrice("USD", true, 10, nil)
	if usdDesc.Total != 3 || !equal(slugsOf(usdDesc.Items), []string{"PriceBloom-1", "PriceBloom-2", "PriceBloom-3"}) {
		t.Fatalf("usd desc total=%d slugs=%v", usdDesc.Total, slugsOf(usdDesc.Items))
	}

	// No currency anywhere: validation error, not a cross-currency order.
	if _, err := source.Search(ctx, SearchQuery{SortField: "price", Limit: 10}); !errors.Is(err, errSearchValidation) {
		t.Fatalf("price sort without currency: err=%v", err)
	}
	// Currency derived from a single listing.currency filter.
	derived, err := source.Search(ctx, SearchQuery{
		Where: &BoolNode{Op: "and", Nodes: []*BoolNode{
			{Op: "leaf", Leaf: &Leaf{Field: "collection", Op: "eq", Values: []string{"PriceBloom"}}},
			{Op: "leaf", Leaf: &Leaf{Field: "listing.currency", Op: "eq", Values: []string{"STARS"}}},
		}},
		SortField: "price", Limit: 10,
	})
	if err != nil || derived.Total != 3 {
		t.Fatalf("derived currency search total=%d err=%v", derived.Total, err)
	}

	// BatchGet stays aligned under the batched implementation, duplicates
	// included.
	batch, err := source.BatchGet(ctx, []string{"PriceBloom-2", "Nope-9", "PriceBloom-2"})
	if err != nil || batch.Found != 2 || len(batch.Entries) != 3 ||
		batch.Entries[0].Item == nil || batch.Entries[1].Item != nil || batch.Entries[2].Item == nil {
		t.Fatalf("batch=%+v err=%v", batch, err)
	}
	if len(batch.Entries[0].Item.Listings) != 1 || batch.Entries[0].Item.Listings[0].Price.Decimal() != "100" ||
		batch.Entries[0].Item.Collection.ListedCount != 4 {
		t.Fatalf("batch item0=%+v", batch.Entries[0].Item)
	}

	// The broad price sort walks the price index instead of pricing every
	// match first. Both paths must return the same pages, including an item
	// whose second, cheaper listing decides its place.
	appendEvent(normalize.ListingCreated(listing(3, "getgems", "STARS", "50"), now))
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	defer func(previous int) { priceWalkMinTotal = previous }(priceWalkMinTotal)
	listedOnly := &BoolNode{Op: "leaf", Leaf: &Leaf{Field: "listed", Op: "eq", Values: []string{"true"}}}
	walk := func(minTotal int, currency string, desc bool, where *BoolNode) []string {
		priceWalkMinTotal = minTotal
		var slugs []string
		var cursor *SearchCursor
		for page := 0; page < 20; page++ {
			result, err := source.Search(ctx, SearchQuery{Where: where, SortField: "price", SortDesc: desc, SortCurrency: currency, Limit: 2, Cursor: cursor})
			if err != nil {
				t.Fatal(err)
			}
			slugs = append(slugs, slugsOf(result.Items)...)
			if cursor = nextCursor(result); cursor == nil {
				break
			}
		}
		return slugs
	}
	for _, currency := range []string{"STARS", "GRAM", "USD"} {
		for _, desc := range []bool{false, true} {
			for _, where := range []*BoolNode{nil, listedOnly} {
				priced, walked := walk(1<<30, currency, desc, where), walk(0, currency, desc, where)
				if !equal(priced, walked) {
					t.Fatalf("%s desc=%v filtered=%v: priced=%v walked=%v", currency, desc, where != nil, priced, walked)
				}
			}
		}
	}

	// Items 5 and 6 carry two prices on one listing: 5 sells for Stars or GRAM,
	// 6 for GRAM only (its Stars figure is not a way to buy it). Item 4 gains a
	// Stars listing on another market than its GRAM one.
	for num := 5; num <= 6; num++ {
		appendEvent(normalize.ItemMinted(sources.Gift{
			Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
			GiftID: collection.GiftID, Slug: fmt.Sprintf("PriceBloom-%d", num), Num: uint32(num),
			Attributes: sources.Attributes{
				Model:    sources.Attribute{Name: "ScopeModel", Rarity: sources.Rarity{Permille: &permille15}, DocumentID: "6000000000000000003"},
				Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000002"},
				Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: &backdrop77, Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
			},
		}, events.OriginUpgrade, now))
	}
	gramName, starsName, seven, nineHundred := "GRAM", "STARS", "7", "900"
	either := listing(5, "telegram", "STARS", "500")
	either.Currency2, either.PriceNative2 = &gramName, &seven
	appendEvent(normalize.ListingCreated(either, now))
	gramOnly := listing(6, "telegram", "GRAM", "9")
	gramOnly.Currency2, gramOnly.PriceNative2 = &starsName, &nineHundred
	appendEvent(normalize.ListingCreated(gramOnly, now))
	appendEvent(normalize.ListingCreated(listing(4, "telegram", "STARS", "300"), now))
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	leafOf := func(field, value string) *BoolNode {
		return &BoolNode{Op: "leaf", Leaf: &Leaf{Field: field, Op: "eq", Values: []string{value}}}
	}
	within := func(leaves ...*BoolNode) *BoolNode {
		return &BoolNode{Op: "and", Nodes: append([]*BoolNode{leafOf("collection", "PriceBloom")}, leaves...)}
	}
	expect := func(name, sortCurrency string, desc bool, where *BoolNode, want ...string) {
		t.Helper()
		q := SearchQuery{Where: where, Limit: 20}
		if sortCurrency != "" {
			q.SortField, q.SortDesc, q.SortCurrency = "price", desc, sortCurrency
		}
		result, err := source.Search(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		if result.Total != len(want) || !equal(slugsOf(result.Items), want) {
			t.Fatalf("%s: total=%d slugs=%v want %v", name, result.Total, slugsOf(result.Items), want)
		}
	}
	expect("gram filter", "", false, within(leafOf("listing.currency", "GRAM")), "PriceBloom-4", "PriceBloom-5", "PriceBloom-6")
	expect("stars filter", "", false, within(leafOf("listing.currency", "STARS")), "PriceBloom-1", "PriceBloom-2", "PriceBloom-3", "PriceBloom-4", "PriceBloom-5")
	expect("gram ascending", "GRAM", false, within(), "PriceBloom-4", "PriceBloom-5", "PriceBloom-6")
	expect("gram descending", "GRAM", true, within(), "PriceBloom-6", "PriceBloom-5", "PriceBloom-4")
	expect("one listing for market and currency", "", false, within(leafOf("market", "getgems"), leafOf("listing.currency", "STARS")), "PriceBloom-3")
	expect("price on the chosen market", "STARS", false, within(leafOf("market", "telegram")),
		"PriceBloom-1", "PriceBloom-2", "PriceBloom-3", "PriceBloom-4", "PriceBloom-5")

	alone, err := source.Search(ctx, SearchQuery{Where: leafOf("model", "ScopeModel"), Facets: []FacetRequest{{Field: "model", Limit: 200}}, Limit: 1})
	if err != nil || len(alone.Facets) != 1 {
		t.Fatalf("lone facet: %+v err=%v", alone.Facets, err)
	}
	offered := map[string]bool{}
	for _, value := range alone.Facets[0].Values {
		offered[value.Value] = true
	}
	if !offered["Alpha"] || !offered["ScopeModel"] {
		t.Fatalf("lone model filter hid the other models: %+v", alone.Facets[0].Values)
	}

	// The index walk must agree with the priced path under listing filters too.
	for _, currency := range []string{"STARS", "GRAM"} {
		for _, desc := range []bool{false, true} {
			for _, where := range []*BoolNode{nil, leafOf("market", "telegram"), leafOf("listing.currency", "GRAM"),
				{Op: "and", Nodes: []*BoolNode{leafOf("market", "getgems"), leafOf("listing.currency", "STARS")}}} {
				priced, walked := walk(1<<30, currency, desc, where), walk(0, currency, desc, where)
				if !equal(priced, walked) {
					t.Fatalf("%s desc=%v where=%+v: priced=%v walked=%v", currency, desc, where, priced, walked)
				}
			}
		}
	}

	attributes, err := source.CollectionAttributes(ctx, "PriceBloom", "model")
	if err != nil {
		t.Fatal(err)
	}
	for _, stat := range attributes.Attributes {
		if stat.Name == "Alpha" && (stat.ListedCount != 4 || stat.TelegramListedCount != 4) {
			t.Fatalf("Alpha counts: %+v", stat)
		}
	}
}

// TestDBFloorsExcludeStaleListings proves collection floors and facet
// floors ignore is_stale listings (floor-pass stale marking must never
// become the advertised floor). Runs only with LOCHIN_TEST_DATABASE_URL.
func TestDBFloorsExcludeStaleListings(t *testing.T) {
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
	title := "Stale Bloom"
	issued10, total100 := uint32(10), uint32(100)
	collection := sources.Collection{GiftID: "5000000000000000061", Title: &title, Issued: &issued10, Total: &total100}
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
	mkGift := func(num uint32) sources.Gift {
		return sources.Gift{
			Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
			GiftID: collection.GiftID, Slug: "StaleBloom-" + string(rune('0'+num)), Num: num,
			Attributes: sources.Attributes{
				Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: &permille15}, DocumentID: "6000000000000000001"},
				Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000002"},
				Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: &backdrop77, Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
			},
		}
	}
	appendEvent(normalize.ItemMinted(mkGift(1), events.OriginUpgrade, now))
	appendEvent(normalize.ItemMinted(mkGift(2), events.OriginUpgrade, now))
	mkListing := func(num uint32, price string) sources.Listing {
		return sources.Listing{
			Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
			GiftID: collection.GiftID,
			Slug:   "StaleBloom-" + string(rune('0'+num)), Num: num, Market: "telegram", Currency: "STARS", PriceNative: price,
			ListedAt:       observed.Add(-time.Hour),
			PriceChangedAt: observed.Add(-time.Minute),
		}
	}
	appendEvent(normalize.ListingCreated(mkListing(1, "100"), now))
	appendEvent(normalize.ListingCreated(mkListing(2, "200"), now))
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	detail, err := source.Collection(ctx, "StaleBloom")
	if err != nil {
		t.Fatal(err)
	}
	starsFloor := func() string {
		for _, f := range detail.Floors {
			if string(f.Price.Currency()) == "STARS" {
				return f.Price.Decimal()
			}
		}
		return ""
	}
	if starsFloor() != "100" {
		t.Fatalf("pre-stale STARS floor=%q floors=%+v", starsFloor(), detail.Floors)
	}
	if _, err := db.ExecContext(ctx, `UPDATE listings SET is_stale=true WHERE item_id IN (SELECT item_id FROM items WHERE slug='StaleBloom-1')`); err != nil {
		t.Fatal(err)
	}
	detail, err = source.Collection(ctx, "StaleBloom")
	if err != nil {
		t.Fatal(err)
	}
	if starsFloor() != "200" {
		t.Fatalf("stale cheapest listing still floors the collection: %q (%+v)", starsFloor(), detail.Floors)
	}
	// Scoped to StaleBloom: DB tests in this package share one database
	// (earlier tests also mint Model="Alpha" at 100 STARS).
	result, err := source.Search(ctx, SearchQuery{
		Where: &BoolNode{Op: "and", Nodes: []*BoolNode{
			{Op: "leaf", Leaf: &Leaf{Field: "collection", Op: "eq", Values: []string{"StaleBloom"}}},
			{Op: "leaf", Leaf: &Leaf{Field: "model", Op: "eq", Values: []string{"Alpha"}}},
		}},
		Facets: []FacetRequest{{Field: "model", Limit: 10}},
		Limit:  10,
	})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, facet := range result.Facets {
		for _, v := range facet.Values {
			if v.Value != "Alpha" {
				continue
			}
			for _, f := range v.Floors {
				if string(f.Price.Currency()) == "STARS" {
					found = true
					if f.Price.Decimal() != "200" {
						t.Fatalf("facet STARS floor=%q, want 200 (stale excluded)", f.Price.Decimal())
					}
				}
			}
		}
	}
	if !found {
		t.Fatalf("STARS facet floor missing after stale exclusion: %+v", result.Facets)
	}
}

// TestDBBatchGetMatchesItemFreshness proves batchGet labels age and the
// second price as the single-item route does, so an old listing is never
// served as current. Runs only with LOCHIN_TEST_DATABASE_URL.
func TestDBBatchGetMatchesItemFreshness(t *testing.T) {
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
	// A pinned clock makes both routes compute the same ages.
	source.now = func() time.Time { return now }
	appendEvent := func(e events.Event, err error) {
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.Append(ctx, e, now); err != nil {
			t.Fatal(err)
		}
	}
	title := "Age Bloom"
	issued, total := uint32(10), uint32(100)
	collection := sources.Collection{GiftID: "5000000000000000071", Title: &title, Issued: &issued, Total: &total}
	checked := now.Add(-time.Hour)
	appendEvent(normalize.CollectionAdded(collection, checked, now))
	permille, backdrop := uint16(15), uint32(77)
	for num, slug := range []string{"AgeBloom-1", "AgeBloom-2"} {
		appendEvent(normalize.ItemMinted(sources.Gift{
			Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: checked},
			GiftID: collection.GiftID, Slug: slug, Num: uint32(num + 1),
			Attributes: sources.Attributes{
				Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: &permille}, DocumentID: "6000000000000000001"},
				Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000002"},
				Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: &backdrop, Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
			},
		}, events.OriginUpgrade, now))
	}
	gram, gramPrice := "GRAM", "25000000000"
	listing := func(market string, age time.Duration) sources.Listing {
		observed := now.Add(-age)
		return sources.Listing{
			Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
			GiftID: collection.GiftID, Slug: "AgeBloom-1", Num: 1, Market: market,
			Currency: "STARS", PriceNative: "1000",
			ListedAt: observed.Add(-time.Hour), PriceChangedAt: observed,
		}
	}
	dual := listing("telegram", 5*time.Second)
	dual.Currency2, dual.PriceNative2 = &gram, &gramPrice
	appendEvent(normalize.ListingCreated(dual, now))
	appendEvent(normalize.ListingCreated(listing("fragment", 30*time.Second), now))
	appendEvent(normalize.ListingCreated(listing("getgems", 2*time.Hour), now))
	appendEvent(normalize.ListingCreated(listing("mrkt", 5*time.Second), now))
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	// Recent but flagged by the floor pass: stale whatever its age says.
	if _, err := db.ExecContext(ctx, `UPDATE listings SET is_stale=true WHERE market=$1 AND item_id=(SELECT item_id FROM items WHERE slug='AgeBloom-1')`, marketIDsByName["mrkt"]); err != nil {
		t.Fatal(err)
	}

	prices, err := source.Prices(ctx, []string{"AgeBloom-2", "AgeBloom-1", "agebloom-1", "AgeBloom-1"})
	if err != nil || len(prices) != 2 {
		t.Fatalf("prices=%+v err=%v", prices, err)
	}
	for _, item := range prices {
		if item.Slug == "AgeBloom-2" && (item.Offers == nil || len(item.Offers) != 0) {
			t.Fatalf("unlisted gift: %+v", item)
		}
		if item.Slug == "AgeBloom-1" && len(item.Offers) != 4 {
			t.Fatalf("listed gift: %+v", item)
		}
	}
	slugs := []string{"AgeBloom-1", "AgeBloom-2"}
	batch, err := source.BatchGet(ctx, slugs)
	if err != nil || batch.Found != 2 {
		t.Fatalf("batch=%+v err=%v", batch, err)
	}
	wire := func(v any) string {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for i, slug := range slugs {
		single, err := source.Item(ctx, slug)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := wire(batch.Entries[i].Item), wire(single); got != want {
			t.Fatalf("%s differs between routes:\nbatch  %s\nsingle %s", slug, got, want)
		}
	}

	item := batch.Entries[0].Item
	if item.Freshness == nil || item.Freshness.State != freshness.Stale {
		t.Fatalf("item freshness=%+v", item.Freshness)
	}
	want := map[string]struct {
		state freshness.State
		stale bool
	}{
		"telegram": {freshness.Fresh, false},
		"fragment": {freshness.Delayed, false},
		"getgems":  {freshness.Stale, true},
		"mrkt":     {freshness.Fresh, true},
	}
	if len(item.Listings) != len(want) {
		t.Fatalf("listings=%+v", item.Listings)
	}
	for _, l := range item.Listings {
		expected := want[l.Market]
		if l.Freshness == nil || l.Freshness.State != expected.state || l.IsStale != expected.stale {
			t.Fatalf("%s freshness=%+v is_stale=%v", l.Market, l.Freshness, l.IsStale)
		}
		if l.Market != "telegram" {
			if l.Price2 != nil {
				t.Fatalf("%s price_2=%+v", l.Market, l.Price2)
			}
		} else if l.Price2 == nil || string(l.Price2.Currency()) != gram || l.Price2.Decimal() != "25.000000000" {
			t.Fatalf("telegram price_2=%+v", l.Price2)
		}
	}
}

func TestDBHolderObservedReachesItemAndWalletFilter(t *testing.T) {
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
	appendEvent := func(e events.Event, err error) {
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.Append(ctx, e, now); err != nil {
			t.Fatal(err)
		}
		if _, _, err := proj.Apply(ctx, 1000); err != nil {
			t.Fatal(err)
		}
	}
	title := "Holder Bloom"
	issued, total := uint32(10), uint32(100)
	collection := sources.Collection{GiftID: "5000000000000000072", Title: &title, Issued: &issued, Total: &total}
	checked := now.Add(-time.Hour)
	appendEvent(normalize.CollectionAdded(collection, checked, now))
	address := func(c string) string { return "0:" + strings.Repeat(c, 64) }
	nft, permille, backdrop := address("9"), uint16(15), uint32(77)
	appendEvent(normalize.ItemMinted(sources.Gift{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: checked},
		GiftID: collection.GiftID, Slug: "HolderBloom-1", Num: 1, NFTAddress: &nft, Custody: events.CustodyOnChain,
		Attributes: sources.Attributes{
			Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: &permille}, DocumentID: "6000000000000000001"},
			Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000002"},
			Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: &backdrop, Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
		},
	}, events.OriginUpgrade, now))
	before, err := source.Item(ctx, "HolderBloom-1")
	if err != nil || before.Owner.Wallet != nil {
		t.Fatalf("before=%+v err=%v", before.Owner, err)
	}
	wallet, label, isWallet := address("a"), "fixture.ton", true
	appendEvent(normalize.HolderObserved(normalize.Holder{
		Slug: "HolderBloom-1", NFTAddress: nft, CollectionAddress: address("c"),
		Wallet: wallet, Label: &label, IsWallet: &isWallet, ObservedAt: now,
	}, now))
	swept := now.Add(-time.Minute)
	if _, err := db.ExecContext(ctx, `INSERT INTO owner_sweeps (gift_id, completed_at) VALUES ($1,$2)
		ON CONFLICT (gift_id) DO UPDATE SET completed_at=EXCLUDED.completed_at`, int64(5000000000000000072), swept); err != nil {
		t.Fatal(err)
	}
	item, err := source.Item(ctx, "HolderBloom-1")
	if err != nil {
		t.Fatal(err)
	}
	owner := item.Owner
	if owner.Kind != "ton_wallet" || owner.Wallet == nil || *owner.Wallet != wallet || owner.Label == nil || *owner.Label != label ||
		owner.IsContract == nil || *owner.IsContract || owner.CheckedAt == nil || !owner.CheckedAt.Equal(swept) {
		t.Fatalf("owner=%+v", owner)
	}
	if !item.CheckedAt.Equal(before.CheckedAt) {
		t.Fatalf("reading the holder relabelled the item as checked: %v -> %v", before.CheckedAt, item.CheckedAt)
	}
	page, err := source.Items(ctx, ItemQuery{Limit: 10, OwnerWallet: &wallet})
	if err != nil || len(page.Items) != 1 || page.Items[0].Slug != "HolderBloom-1" {
		t.Fatalf("by wallet: %+v err=%v", page.Items, err)
	}
	other := address("b")
	if page, err = source.Items(ctx, ItemQuery{Limit: 10, OwnerWallet: &other}); err != nil || len(page.Items) != 0 {
		t.Fatalf("other wallet: %+v err=%v", page.Items, err)
	}
	// Held for a Telegram profile: in Telegram, no wallet, the NFT still known.
	holder := normalize.Holder{Slug: "HolderBloom-1", NFTAddress: nft, CollectionAddress: address("c"), Wallet: address("d"), ObservedAt: now.Add(-30 * time.Second)}
	appendEvent(normalize.HeldByTelegram(holder, now))
	held, err := source.Item(ctx, "HolderBloom-1")
	if err != nil || held.State != "in_telegram" || held.Owner.Kind != "hidden" || held.Owner.Wallet != nil || held.Flags.OnChain || held.NFTAddress == nil {
		t.Fatalf("held=%+v owner=%+v err=%v", held.State, held.Owner, err)
	}
	// Back in a wallet, with no label reported: on chain again, label kept.
	holder.Wallet, holder.ObservedAt = wallet, now.Add(-10*time.Second)
	appendEvent(normalize.HolderObserved(holder, now))
	back, err := source.Item(ctx, "HolderBloom-1")
	if err != nil || back.State != "on_chain" || back.Owner.Wallet == nil || *back.Owner.Wallet != wallet || back.Owner.Label == nil || *back.Owner.Label != label {
		t.Fatalf("back=%+v owner=%+v err=%v", back.State, back.Owner, err)
	}
}
