package scheduler

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func testMetas() map[string]collectionMeta {
	return map[string]collectionMeta{
		"100": {giftID: "100", issued: u32p(5)},
		"200": {giftID: "200", issued: nil}, // denominator unavailable
		"300": {giftID: "300", issued: u32p(3)},
	}
}

// TestNumIntervalsFromNumsCoveragePredicate pins the pure derivation to
// the gateway coverage in-supply predicate (1 <= num <= issued, distinct).
func TestNumIntervalsFromNumsCoveragePredicate(t *testing.T) {
	cases := []struct {
		name   string
		nums   []uint32
		issued *uint32
		want   []NumInterval
	}{
		{"unsorted dup out-of-supply", []uint32{5, 1, 2, 2, 0, 6, 3}, u32p(5), []NumInterval{{1, 3}, {5, 5}}},
		{"nil denominator yields nothing", []uint32{1, 2}, nil, nil},
		{"zero issued yields nothing", []uint32{1}, u32p(0), nil},
		{"empty", nil, u32p(9), nil},
		{"all contiguous", []uint32{3, 1, 2}, u32p(3), []NumInterval{{1, 3}}},
	}
	for _, tc := range cases {
		if got := NumIntervalsFromNums(tc.nums, tc.issued); !reflect.DeepEqual(got, tc.want) {
			t.Fatalf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestBuildKnownFromIntervalRows exercises the pure builder the loader
// uses on SQL island rows, including adjacency merging (SQL islands are
// maximal, so merging is defensive) and exact expansion.
func TestBuildKnownFromIntervalRows(t *testing.T) {
	rows := []intervalRow{
		{GiftID: "100", Lo: 1, Hi: 2, Count: 2},
		{GiftID: "100", Lo: 3, Hi: 3, Count: 1}, // adjacent -> merges to [1,3]
		{GiftID: "100", Lo: 5, Hi: 5, Count: 1},
		{GiftID: "300", Lo: 2, Hi: 3, Count: 2},
	}
	built, err := buildKnownFromIntervalRows(testMetas(), rows, DBSnapshotConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := built.Intervals["100"], []NumInterval{{1, 3}, {5, 5}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("intervals 100 = %v, want %v", got, want)
	}
	if got, want := built.KnownNums["100"], []uint32{1, 2, 3, 5}; !reflect.DeepEqual(got, want) {
		t.Fatalf("known 100 = %v, want %v", got, want)
	}
	if got, want := built.KnownNums["300"], []uint32{2, 3}; !reflect.DeepEqual(got, want) {
		t.Fatalf("known 300 = %v, want %v", got, want)
	}
	if built.TotalKnown != 6 || built.KnownCount["200"] != 0 {
		t.Fatalf("counts total=%d 200=%d", built.TotalKnown, built.KnownCount["200"])
	}
	// Cross-check against the raw-nums oracle: same semantics both ways.
	oracle := NumIntervalsFromNums([]uint32{5, 3, 1, 2, 2, 9, 0}, u32p(5))
	if !reflect.DeepEqual(oracle, built.Intervals["100"]) {
		t.Fatalf("oracle %v != builder %v", oracle, built.Intervals["100"])
	}
}

func TestBuildKnownFromIntervalRowsRejectsCorruption(t *testing.T) {
	cases := []struct {
		name string
		rows []intervalRow
	}{
		{"hi beyond issued", []intervalRow{{GiftID: "100", Lo: 4, Hi: 6, Count: 3}}},
		{"lo below 1", []intervalRow{{GiftID: "100", Lo: 0, Hi: 1, Count: 2}}},
		{"count mismatch", []intervalRow{{GiftID: "100", Lo: 1, Hi: 3, Count: 2}}},
		{"overlap", []intervalRow{{GiftID: "100", Lo: 1, Hi: 3, Count: 3}, {GiftID: "100", Lo: 3, Hi: 4, Count: 2}}},
		{"out of order", []intervalRow{{GiftID: "100", Lo: 3, Hi: 4, Count: 2}, {GiftID: "100", Lo: 1, Hi: 2, Count: 2}}},
		{"unknown gift", []intervalRow{{GiftID: "999", Lo: 1, Hi: 1, Count: 1}}},
		{"nil denominator with rows", []intervalRow{{GiftID: "200", Lo: 1, Hi: 1, Count: 1}}},
	}
	for _, tc := range cases {
		if _, err := buildKnownFromIntervalRows(testMetas(), tc.rows, DBSnapshotConfig{}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: err = %v, want ErrInvalid", tc.name, err)
		}
	}
	// Caps fail closed as ErrSnapshotTooLarge, never truncate.
	perCollection := DBSnapshotConfig{MaxKnownNumsPerCollection: 2}
	few := []intervalRow{{GiftID: "100", Lo: 1, Hi: 3, Count: 3}}
	if _, err := buildKnownFromIntervalRows(testMetas(), few, perCollection); !errors.Is(err, ErrSnapshotTooLarge) {
		t.Fatalf("per-collection cap err = %v, want ErrSnapshotTooLarge", err)
	}
	total := DBSnapshotConfig{MaxKnownNumsTotal: 4}
	more := []intervalRow{
		{GiftID: "100", Lo: 1, Hi: 3, Count: 3},
		{GiftID: "300", Lo: 1, Hi: 2, Count: 2},
	}
	if _, err := buildKnownFromIntervalRows(testMetas(), more, total); !errors.Is(err, ErrSnapshotTooLarge) {
		t.Fatalf("total cap err = %v, want ErrSnapshotTooLarge", err)
	}
}

func TestPreviousListingFromRowClassification(t *testing.T) {
	confirmed := testNow
	base := previousListingRow{
		GiftID: 5000000000000000001, Slug: "FixtureBloom-1", Num: 1,
		MarketID: 1, CurrencyID: 1, PriceNative: "100",
		ListedAt: testNow.Add(-24 * time.Hour), ChangedAt: testNow.Add(-time.Hour), ConfirmedAt: confirmed,
	}
	tg, kind, skip, err := previousListingFromRow(base)
	if err != nil || skip || kind != "telegram" {
		t.Fatalf("telegram row: kind=%q skip=%v err=%v", kind, skip, err)
	}
	if tg.Meta.Source != "telegram" || tg.Meta.Provider != "telegram" || tg.Market != "telegram" ||
		tg.Currency != "STARS" || !tg.Meta.ObservedAt.Equal(confirmed) {
		t.Fatalf("telegram listing = %+v", tg)
	}
	if err := tg.Validate(testNow); err != nil {
		t.Fatalf("reconstructed telegram listing invalid: %v", err)
	}

	tonRow := base
	tonRow.MarketID, tonRow.CurrencyID = 3, 2
	tonRow.Slug, tonRow.PriceNative = "TonBloom-1", "1500000000"
	ton, kind, skip, err := previousListingFromRow(tonRow)
	if err != nil || skip || kind != "ton" {
		t.Fatalf("ton row: kind=%q skip=%v err=%v", kind, skip, err)
	}
	if ton.Meta.Source != "ton" || ton.Meta.Provider != "toncenter" || ton.Market != "getgems" || ton.Currency != "GRAM" {
		t.Fatalf("ton listing = %+v", ton)
	}
	if err := ton.Validate(testNow); err != nil {
		t.Fatalf("reconstructed ton listing invalid: %v", err)
	}

	for _, marketID := range []int{4, 5, 6} { // mrkt/portals/tonnel: counted+skipped
		row := base
		row.MarketID = marketID
		if _, _, skip, err := previousListingFromRow(row); err != nil || !skip {
			t.Fatalf("market %d: skip=%v err=%v, want counted skip", marketID, skip, err)
		}
	}
	for _, tc := range []struct {
		name   string
		mutate func(*previousListingRow)
	}{
		{"unknown market", func(r *previousListingRow) { r.MarketID = 99 }},
		{"unknown currency", func(r *previousListingRow) { r.CurrencyID = 7 }},
		{"changed after confirmed", func(r *previousListingRow) { r.ChangedAt = confirmed.Add(time.Hour) }},
		{"bad num", func(r *previousListingRow) { r.Num = 0 }},
		{"slug num mismatch", func(r *previousListingRow) { r.Slug = "FixtureBloom-2" }},
	} {
		row := base
		tc.mutate(&row)
		if _, _, skip, err := previousListingFromRow(row); !errors.Is(err, ErrInvalid) || skip {
			t.Fatalf("%s: skip=%v err=%v, want ErrInvalid", tc.name, skip, err)
		}
	}
}

func TestPostgresSnapshotSourceWiringValidation(t *testing.T) {
	if _, err := NewPostgresSnapshotSource(nil, DBSnapshotConfig{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil db err = %v", err)
	}
	if _, err := NewPostgresSnapshotSourceFromDSN(context.Background(), "", DBSnapshotConfig{}); !errors.Is(err, ErrDatabaseConfig) {
		t.Fatalf("blank dsn err = %v, want ErrDatabaseConfig", err)
	}
	cfg := DBSnapshotConfig{MaxKnownNumsTotal: -1}
	if err := cfg.Validate(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("negative cap validate err = %v", err)
	}
	// Zero config defaults are all positive and bounded.
	d := DBSnapshotConfig{}.withDefaults()
	if d.MaxKnownNumsPerCollection <= 0 || d.MaxKnownNumsTotal <= 0 || d.MaxPreviousListings <= 0 || d.QueryTimeout <= 0 {
		t.Fatalf("defaults = %+v", d)
	}
}
