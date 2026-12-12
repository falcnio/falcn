package completeness

import (
	"reflect"
	"testing"
	"time"
)

func u32p(v uint32) *uint32 { return &v }
func strp(v string) *string { return &v }

var testNow = time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)

func TestGapsAndMintPriority(t *testing.T) {
	plan, err := Compute(testNow, []Collection{
		{GiftID: "200", SlugPrefix: strp("Beta"), Issued: u32p(5), PreviousIssued: u32p(3), KnownNums: []uint32{1, 2}},
		{GiftID: "100", SlugPrefix: strp("Alpha"), Issued: u32p(4), KnownNums: []uint32{2, 2, 9, 0}},
	}, nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	// Beta gaps: 3 (backfill, <= previous 3) and 4,5 (mints).
	// Alpha gaps: 1,3,4 (no baseline, all backfill; num 9 out of
	// supply and the duplicate 2 count once).
	if plan.Gaps != 6 {
		t.Fatalf("gaps = %d, want 6: %+v", plan.Gaps, plan)
	}
	want := []WorkItem{
		{GiftID: "200", Num: 4, Slug: strp("Beta-4"), Priority: PriorityMint},
		{GiftID: "200", Num: 5, Slug: strp("Beta-5"), Priority: PriorityMint},
		{GiftID: "100", Num: 1, Slug: strp("Alpha-1"), Priority: PriorityBackfill},
		{GiftID: "100", Num: 3, Slug: strp("Alpha-3"), Priority: PriorityBackfill},
		{GiftID: "100", Num: 4, Slug: strp("Alpha-4"), Priority: PriorityBackfill},
		{GiftID: "200", Num: 3, Slug: strp("Beta-3"), Priority: PriorityBackfill},
	}
	if !reflect.DeepEqual(plan.Work, want) {
		t.Fatalf("work mismatch:\n got %+v\nwant %+v", plan.Work, want)
	}
	if len(plan.Skipped) != 0 || len(plan.Incidents) != 0 || plan.Deferred != 0 {
		t.Fatalf("unexpected side channels: %+v", plan)
	}
}

func TestLimitBoundsWorkAcrossPriorities(t *testing.T) {
	plan, err := Compute(testNow, []Collection{
		{GiftID: "100", Issued: u32p(10), PreviousIssued: u32p(4), KnownNums: []uint32{1}},
	}, nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	// Mints 5..10 win the whole budget; backfill 2..4 waits.
	if len(plan.Work) != 2 || plan.Work[0].Num != 5 || plan.Work[0].Priority != PriorityMint {
		t.Fatalf("limit did not prefer mints: %+v", plan.Work)
	}
	if plan.Gaps != 9 {
		t.Fatalf("gaps = %d, want 9 (limit must not shrink the count)", plan.Gaps)
	}
	if plan.Work[0].Slug != nil {
		t.Fatalf("unobserved prefix must leave slug nil, got %q", *plan.Work[0].Slug)
	}
}

func TestNullDenominatorSkippedAndInputsNotMutated(t *testing.T) {
	known := []uint32{3, 1, 3}
	plan, err := Compute(testNow, []Collection{
		{GiftID: "100", KnownNums: []uint32{1, 2}},
		{GiftID: "200", SlugPrefix: strp("Beta"), Issued: u32p(3), KnownNums: known},
		{GiftID: "300", Issued: u32p(0)},
	}, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Skipped) != 1 || plan.Skipped[0].GiftID != "100" || plan.Skipped[0].Reason != "denominator_unavailable" {
		t.Fatalf("skipped = %+v", plan.Skipped)
	}
	// Only Beta-2 is missing; observed zero issued is complete.
	if plan.Gaps != 1 || len(plan.Work) != 1 || *plan.Work[0].Slug != "Beta-2" {
		t.Fatalf("plan = %+v", plan)
	}
	if !reflect.DeepEqual(known, []uint32{3, 1, 3}) {
		t.Fatal("mutated caller KnownNums")
	}
}

func TestAbsentRetryScheduleAndIncident(t *testing.T) {
	c := Collection{GiftID: "100", SlugPrefix: strp("Alpha"), Issued: u32p(6), KnownNums: []uint32{1}}
	at := func(num uint32, failures int, ago time.Duration) AbsentAttempt {
		return AbsentAttempt{GiftID: "100", Num: num, Failures: failures, LastFailedAt: testNow.Add(-ago)}
	}
	plan, err := Compute(testNow, []Collection{c}, []AbsentAttempt{
		at(2, 1, 30*time.Second), // inside 1 min: deferred
		at(3, 1, 2*time.Minute),  // past 1 min: eligible again
		at(4, 2, 9*time.Minute),  // inside 10 min: deferred
		at(5, 3, 2*time.Hour),    // past final 1 h delay: incident
		at(6, 3, 30*time.Minute), // final delay not waited out: deferred
		at(1, 3, 2*time.Hour),    // known now: superseded, no incident
	}, 100)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Deferred != 3 {
		t.Fatalf("deferred = %d, want 3: %+v", plan.Deferred, plan)
	}
	if len(plan.Incidents) != 1 || plan.Incidents[0].Num != 5 || plan.Incidents[0].Reason != "COVERAGE_GAP" ||
		plan.Incidents[0].Slug == nil || *plan.Incidents[0].Slug != "Alpha-5" {
		t.Fatalf("incidents = %+v", plan.Incidents)
	}
	if len(plan.Work) != 1 || plan.Work[0].Num != 3 {
		t.Fatalf("only the elapsed retry should be work: %+v", plan.Work)
	}
	if plan.Gaps != 5 {
		t.Fatalf("gaps = %d, want 5 (deferred and incident numbers are still gaps)", plan.Gaps)
	}
}

func TestInvalidSnapshotsFailClosed(t *testing.T) {
	cases := []struct {
		name        string
		collections []Collection
		attempts    []AbsentAttempt
		limit       int
	}{
		{"zero limit", []Collection{{GiftID: "100", Issued: u32p(1)}}, nil, 0},
		{"duplicate collection", []Collection{{GiftID: "100"}, {GiftID: "100"}}, nil, 1},
		{"non canonical gift id", []Collection{{GiftID: "0100", Issued: u32p(1)}}, nil, 1},
		{"bad observed prefix", []Collection{{GiftID: "100", SlugPrefix: strp("has space"), Issued: u32p(1)}}, nil, 1},
		{"attempt for unknown collection", []Collection{{GiftID: "100", Issued: u32p(2)}},
			[]AbsentAttempt{{GiftID: "999", Num: 1, Failures: 1, LastFailedAt: testNow}}, 1},
		{"duplicate attempt", []Collection{{GiftID: "100", Issued: u32p(2)}},
			[]AbsentAttempt{
				{GiftID: "100", Num: 1, Failures: 1, LastFailedAt: testNow},
				{GiftID: "100", Num: 1, Failures: 1, LastFailedAt: testNow},
			}, 1},
		{"attempt in the future", []Collection{{GiftID: "100", Issued: u32p(2)}},
			[]AbsentAttempt{{GiftID: "100", Num: 1, Failures: 1, LastFailedAt: testNow.Add(time.Minute)}}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := Compute(testNow, tc.collections, tc.attempts, tc.limit); err == nil {
				t.Fatal("invalid snapshot accepted")
			}
		})
	}
	if _, err := Compute(time.Time{}, nil, nil, 1); err == nil {
		t.Fatal("missing watermark accepted")
	}
}
