package scheduler

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/sources"
)

const otherGiftID = "5000000000000000002"

type recordingSink struct{ events []events.Event }

func (s *recordingSink) Emit(_ context.Context, ev events.Event) error {
	s.events = append(s.events, ev)
	return nil
}

type fakeState struct {
	supply map[string]sources.Collection
	active map[string][]sources.Listing
	asked  []string
}

func (f *fakeState) Supply(context.Context, []string) (map[string]sources.Collection, error) {
	return f.supply, nil
}

func (f *fakeState) TelegramListings(_ context.Context, giftID string) ([]sources.Listing, error) {
	f.asked = append(f.asked, giftID)
	return f.active[giftID], nil
}

// twoCollections: a completely swept one that no longer sees listing 10 of 10,
// and a partly swept one.
func twoCollections() (BackfillBundle, *fakeState) {
	issued, total := uint32(20), uint32(30)
	swept := bundleCollection(&issued, &total)
	swept.SweepComplete = true
	prefix, title := "OtherBloom", "Other Bloom"
	partial := BackfillCollection{GiftID: otherGiftID, Title: &title, Issued: &issued, Total: &total, SlugPrefix: &prefix}

	bundle := BackfillBundle{SchemaVersion: 1, ObservedAt: bundleObserved,
		Collections: []BackfillCollection{partial, swept}, Gifts: []sources.Gift{}, Listings: []sources.Listing{},
		InvalidNums: []BackfillInvalidNum{},
		Catalog: &sources.Catalog{Meta: sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: bundleObserved},
			Hash: "1", Collections: []sources.Collection{{GiftID: swept.GiftID,
				Original: &events.OriginalGift{DocumentID: "6000000000000000009", MIMEType: "application/x-tgsticker", Stars: "100"}}}}}
	state := &fakeState{supply: map[string]sources.Collection{}, active: map[string][]sources.Listing{}}
	add := func(giftID, prefix string, num uint32, seen bool) {
		gift := bundleGift(fmt.Sprintf("%s-%d", prefix, num), num, sources.CustodyInTelegram, nil)
		gift.GiftID, gift.Issued, gift.Total = giftID, &issued, &total
		listing := bundleListing(gift.Slug, num, "STARS", "100")
		listing.GiftID = giftID
		state.active[giftID] = append(state.active[giftID], listing)
		if seen {
			bundle.Gifts = append(bundle.Gifts, gift)
			bundle.Listings = append(bundle.Listings, listing)
		}
	}
	for num := uint32(1); num <= 10; num++ {
		add(swept.GiftID, "TestBloom", num, num != 10)
		add(otherGiftID, "OtherBloom", num, num == 1)
	}
	return bundle, state
}

func eventIDs(evs []events.Event) []string {
	ids := make([]string, len(evs))
	for i, ev := range evs {
		ids[i] = ev.EventType + " " + ev.EventID
	}
	slices.Sort(ids)
	return ids
}

func TestApplyBackfillBundleMatchesTheWholeConversion(t *testing.T) {
	for _, missed := range []int{0, 1} {
		bundle, state := twoCollections()
		state.active[bundle.Collections[1].GiftID][9].MissedCount = missed
		var all []sources.Listing
		for _, set := range state.active {
			all = append(all, set...)
		}
		want, wantReport, err := BundleEvents(bundle, state.supply, all, bundleNow)
		if err != nil {
			t.Fatal(err)
		}
		sink := &recordingSink{}
		report, outcome, err := ApplyBackfillBundle(context.Background(), sink, bundle, state, bundleNow)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(eventIDs(sink.events), eventIDs(want)) {
			t.Fatalf("missed=%d: events differ\n got %v\nwant %v", missed, eventIDs(sink.events), eventIDs(want))
		}
		if outcome.Emitted != len(want) || report.Events != wantReport.Events || report.Gifts != wantReport.Gifts ||
			report.Collections != 2 || report.ListingsObserved != wantReport.ListingsObserved {
			t.Fatalf("missed=%d: counts %+v %+v want %+v", missed, report, outcome, wantReport)
		}
		// Each collection's listings are read once, only for that collection.
		if !slices.Equal(state.asked, []string{"5000000000000000001", otherGiftID}) {
			t.Fatalf("asked %v", state.asked)
		}
		// A listing leaves only on its second miss, and never from a partial sweep.
		if got := report.EventsByType["listing.removed"]; got != missed {
			t.Fatalf("missed=%d: removed %d", missed, got)
		}
		if report.EventsByType["catalog.original_observed"] != 1 {
			t.Fatalf("catalog written %d times", report.EventsByType["catalog.original_observed"])
		}
	}
}

func TestApplyBackfillBundleWritesNothingForABadBundle(t *testing.T) {
	bundle, state := twoCollections()
	bundle.Listings[len(bundle.Listings)-1].Slug = "OtherBloom-19" // a listing without its gift
	sink := &recordingSink{}
	if _, _, err := ApplyBackfillBundle(context.Background(), sink, bundle, state, bundleNow.Add(time.Second)); err == nil {
		t.Fatal("bad bundle applied")
	}
	if len(sink.events) != 0 || len(state.asked) != 0 {
		t.Fatalf("wrote %d events", len(sink.events))
	}
}

// The switch lets a complete sweep record misses past the 20% guard; removal
// still takes a second miss, and a partial sweep still changes nothing.
func TestApplyBackfillBundleGuardSwitch(t *testing.T) {
	for _, c := range []struct {
		name                          string
		off                           bool
		missed                        int
		refreshed, removed, held, let int
	}{
		{"guard on", false, 0, 0, 0, 1, 0},
		{"guard on, missed before", false, 1, 0, 0, 1, 0},
		{"guard off, first miss", true, 0, 3, 0, 0, 1},
		{"guard off, second miss", true, 1, 0, 3, 0, 1},
	} {
		bundle, state := twoCollections()
		bundle.GuardOff = c.off
		swept := bundle.Collections[1].GiftID
		// The sweep misses 7, 8 and 10 of its ten listings: 30%.
		bundle.Listings = slices.DeleteFunc(bundle.Listings, func(l sources.Listing) bool {
			return l.GiftID == swept && (l.Num == 7 || l.Num == 8)
		})
		for _, i := range []int{6, 7, 9} {
			state.active[swept][i].MissedCount = c.missed
		}
		report, _, err := ApplyBackfillBundle(context.Background(), &recordingSink{}, bundle, state, bundleNow)
		if err != nil {
			t.Fatal(c.name, err)
		}
		if report.EventsByType["listing.price_changed"] != c.refreshed || report.EventsByType["listing.removed"] != c.removed ||
			report.MassMissGuardCollections != c.held || report.MassMissGuardOffCollections != c.let {
			t.Fatalf("%s: %+v", c.name, report)
		}
	}
}

func TestMassMissGuardOffRunsOut(t *testing.T) {
	for until, want := range map[string]bool{"": false, "2027-01-08T12:00:00Z": true, "2027-01-01T11:59:59Z": false} {
		if off, err := MassMissGuardOff(until, time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)); err != nil || off != want {
			t.Fatalf("%q: off=%v err=%v", until, off, err)
		}
	}
	if _, err := MassMissGuardOff("next week", time.Now()); err == nil {
		t.Fatal("accepted a date that does not parse")
	}
}
