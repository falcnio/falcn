package normalize

import (
	"errors"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/sources"
)

func sampleListing() sources.Listing {
	return sources.Listing{
		Meta:           sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID:         "5000000000000000001",
		Slug:           "FixtureBloom-1",
		Num:            1,
		Market:         "telegram",
		Currency:       "STARS",
		PriceNative:    "140000",
		ListedAt:       observed.Add(-time.Hour),
		PriceChangedAt: observed.Add(-time.Minute),
	}
}

func TestListingConverters(t *testing.T) {
	created, err := ListingCreated(sampleListing(), testNow)
	if err != nil {
		t.Fatal(err)
	}
	if created.EventType != "listing.created" || !created.EventTime.Equal(sampleListing().PriceChangedAt) {
		t.Fatalf("created envelope: %+v", created.Envelope)
	}
	payload := decode[events.ListingCreatedPayload](t, created.Payload)
	if payload.PriceNative != "140000" || payload.Market != "telegram" {
		t.Fatalf("created payload=%+v", payload)
	}
	again, err := ListingCreated(sampleListing(), testNow)
	if err != nil || again.EventID != created.EventID {
		t.Fatalf("re-observation changed identity: err=%v", err)
	}

	changedListing := sampleListing()
	changedListing.PriceNative = "120000"
	changedListing.PriceChangedAt = observed
	oldPrice := "140000"
	changed, err := ListingPriceChanged(changedListing, &oldPrice, testNow)
	if err != nil {
		t.Fatal(err)
	}
	cp := decode[events.ListingPriceChangedPayload](t, changed.Payload)
	if cp.OldPriceNative == nil || *cp.OldPriceNative != "140000" || cp.NewPriceNative != "120000" {
		t.Fatalf("changed payload=%+v", cp)
	}
	if _, err := ListingPriceChanged(changedListing, nil, testNow); err != nil {
		t.Fatalf("null previous price rejected: %v", err)
	}

	removed, err := ListingRemoved("5000000000000000001", "FixtureBloom-1", 1, "telegram", events.ListingRemovedDelisted, &oldPrice, "telegram", observed, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if removed.EventType != "listing.removed" {
		t.Fatalf("removed envelope=%+v", removed.Envelope)
	}
	if _, err := ListingRemoved("5000000000000000001", "FixtureBloom-1", 1, "telegram", events.ListingRemovedDelisted, nil, "telegram", observed, testNow); err != nil {
		t.Fatalf("null last price rejected: %v", err)
	}
	if _, err := ListingRemoved("5000000000000000001", "FixtureBloom-1", 2, "telegram", events.ListingRemovedDelisted, nil, "telegram", observed, testNow); !errors.Is(err, events.ErrInvalidPayload) {
		t.Fatalf("slug/num mismatch err=%v", err)
	}
	bad := sampleListing()
	bad.PriceNative = "0"
	if _, err := ListingCreated(bad, testNow); !errors.Is(err, sources.ErrInvalidObservation) {
		t.Fatalf("zero price err=%v", err)
	}
}
