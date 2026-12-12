package resalepoll

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

var observed = time.Date(2026, 12, 1, 0, 0, 10, 0, time.UTC)

const giftID = "5000000000000000001"

func listing(num uint32, price string) sources.Listing {
	return sources.Listing{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: giftID,
		Slug:   fmt.Sprintf("FixtureBloom-%d", num), Num: num, Market: "telegram", Currency: "STARS", PriceNative: price,
		ListedAt:       observed.Add(-time.Hour),
		PriceChangedAt: observed.Add(-time.Minute),
	}
}

type fakeSource struct {
	pages map[string]Page
	errAt string
	calls int
}

func (f *fakeSource) ResalePage(_ context.Context, id, offset string, _ int) (Page, error) {
	f.calls++
	if f.errAt != "" && f.errAt == offset {
		return Page{}, errors.New("source down")
	}
	if id != giftID {
		return Page{}, errors.New("wrong gift")
	}
	page, ok := f.pages[offset]
	if !ok {
		return Page{}, fmt.Errorf("no page at offset %q", offset)
	}
	return page, nil
}

func TestCompleteSweepEmitsRemovals(t *testing.T) {
	previous := []sources.Listing{listing(1, "100"), listing(2, "200"), listing(3, "300")}
	src := &fakeSource{pages: map[string]Page{
		"": {Listings: []sources.Listing{listing(2, "250"), listing(4, "400")}, NextOffset: "p2", HasMore: true},
		// listing 1 unchanged now appears; listing 3 gone for good.
		"p2": {Listings: []sources.Listing{listing(1, "100")}},
	}}
	res, err := Sweep(context.Background(), src, giftID, previous, 2, DefaultUnchangedThreshold, 10)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Complete || res.Pages != 2 || len(res.Observed) != 3 {
		t.Fatalf("result = %+v", res)
	}
	// Diff order is slug order: -2 changed, -3 removed, -4 created.
	want := []string{"listing.price_changed", "listing.removed", "listing.created"}
	if len(res.Events) != len(want) {
		t.Fatalf("events = %+v", res.Events)
	}
	for i, w := range want {
		if res.Events[i].EventType != w {
			t.Errorf("event %d = %s, want %s", i, res.Events[i].EventType, w)
		}
	}
}

func TestEarlyTerminationSkipsRemovals(t *testing.T) {
	previous := []sources.Listing{listing(1, "100"), listing(2, "200"), listing(3, "300"), listing(4, "400")}
	// Most recent first: one new listing, then a run of unchanged
	// listings identical to previous. Threshold 2 stops the sweep
	// before listing 4 is even fetched; it must not be removed.
	src := &fakeSource{pages: map[string]Page{
		"":   {Listings: []sources.Listing{listing(9, "900"), listing(3, "300"), listing(2, "200")}, NextOffset: "p2", HasMore: true},
		"p2": {Listings: []sources.Listing{listing(1, "100"), listing(4, "400")}},
	}}
	res, err := Sweep(context.Background(), src, giftID, previous, 3, 2, 10)
	if err != nil {
		t.Fatal(err)
	}
	if res.Complete || res.Pages != 1 || src.calls != 1 {
		t.Fatalf("sweep did not terminate early: %+v calls=%d", res, src.calls)
	}
	if len(res.Events) != 1 || res.Events[0].EventType != "listing.created" {
		t.Fatalf("partial sweep may only create/change, got %+v", res.Events)
	}
}

func TestFailClosedCases(t *testing.T) {
	previous := []sources.Listing{listing(1, "100")}
	good := &fakeSource{pages: map[string]Page{"": {Listings: []sources.Listing{listing(1, "100")}}}}

	t.Run("wrong gift previous", func(t *testing.T) {
		bad := listing(2, "200")
		bad.GiftID = "999"
		if _, err := Sweep(context.Background(), good, giftID, []sources.Listing{bad}, 10, 20, 10); !errors.Is(err, ErrInvalid) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("wrong gift page", func(t *testing.T) {
		bad := listing(2, "200")
		bad.GiftID = "999"
		src := &fakeSource{pages: map[string]Page{"": {Listings: []sources.Listing{bad}}}}
		if _, err := Sweep(context.Background(), src, giftID, previous, 10, 20, 10); !errors.Is(err, ErrInvalid) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("offset does not advance", func(t *testing.T) {
		src := &fakeSource{pages: map[string]Page{
			"": {Listings: []sources.Listing{listing(2, "200")}, NextOffset: "", HasMore: true},
		}}
		if _, err := Sweep(context.Background(), src, giftID, previous, 10, 20, 10); !errors.Is(err, ErrInvalid) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("max pages exceeded", func(t *testing.T) {
		src := &fakeSource{pages: map[string]Page{
			"":   {Listings: []sources.Listing{listing(2, "200")}, NextOffset: "p2", HasMore: true},
			"p2": {Listings: []sources.Listing{listing(3, "300")}, NextOffset: "p3", HasMore: true},
			"p3": {Listings: []sources.Listing{listing(4, "400")}},
		}}
		if _, err := Sweep(context.Background(), src, giftID, previous, 1, 20, 2); !errors.Is(err, ErrInvalid) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("source error propagates", func(t *testing.T) {
		src := &fakeSource{pages: map[string]Page{}}
		if _, err := Sweep(context.Background(), src, giftID, previous, 10, 20, 10); err == nil || errors.Is(err, ErrInvalid) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("cancelled context", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := Sweep(ctx, good, giftID, previous, 10, 20, 10); !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("bad sizes", func(t *testing.T) {
		for _, tc := range [][3]int{{0, 20, 10}, {201, 20, 10}, {10, 0, 10}, {10, 20, 0}} {
			if _, err := Sweep(context.Background(), good, giftID, previous, tc[0], tc[1], tc[2]); !errors.Is(err, ErrInvalid) {
				t.Fatalf("sizes %v err = %v", tc, err)
			}
		}
	})
}
