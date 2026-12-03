package coverage

import (
	"reflect"
	"testing"
	"time"
)

func TestCoverageCountsDistinctInSupplyItems(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	report, err := Calculate(now, []Collection{
		{ID: "second", Issued: 3, KnownNums: []uint32{1, 1, 3, 0, 4}},
		{ID: "first", Issued: 1, KnownNums: []uint32{1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Totals.Known != 3 || report.Totals.Issued != 4 || report.Totals.GapCount != 1 || *report.Totals.CoverageRatio != 0.75 {
		t.Fatalf("incorrect coverage: %+v", report)
	}
	if report.Collections[0].ID != "first" {
		t.Fatal("nondeterministic collection order")
	}
	before := []uint32{3, 1, 3}
	input := append([]uint32(nil), before...)
	_, _ = Calculate(now, []Collection{{ID: "c", Issued: 3, KnownNums: input}})
	if !reflect.DeepEqual(input, before) {
		t.Fatal("mutated source observation")
	}
}

func TestUnknownUniverseIsNotComplete(t *testing.T) {
	now := time.Now()
	report, err := Calculate(now, nil)
	if err != nil || report.Totals.CoverageRatio != nil || report.Collections == nil {
		t.Fatalf("empty universe must have null coverage and [] collections: %+v, %v", report, err)
	}
	if _, err := Calculate(now, []Collection{{ID: "c"}, {ID: "c"}}); err == nil {
		t.Fatal("duplicate collection accepted")
	}
	if _, err := Calculate(time.Time{}, nil); err == nil {
		t.Fatal("missing watermark accepted")
	}
}
