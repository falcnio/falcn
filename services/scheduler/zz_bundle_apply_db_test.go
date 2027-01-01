package scheduler

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/falcnio/falcn/libs/eventstore"
	"github.com/falcnio/falcn/libs/projector"
	"github.com/falcnio/falcn/libs/sources"
)

// Runs only with LOCHIN_TEST_DATABASE_URL set, after the other database tests
// of this package (the file name sorts last): a listing that two complete
// sweeps no longer see is removed.
func TestApplyBackfillBundleRemovesAListingGoneFromTwoSweeps(t *testing.T) {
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
	loader, err := NewPostgresSnapshotSource(db, DBSnapshotConfig{})
	if err != nil {
		t.Fatal(err)
	}
	project := func() {
		t.Helper()
		for {
			applied, _, err := proj.Apply(ctx, 500)
			if err != nil {
				t.Fatal(err)
			}
			if applied == 0 {
				return
			}
		}
	}

	const giftID = "5000000000000000777"
	issued, total := uint32(10), uint32(10)
	prefix, title := "RemovalBloom", "Removal Bloom"
	// sweep applies a complete sweep that saw listings 1..seen of six.
	sweep := func(at time.Time, seen uint32) BackfillReport {
		t.Helper()
		bundle := BackfillBundle{SchemaVersion: 1, ObservedAt: at, Gifts: []sources.Gift{}, Listings: []sources.Listing{},
			InvalidNums: []BackfillInvalidNum{}, Collections: []BackfillCollection{{GiftID: giftID, Title: &title,
				Issued: &issued, Total: &total, SlugPrefix: &prefix, SweepComplete: true}}}
		for num := uint32(1); num <= seen; num++ {
			gift := bundleGift(fmt.Sprintf("%s-%d", prefix, num), num, sources.CustodyInTelegram, nil)
			gift.GiftID, gift.Issued, gift.Total, gift.Meta.ObservedAt = giftID, &issued, &total, at
			listing := bundleListing(gift.Slug, num, "STARS", "100")
			listing.GiftID, listing.Meta.ObservedAt = giftID, at
			bundle.Gifts = append(bundle.Gifts, gift)
			bundle.Listings = append(bundle.Listings, listing)
		}
		now := at.Add(time.Minute)
		sink, err := NewDBEventSink(store, DBSinkConfig{Now: func() time.Time { return now }})
		if err != nil {
			t.Fatal(err)
		}
		// Seeing a gift again is a counted conflict, not a failure.
		report, _, err := ApplyBackfillBundle(ctx, sink, bundle, loader, now)
		if err != nil {
			t.Fatal(err)
		}
		project()
		return report
	}
	active := func() int {
		t.Helper()
		listings, err := loader.TelegramListings(ctx, giftID)
		if err != nil {
			t.Fatal(err)
		}
		return len(listings)
	}

	first := bundleObserved
	project() // the comparison needs the projector to have run once
	sweep(first, 6)
	if got := active(); got != 6 {
		t.Fatalf("active after the first sweep: %d", got)
	}
	supply, err := loader.Supply(ctx, []string{giftID})
	if err != nil || supply[giftID].Issued == nil || *supply[giftID].Issued != 10 {
		t.Fatalf("supply %+v %v", supply, err)
	}
	if report := sweep(first.Add(time.Hour), 5); report.EventsByType["listing.removed"] != 0 || active() != 6 {
		t.Fatalf("removed on the first miss: %+v", report)
	}
	if report := sweep(first.Add(2*time.Hour), 5); report.EventsByType["listing.removed"] != 1 || active() != 5 {
		t.Fatalf("not removed on the second miss: %+v, %d active", report, active())
	}
}
