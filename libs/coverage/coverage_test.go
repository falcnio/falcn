package coverage

import (
	"reflect"
	"testing"
	"time"
)

func u32p(v uint32) *uint32 { return &v }

func TestCoverageCountsDistinctInSupplyItems(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	report, err := Calculate(now, []Collection{
		{ID: "second", Issued: u32p(3), KnownNums: []uint32{1, 1, 3, 0, 4}},
		{ID: "first", Issued: u32p(1), KnownNums: []uint32{1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if *report.Totals.Known != 3 || *report.Totals.Issued != 4 || *report.Totals.GapCount != 1 || *report.Totals.CoverageRatio != 0.75 {
		t.Fatalf("incorrect coverage: %+v", report)
	}
	if report.Collections[0].ID != "first" {
		t.Fatal("nondeterministic collection order")
	}
	before := []uint32{3, 1, 3}
	input := append([]uint32(nil), before...)
	_, _ = Calculate(now, []Collection{{ID: "c", Issued: u32p(3), KnownNums: input}})
	if !reflect.DeepEqual(input, before) {
		t.Fatal("mutated source observation")
	}
}

func TestUnknownUniverseIsNotComplete(t *testing.T) {
	now := time.Now()
	report, err := Calculate(now, nil)
	if err != nil || report.Totals.CoverageRatio != nil || report.Totals.Issued != nil || report.Collections == nil {
		t.Fatalf("empty universe must have null coverage and [] collections: %+v, %v", report, err)
	}
	if _, err := Calculate(now, []Collection{{ID: "c"}, {ID: "c"}}); err == nil {
		t.Fatal("duplicate collection accepted")
	}
	if _, err := Calculate(time.Time{}, nil); err == nil {
		t.Fatal("missing watermark accepted")
	}
}

func TestUnavailableDenominatorStaysNull(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	report, err := Calculate(now, []Collection{
		{ID: "known", Issued: u32p(10), KnownNums: []uint32{1, 2}},
		{ID: "unknown", Issued: nil, KnownNums: []uint32{1, 2, 3}},
	})
	if err != nil {
		t.Fatal(err)
	}
	unknown := report.Collections[1]
	if unknown.ID != "unknown" || unknown.Issued != nil || unknown.Known != nil || unknown.GapCount != nil || unknown.CoverageRatio != nil {
		t.Fatalf("null denominator fabricated counts: %+v", unknown)
	}
	if report.Totals.Issued != nil || report.Totals.Known != nil || report.Totals.Collections != 2 {
		t.Fatalf("incomplete totals must stay null: %+v", report.Totals)
	}
	// Observed zero denominator is complete with null ratio, not unknown.
	zero, err := Calculate(now, []Collection{{ID: "z", Issued: u32p(0)}})
	if err != nil || zero.Totals.Issued == nil || *zero.Totals.Issued != 0 || zero.Totals.CoverageRatio != nil {
		t.Fatalf("observed zero mishandled: %+v err=%v", zero.Totals, err)
	}
}
