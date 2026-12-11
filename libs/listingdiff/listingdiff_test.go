package listingdiff

import (
	"errors"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

var (
	observed = time.Date(2026, 12, 1, 0, 0, 10, 0, time.UTC)
	testNow  = observed.Add(time.Minute)
)

func listing(slug string, num uint32, price string) sources.Listing {
	return sources.Listing{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: "5000000000000000001",
		Slug:   slug, Num: num, Market: "telegram", Currency: "STARS", PriceNative: price,
		ListedAt:       observed.Add(-time.Hour),
		PriceChangedAt: observed.Add(-time.Minute),
	}
}

func TestDiffCreatedChangedRemovedAndUnchanged(t *testing.T) {
	prev := []sources.Listing{
		listing("FixtureBloom-1", 1, "100"),
		listing("FixtureBloom-2", 2, "200"),
		listing("FixtureBloom-3", 3, "300"),
	}
	next := []sources.Listing{
		listing("FixtureBloom-1", 1, "100"), // unchanged
		listing("FixtureBloom-2", 2, "250"), // price changed
		listing("FixtureBloom-4", 4, "400"), // created
		// FixtureBloom-3 removed
	}
	events, err := Diff(prev, next, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 {
		t.Fatalf("events=%d: %+v", len(events), events)
	}
	// Deterministic slug order: -2 changed, -3 removed, -4 created.
	wantTypes := []string{"listing.price_changed", "listing.removed", "listing.created"}
	for i, want := range wantTypes {
		if events[i].EventType != want {
			t.Errorf("event %d type=%s want %s", i, events[i].EventType, want)
		}
	}
	// Identical sets emit nothing.
	same, err := Diff(prev, prev, testNow)
	if err != nil || len(same) != 0 {
		t.Fatalf("identical diff: %v err=%v", same, err)
	}
	// Duplicates and invalid observations fail closed.
	if _, err := Diff(prev, append(next, next[0]), testNow); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate next err=%v", err)
	}
	bad := listing("FixtureBloom-9", 9, "0")
	if _, err := Diff(prev, []sources.Listing{bad}, testNow); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid listing err=%v", err)
	}
}

func TestUnchangedRunStopsAtFirstDiff(t *testing.T) {
	prev := []sources.Listing{
		listing("FixtureBloom-1", 1, "100"),
		listing("FixtureBloom-2", 2, "200"),
		listing("FixtureBloom-3", 3, "300"),
	}
	page := []sources.Listing{
		listing("FixtureBloom-3", 3, "300"),
		listing("FixtureBloom-2", 2, "200"),
		listing("FixtureBloom-1", 1, "999"), // changed -> run stops before it
	}
	run, err := UnchangedRun(prev, page, testNow)
	if err != nil || run != 2 {
		t.Fatalf("run=%d err=%v", run, err)
	}
	// New item at head: run is zero.
	page[0] = listing("FixtureBloom-9", 9, "900")
	run, err = UnchangedRun(prev, page, testNow)
	if err != nil || run != 0 {
		t.Fatalf("run=%d err=%v", run, err)
	}
}
