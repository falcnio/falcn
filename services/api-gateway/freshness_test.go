package gateway

import (
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/freshness"
)

// assessFreshness is the plan 13.5 classifier wired into item/listing
// responses: within target fresh, beyond target delayed, beyond 5x
// stale, and anything unusable unavailable — never fresh.
func TestAssessFreshness(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name     string
		observed time.Time
		target   time.Duration
		want     freshness.State
		wantAge  bool
	}{
		{"fresh within target", now.Add(-10 * time.Second), 15 * time.Second, freshness.Fresh, true},
		{"delayed beyond target", now.Add(-60 * time.Second), 15 * time.Second, freshness.Delayed, true},
		{"stale beyond 5x", now.Add(-90 * time.Second), 15 * time.Second, freshness.Stale, true},
		{"future observation unavailable", now.Add(time.Second), 15 * time.Second, freshness.Unavailable, false},
		{"zero observation unavailable", time.Time{}, 15 * time.Second, freshness.Unavailable, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := assessFreshness(now, tc.observed, tc.target)
			if got == nil || got.State != tc.want {
				t.Fatalf("state=%+v, want %s", got, tc.want)
			}
			if tc.wantAge && got.AgeMS == nil {
				t.Fatalf("age_ms missing for %s", tc.want)
			}
			if !tc.wantAge && got.AgeMS != nil {
				t.Fatalf("age_ms=%d for unavailable, want nil", *got.AgeMS)
			}
		})
	}
}
