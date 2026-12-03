package freshness

import (
	"testing"
	"time"
)

func TestFreshnessBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		age  time.Duration
		want State
	}{
		{5 * time.Second, Fresh}, {5*time.Second + time.Millisecond, Delayed},
		{25 * time.Second, Delayed}, {25*time.Second + time.Millisecond, Stale},
	} {
		got, err := Assess(now, now.Add(-tc.age), 5*time.Second, "chain", true)
		if err != nil || got.State != tc.want || *got.AgeMS != tc.age.Milliseconds() {
			t.Fatalf("%+v, %v", got, err)
		}
	}
	got, err := Assess(now, time.Time{}, time.Second, "telegram", true)
	if err != nil || got.State != Unavailable || got.AgeMS != nil {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := Assess(now, now.Add(time.Second), time.Second, "chain", true); err == nil {
		t.Fatal("accepted future observation")
	}
}
