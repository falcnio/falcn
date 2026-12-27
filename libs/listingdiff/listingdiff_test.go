package listingdiff

import (
	"encoding/json"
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

func TestDiffSecondaryOnlyChangeEmitsPriceChanged(t *testing.T) {
	gram, p2old, p2new := "GRAM", "5000000000", "6000000000"
	before := listing("FixtureBloom-1", 1, "100")
	before.Currency2, before.PriceNative2 = &gram, &p2old
	after := listing("FixtureBloom-1", 1, "100")
	after.Currency2, after.PriceNative2 = &gram, &p2new
	events, err := Diff([]sources.Listing{before}, []sources.Listing{after}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].EventType != "listing.price_changed" {
		t.Fatalf("secondary-only change must emit one price_changed, got %d (%+v)", len(events), events)
	}
	// Identical secondary pair emits nothing.
	same, err := Diff([]sources.Listing{before}, []sources.Listing{before}, testNow)
	if err != nil || len(same) != 0 {
		t.Fatalf("identical dual listing diff: %v err=%v", same, err)
	}
}

func TestDiffSweepCompleteTwoMissRule(t *testing.T) {
	seen := listing("FixtureBloom-1", 1, "100")
	seen.MissedCount = 1
	missOnce := listing("FixtureBloom-2", 2, "200")
	missTwice := listing("FixtureBloom-3", 3, "300")
	missTwice.MissedCount = 1
	previous := []sources.Listing{seen, missOnce, missTwice}
	next := []sources.Listing{listing("FixtureBloom-1", 1, "100")}
	// Pad with unchanged seen listings so unseen = 2/10 = 20% (guard is >20%).
	for n := uint32(4); n <= 10; n++ {
		slug := "FixtureBloom-" + string(rune('0'+n))
		if n == 10 {
			slug = "FixtureBloom-10"
		}
		previous = append(previous, listing(slug, n, "400"))
		next = append(next, listing(slug, n, "400"))
	}
	events, err := DiffSweepComplete(previous, next, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 3 {
		t.Fatalf("events=%d, want refresh+miss+remove: %+v", len(events), events)
	}
	// Slug order: -1 seen-after-miss refresh (missed=0), -2 first miss
	// refresh (missed=1), -3 second miss removal.
	if events[0].EventType != "listing.price_changed" || events[1].EventType != "listing.price_changed" || events[2].EventType != "listing.removed" {
		t.Fatalf("types=%v %v %v", events[0].EventType, events[1].EventType, events[2].EventType)
	}
	var payloads []map[string]any
	for _, ev := range events {
		var m map[string]any
		if err := json.Unmarshal(ev.Payload, &m); err != nil {
			t.Fatal(err)
		}
		payloads = append(payloads, m)
	}
	if payloads[0]["missed_count"] != float64(0) || payloads[1]["missed_count"] != float64(1) {
		t.Fatalf("missed counts wrong: %v %v", payloads[0]["missed_count"], payloads[1]["missed_count"])
	}
}

func TestDiffSweepCompleteMassMissGuard(t *testing.T) {
	var previous, next []sources.Listing
	seen := listing("FixtureBloom-1", 1, "100")
	seen.MissedCount = 1
	previous = append(previous, seen)
	next = append(next, listing("FixtureBloom-1", 1, "100"))
	for n := uint32(2); n <= 10; n++ {
		slug := "FixtureBloom-" + string(rune('0'+n))
		if n == 10 {
			slug = "FixtureBloom-10"
		}
		gone := listing(slug, n, "200")
		gone.MissedCount = 1
		previous = append(previous, gone)
	}
	if !MassMissGuardTripped(previous, next) {
		t.Fatal("90% unseen must trip the mass-miss guard")
	}
	events, err := DiffSweepComplete(previous, next, testNow)
	if err != nil {
		t.Fatal(err)
	}
	// Only the seen-after-miss refresh; nothing deactivated or incremented.
	if len(events) != 1 || events[0].EventType != "listing.price_changed" {
		t.Fatalf("guard must suppress miss events, got %+v", events)
	}
}

func TestDiffFloorPassStaleMarking(t *testing.T) {
	cheapGone := listing("FixtureBloom-1", 1, "50") // STARS, absent, cheaper than page max 100
	dearGone := listing("FixtureBloom-2", 2, "150") // STARS, absent, dearer than page max
	gramGone := listing("FixtureBloom-3", 3, "9000000000")
	gramGone.Currency = "GRAM"
	seen := listing("FixtureBloom-4", 4, "100")
	previous := []sources.Listing{cheapGone, dearGone, gramGone, seen}
	next := []sources.Listing{
		listing("FixtureBloom-4", 4, "100"),
		listing("FixtureBloom-5", 5, "80"),
	}
	// A dual GRAM-primary page entry raises the unified STARS cutoff to
	// its STARS secondary (500): now -2 (150) is also below the cutoff.
	dualStarsCur, dualStarsPrice := "STARS", "500"
	dual := listing("FixtureBloom-6", 6, "9000000000")
	dual.Currency = "GRAM"
	dual.Currency2, dual.PriceNative2 = &dualStarsCur, &dualStarsPrice
	next = append(next, dual)
	events, err := DiffFloorPass(previous, next, testNow)
	if err != nil {
		t.Fatal(err)
	}
	// Created for -5 and -6, stale-marks for -1 (50) and -2 (150 < 500).
	// -3 (GRAM primary) produces nothing; -4 unchanged produces nothing.
	if len(events) != 4 {
		t.Fatalf("events=%d: %+v", len(events), events)
	}
	bySlug := map[string]map[string]any{}
	for _, ev := range events {
		var m map[string]any
		if err := json.Unmarshal(ev.Payload, &m); err != nil {
			t.Fatal(err)
		}
		bySlug[m["slug"].(string)] = m
	}
	if bySlug["FixtureBloom-5"] == nil {
		t.Fatal("created event for FixtureBloom-5 missing")
	}
	stale, ok := bySlug["FixtureBloom-1"]
	if !ok || stale["stale_mark"] != true {
		t.Fatalf("stale mark missing/wrong: %+v", bySlug)
	}
	if marked, ok := bySlug["FixtureBloom-2"]; !ok || marked["stale_mark"] != true {
		t.Fatal("STARS 150 below unified cutoff 500 must be stale-marked")
	}
	if _, ok := bySlug["FixtureBloom-3"]; ok {
		t.Fatal("GRAM-primary unseen listing must not be stale-marked by STARS page")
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
