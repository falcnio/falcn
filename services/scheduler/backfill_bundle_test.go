package scheduler

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/sources"
)

var (
	bundleObserved = time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	bundleNow      = bundleObserved.Add(time.Minute)
)

func bundleGift(slug string, num uint32, custody string, nft *string) sources.Gift {
	permille := uint16(15)
	tier := "rare"
	backdropID := uint32(77)
	issued, total := uint32(3), uint32(10)
	return sources.Gift{
		Meta:       sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: bundleObserved},
		GiftID:     "5000000000000000001",
		Slug:       slug,
		Num:        num,
		NFTAddress: nft,
		Attributes: sources.Attributes{
			Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: &permille}, DocumentID: "6000000000000000001"},
			Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: tier}, DocumentID: "6000000000000000002"},
			Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: &backdropID, Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
		},
		Custody: custody,
		Burned:  custody == sources.CustodyBurned,
		Issued:  &issued,
		Total:   &total,
	}
}

func bundleListing(slug string, num uint32, currency, price string) sources.Listing {
	return sources.Listing{
		Meta:           sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: bundleObserved},
		GiftID:         "5000000000000000001",
		Slug:           slug,
		Num:            num,
		Market:         "telegram",
		Currency:       currency,
		PriceNative:    price,
		ListedAt:       bundleObserved.Add(-time.Hour),
		PriceChangedAt: bundleObserved.Add(-30 * time.Minute),
	}
}

func bundleCollection(issued, total *uint32) BackfillCollection {
	prefix := "TestBloom"
	title := "Test Bloom"
	return BackfillCollection{GiftID: "5000000000000000001", Title: &title, Issued: issued, Total: total, SlugPrefix: &prefix}
}

func bundleEventTypes(evs []events.Event) []string {
	out := make([]string, len(evs))
	for i, ev := range evs {
		out[i] = ev.EventType
	}
	return out
}

func TestOriginalObservationOutsideResaleSweep(t *testing.T) {
	captured := bundleObserved.Add(-time.Minute)
	bundle := BackfillBundle{
		SchemaVersion: 1, ObservedAt: bundleObserved,
		Collections: []BackfillCollection{}, Gifts: []sources.Gift{}, Listings: []sources.Listing{}, InvalidNums: []BackfillInvalidNum{},
		Catalog: &sources.Catalog{
			Meta: sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: captured},
			Hash: "1", Collections: []sources.Collection{
				{GiftID: "5000000000000000001", Original: &events.OriginalGift{DocumentID: "6000000000000000001", MIMEType: "application/x-tgsticker", Stars: "100"}},
				{GiftID: "5000000000000000002"},
			},
		},
	}
	evs, _, err := BundleEvents(bundle, nil, nil, bundleNow)
	if err != nil || len(evs) != 1 || evs[0].EventType != "catalog.original_observed" || !evs[0].EventTime.Equal(captured) {
		t.Fatalf("original event: %+v %v", evs, err)
	}
	again, _, err := BundleEvents(bundle, nil, nil, bundleNow.Add(time.Hour))
	if err != nil || len(again) != 1 || again[0].EventID != evs[0].EventID {
		t.Fatal("catalog replay must retain the observation identity")
	}
}

func TestBundleEventsCompleteOrderAndCustody(t *testing.T) {
	issued, total := uint32(3), uint32(10)
	nft := "0:" + strings.Repeat("a", 64)
	bundle := BackfillBundle{
		SchemaVersion: 1,
		ObservedAt:    bundleObserved,
		Complete:      true,
		Collections:   []BackfillCollection{bundleCollection(&issued, &total)},
		Gifts: []sources.Gift{
			bundleGift("TestBloom-1", 1, sources.CustodyInTelegram, nil),
			bundleGift("TestBloom-2", 2, sources.CustodyOnChain, &nft),
		},
		Listings: []sources.Listing{
			bundleListing("TestBloom-1", 1, "STARS", "100"),
			bundleListing("TestBloom-2", 2, "GRAM", "5000000000"),
		},
		InvalidNums: []BackfillInvalidNum{{GiftID: "5000000000000000001", Num: 3, ObservedAt: bundleObserved}},
	}
	evs, report, err := BundleEvents(bundle, nil, nil, bundleNow)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"catalog.collection_added", "catalog.supply_changed",
		"item.minted", "item.minted",
		"listing.created", "listing.created",
	}
	if got := bundleEventTypes(evs); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("event order=%v, want %v", got, want)
	}
	if !report.Complete || report.Gifts != 2 || report.InvalidProbed != 1 || report.ListingsObserved != 2 {
		t.Fatalf("unexpected report: %+v", report)
	}
	// Minted #2 (second minted) carries on_chain custody + NFT.
	var p events.ItemMintedPayload
	if err := json.Unmarshal(evs[3].Payload, &p); err != nil {
		t.Fatal(err)
	}
	if p.Custody != events.CustodyOnChain || p.NFTAddress == nil || *p.NFTAddress != nft {
		t.Fatalf("minted custody lost: %+v", p)
	}
	// Supply event carries the new denominators.
	var s events.SupplyChangedPayload
	if err := json.Unmarshal(evs[1].Payload, &s); err != nil {
		t.Fatal(err)
	}
	if s.NewIssued == nil || *s.NewIssued != 3 || s.NewTotal == nil || *s.NewTotal != 10 || s.OldIssued != nil {
		t.Fatalf("supply payload=%+v", s)
	}
}

func TestBundleEventsPartialNeverRemoves(t *testing.T) {
	issued, total := uint32(3), uint32(10)
	bundle := BackfillBundle{
		SchemaVersion: 1,
		ObservedAt:    bundleObserved,
		Complete:      false,
		Collections:   []BackfillCollection{bundleCollection(&issued, &total)},
		Gifts:         []sources.Gift{bundleGift("TestBloom-1", 1, sources.CustodyInTelegram, nil)},
		Listings:      []sources.Listing{bundleListing("TestBloom-1", 1, "STARS", "120")},
		InvalidNums:   []BackfillInvalidNum{},
	}
	previous := []sources.Listing{
		bundleListing("TestBloom-1", 1, "STARS", "100"),
		bundleListing("TestBloom-2", 2, "STARS", "200"),
	}
	evs, _, err := BundleEvents(bundle, nil, previous, bundleNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, typ := range bundleEventTypes(evs) {
		if typ == "listing.removed" {
			t.Fatalf("partial bundle emitted a removal: %v", bundleEventTypes(evs))
		}
	}
	foundChange := false
	for _, ev := range evs {
		if ev.EventType == "listing.price_changed" {
			foundChange = true
		}
	}
	if !foundChange {
		t.Fatalf("expected price_changed for 100->120, got %v", bundleEventTypes(evs))
	}
}

func TestBundleEventsCompleteRemovesMissing(t *testing.T) {
	issued, total := uint32(3), uint32(10)
	bundle := BackfillBundle{
		SchemaVersion: 1,
		ObservedAt:    bundleObserved,
		Complete:      true,
		Collections:   []BackfillCollection{bundleCollection(&issued, &total)},
		Gifts:         []sources.Gift{bundleGift("TestBloom-1", 1, sources.CustodyInTelegram, nil)},
		Listings:      []sources.Listing{bundleListing("TestBloom-1", 1, "STARS", "100")},
		InvalidNums:   []BackfillInvalidNum{},
	}
	previous := []sources.Listing{
		bundleListing("TestBloom-1", 1, "STARS", "100"),
		bundleListing("TestBloom-2", 2, "STARS", "200"),
	}
	evs, _, err := BundleEvents(bundle, nil, previous, bundleNow)
	if err != nil {
		t.Fatal(err)
	}
	foundRemoval := false
	for _, ev := range evs {
		if ev.EventType == "listing.removed" {
			foundRemoval = true
		}
	}
	if !foundRemoval {
		t.Fatalf("complete bundle must emit removal for vanished #2, got %v", bundleEventTypes(evs))
	}
}

func TestBundleEventsSweepCompleteTwoMissDeactivates(t *testing.T) {
	issued, total := uint32(3), uint32(10)
	coll := bundleCollection(&issued, &total)
	coll.SweepComplete = true
	bundle := BackfillBundle{
		SchemaVersion: 1,
		ObservedAt:    bundleObserved,
		Complete:      false, // listing-only bundles are never globally complete
		Collections:   []BackfillCollection{coll},
		Gifts:         []sources.Gift{bundleGift("TestBloom-1", 1, sources.CustodyInTelegram, nil)},
		Listings:      []sources.Listing{bundleListing("TestBloom-1", 1, "STARS", "100")},
		InvalidNums:   []BackfillInvalidNum{},
	}
	goneTwice := bundleListing("TestBloom-2", 2, "STARS", "200")
	goneTwice.MissedCount = 1
	goneOnce := bundleListing("TestBloom-3", 3, "STARS", "300")
	previous := []sources.Listing{
		bundleListing("TestBloom-1", 1, "STARS", "100"),
		goneTwice,
		goneOnce,
	}
	// Pad with unchanged seen listings: unseen = 2/10 = 20% (guard is >20%).
	for n := uint32(4); n <= 10; n++ {
		slug := "TestBloom-" + string(rune('0'+n))
		if n == 10 {
			slug = "TestBloom-10"
		}
		bundle.Gifts = append(bundle.Gifts, bundleGift(slug, n, sources.CustodyInTelegram, nil))
		bundle.Listings = append(bundle.Listings, bundleListing(slug, n, "STARS", "400"))
		previous = append(previous, bundleListing(slug, n, "STARS", "400"))
	}
	evs, _, err := BundleEvents(bundle, nil, previous, bundleNow)
	if err != nil {
		t.Fatal(err)
	}
	removed := 0
	refreshes := 0
	for _, ev := range evs {
		switch ev.EventType {
		case "listing.removed":
			removed++
			var p events.ListingRemovedPayload
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				t.Fatal(err)
			}
			if p.Slug != "TestBloom-2" {
				t.Fatalf("removed wrong slug %s", p.Slug)
			}
		case "listing.price_changed":
			refreshes++
			var p events.ListingPriceChangedPayload
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				t.Fatal(err)
			}
			if p.Slug != "TestBloom-3" || p.MissedCount == nil || *p.MissedCount != 1 {
				t.Fatalf("first-miss refresh wrong: %+v", p)
			}
		}
	}
	if removed != 1 || refreshes != 1 {
		t.Fatalf("removed=%d refreshes=%d events=%v", removed, refreshes, bundleEventTypes(evs))
	}
}

func TestBundleEventsFloorPassStaleMarks(t *testing.T) {
	issued, total := uint32(10), uint32(100)
	coll := bundleCollection(&issued, &total)
	coll.FloorPass = true
	coll.FloorOrderOk = true
	bundle := BackfillBundle{
		SchemaVersion: 1,
		ObservedAt:    bundleObserved,
		Complete:      false,
		Collections:   []BackfillCollection{coll},
		Gifts: []sources.Gift{
			bundleGift("TestBloom-4", 4, sources.CustodyInTelegram, nil),
			bundleGift("TestBloom-5", 5, sources.CustodyInTelegram, nil),
		},
		Listings: []sources.Listing{
			bundleListing("TestBloom-4", 4, "STARS", "100"),
			bundleListing("TestBloom-5", 5, "STARS", "80"),
		},
		InvalidNums: []BackfillInvalidNum{},
	}
	previous := []sources.Listing{
		bundleListing("TestBloom-1", 1, "STARS", "50"),
		bundleListing("TestBloom-4", 4, "STARS", "100"),
	}
	evs, _, err := BundleEvents(bundle, nil, previous, bundleNow)
	if err != nil {
		t.Fatal(err)
	}
	foundStale := false
	foundCreated := false
	for _, ev := range evs {
		if ev.EventType == "listing.removed" {
			t.Fatalf("floor pass must never remove: %v", bundleEventTypes(evs))
		}
		if ev.EventType == "listing.created" {
			foundCreated = true
		}
		if ev.EventType == "listing.price_changed" {
			var p events.ListingPriceChangedPayload
			if err := json.Unmarshal(ev.Payload, &p); err != nil {
				t.Fatal(err)
			}
			if p.Slug == "TestBloom-1" && p.StaleMark {
				foundStale = true
			}
		}
	}
	if !foundStale || !foundCreated {
		t.Fatalf("stale=%v created=%v events=%v", foundStale, foundCreated, bundleEventTypes(evs))
	}
}

func TestBundleEventsRejectsListingWithoutGift(t *testing.T) {
	issued, total := uint32(3), uint32(10)
	bundle := BackfillBundle{
		SchemaVersion: 1,
		ObservedAt:    bundleObserved,
		Complete:      true,
		Collections:   []BackfillCollection{bundleCollection(&issued, &total)},
		Gifts:         []sources.Gift{bundleGift("TestBloom-1", 1, sources.CustodyInTelegram, nil)},
		Listings:      []sources.Listing{bundleListing("TestBloom-9", 9, "STARS", "100")},
		InvalidNums:   []BackfillInvalidNum{},
	}
	if _, _, err := BundleEvents(bundle, nil, nil, bundleNow); err == nil {
		t.Fatal("listing without minted gift must fail closed")
	}
}

func TestBundleEventsDerivesSupplyFromGifts(t *testing.T) {
	bundle := BackfillBundle{
		SchemaVersion: 1,
		ObservedAt:    bundleObserved,
		Complete:      false,
		Collections:   []BackfillCollection{bundleCollection(nil, nil)},
		Gifts:         []sources.Gift{bundleGift("TestBloom-1", 1, sources.CustodyInTelegram, nil)},
		Listings:      []sources.Listing{},
		InvalidNums:   []BackfillInvalidNum{},
	}
	evs, _, err := BundleEvents(bundle, nil, nil, bundleNow)
	if err != nil {
		t.Fatal(err)
	}
	var s events.SupplyChangedPayload
	found := false
	for _, ev := range evs {
		if ev.EventType == "catalog.supply_changed" {
			found = true
			if err := json.Unmarshal(ev.Payload, &s); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !found || s.NewIssued == nil || *s.NewIssued != 3 || s.NewTotal == nil || *s.NewTotal != 10 {
		t.Fatalf("derived supply missing/wrong: found=%v payload=%+v", found, s)
	}
}

func TestBundleEventsUnchangedSupplyIsNoEvent(t *testing.T) {
	issued, total := uint32(3), uint32(10)
	bundle := BackfillBundle{
		SchemaVersion: 1,
		ObservedAt:    bundleObserved,
		Complete:      false,
		Collections:   []BackfillCollection{bundleCollection(&issued, &total)},
		Gifts:         []sources.Gift{bundleGift("TestBloom-1", 1, sources.CustodyInTelegram, nil)},
		Listings:      []sources.Listing{},
		InvalidNums:   []BackfillInvalidNum{},
	}
	previous := map[string]sources.Collection{
		"5000000000000000001": {GiftID: "5000000000000000001", Issued: &issued, Total: &total},
	}
	evs, _, err := BundleEvents(bundle, previous, nil, bundleNow)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range evs {
		if ev.EventType == "catalog.supply_changed" {
			t.Fatalf("unchanged supply emitted an event: %v", bundleEventTypes(evs))
		}
	}
}

func TestLoadBackfillBundleClosedShape(t *testing.T) {
	issued, total := uint32(3), uint32(10)
	bundle := BackfillBundle{
		SchemaVersion: 1,
		ObservedAt:    bundleObserved,
		Complete:      true,
		Collections:   []BackfillCollection{bundleCollection(&issued, &total)},
		Gifts:         []sources.Gift{bundleGift("TestBloom-1", 1, sources.CustodyInTelegram, nil)},
		Listings:      []sources.Listing{},
		InvalidNums:   []BackfillInvalidNum{},
	}
	data, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := LoadBackfillBundle(data); err != nil {
		t.Fatalf("round trip failed: %v", err)
	}
	if _, err := LoadBackfillBundle(append(data, ' ', '{', '}')); err == nil {
		t.Fatal("trailing data accepted")
	}
	poisoned := strings.Replace(string(data), `"complete":true`, `"complete":true,"owner_id":"123"`, 1)
	if _, err := LoadBackfillBundle([]byte(poisoned)); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestEmitBackfillBundleToSink(t *testing.T) {
	issued, total := uint32(3), uint32(10)
	bundle := BackfillBundle{
		SchemaVersion: 1,
		ObservedAt:    bundleObserved,
		Complete:      true,
		Collections:   []BackfillCollection{bundleCollection(&issued, &total)},
		Gifts:         []sources.Gift{bundleGift("TestBloom-1", 1, sources.CustodyInTelegram, nil)},
		Listings:      []sources.Listing{bundleListing("TestBloom-1", 1, "STARS", "100")},
		InvalidNums:   []BackfillInvalidNum{},
	}
	sink := &MemorySink{}
	report, outcome, err := EmitBackfillBundle(context.Background(), sink, bundle, nil, nil, bundleNow)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Emitted != report.Events || outcome.Rejected != 0 {
		t.Fatalf("sink outcome=%+v report=%+v", outcome, report)
	}
	if len(sink.Events()) != report.Events {
		t.Fatalf("sink holds %d events, report says %d", len(sink.Events()), report.Events)
	}
}
