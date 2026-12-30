package gateway

import (
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/sources"
)

func TestTelegramPageScopeAndPrices(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	prefix := "FixtureBloom"
	collection := CollectionDetail{GiftID: "5000000000000000001", SlugPrefix: &prefix}
	req := refreshRequest{Collection: collection.GiftID, Model: []string{"Alpha", "Bravo"}, Pattern: []string{"Orbit"}, Backdrop: []string{"Blue"}, Limit: 24}
	meta := sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: now}
	backdrop := uint32(77)
	rare := sources.Rarity{Tier: "rare"}
	gift := sources.Gift{Meta: meta, GiftID: collection.GiftID, Slug: prefix + "-1", Num: 1,
		Attributes: sources.Attributes{
			Model:   sources.Attribute{Name: "Alpha", Rarity: rare, DocumentID: "6000000000000000001"},
			Pattern: sources.Attribute{Name: "Orbit", Rarity: rare, DocumentID: "6000000000000000002"},
			Backdrop: sources.Attribute{Name: "Blue", Rarity: rare, BackdropID: &backdrop,
				Colors: &sources.Colors{Center: "#123456", Edge: "#123456", Pattern: "#123456", Text: "#123456"}},
		}}
	currency, price := "GRAM", "1234123456789"
	listing := sources.Listing{Meta: meta, GiftID: gift.GiftID, Slug: gift.Slug, Num: gift.Num, Market: "telegram",
		Currency: "STARS", PriceNative: "140000", Currency2: &currency, PriceNative2: &price, ListedAt: now, PriceChangedAt: now}
	page := workerPage{Gifts: []sources.Gift{gift}, Listings: []sources.Listing{listing}, ObservedAt: now}
	result, err := page.verify(collection, req, now)
	if err != nil || len(result.Items) != 1 || result.Items[0].Offers[0].Price2.Decimal() != "1234.123456789" {
		t.Fatalf("verified result: %+v, %v", result, err)
	}
	for _, invalid := range []refreshRequest{{Limit: 24, Pattern: []string{"Other"}}, {Limit: 24, Model: []string{"alpha"}}} {
		if _, err := page.verify(collection, invalid, now); err == nil {
			t.Fatal("accepted an unrelated attribute")
		}
	}
	if _, err := page.verify(collection, req, now.Add(time.Minute)); err == nil {
		t.Fatal("accepted expired observations")
	}
	page.Listings = nil
	if _, err := page.verify(collection, req, now); err == nil {
		t.Fatal("accepted a partial response")
	}
	page.Listings, page.Gifts = []sources.Listing{}, []sources.Gift{}
	if result, err := page.verify(collection, req, now); err != nil || result.Items == nil {
		t.Fatal("empty verified page should be distinguishable from failure")
	}
}
