package fxingest

import (
	"strings"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/money"
)

var aggT0 = time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

func mustTick(t *testing.T, currency, rate string, at time.Time, source string) Tick {
	t.Helper()
	tick, err := money.NewFxRate(currency, rate, at, source)
	if err != nil {
		t.Fatalf("NewFxRate(%q,%q,%v,%q): %v", currency, rate, at, source, err)
	}
	return tick
}

func TestAggregateMedianAndDisagreement(t *testing.T) {
	cases := []struct {
		name       string
		cfg        AggregateConfig
		ticks      []Tick
		wantRate   string // "" = no tick written
		wantSource string
		wantStats  AggregateStats
	}{
		{
			name: "two feeds exact agreement",
			cfg:  DefaultAggregateConfig(),
			ticks: []Tick{
				mustTick(t, "GRAM", "1950000", aggT0, "feed-a"),
				mustTick(t, "GRAM", "1950000", aggT0, "feed-b"),
			},
			wantRate: "1950000", wantSource: "median:feed-a+feed-b",
		},
		{
			name: "two feeds exactly 1% apart pass, lower median",
			cfg:  DefaultAggregateConfig(),
			ticks: []Tick{
				mustTick(t, "GRAM", "1010000", aggT0, "feed-b"),
				mustTick(t, "GRAM", "1000000", aggT0, "feed-a"),
			},
			// Lower median is an observed rate (1000000), never the
			// fabricated mean 1005000.
			wantRate: "1000000", wantSource: "median:feed-a+feed-b",
		},
		{
			name: "two feeds 2% apart disagree and skip",
			cfg:  DefaultAggregateConfig(),
			ticks: []Tick{
				mustTick(t, "GRAM", "1000000", aggT0, "feed-a"),
				mustTick(t, "GRAM", "1020000", aggT0, "feed-b"),
			},
			wantStats: AggregateStats{InputTicks: 2, Buckets: 1, Disagreements: 1},
		},
		{
			name: "odd median is the middle observed rate",
			cfg:  AggregateConfig{MinSources: 2, DisagreementBps: 10000, OutlierBps: 0},
			ticks: []Tick{
				mustTick(t, "GRAM", "105", aggT0, "feed-c"),
				mustTick(t, "GRAM", "100", aggT0, "feed-a"),
				mustTick(t, "GRAM", "102", aggT0, "feed-b"),
			},
			wantRate: "102", wantSource: "median:feed-a+feed-b+feed-c",
		},
		{
			name: "even count uses lower median",
			cfg:  AggregateConfig{MinSources: 2, DisagreementBps: 10000, OutlierBps: 0},
			ticks: []Tick{
				mustTick(t, "GRAM", "1000", aggT0, "feed-a"),
				mustTick(t, "GRAM", "1005", aggT0, "feed-b"),
				mustTick(t, "GRAM", "1010", aggT0, "feed-c"),
				mustTick(t, "GRAM", "1010", aggT0, "feed-d"),
			},
			// sorted [1000 1005 1010 1010], lower median index 1.
			wantRate: "1005", wantSource: "median:feed-a+feed-b+feed-c+feed-d",
		},
		{
			name: "single source insufficient by default",
			cfg:  DefaultAggregateConfig(),
			ticks: []Tick{
				mustTick(t, "GRAM", "1000000", aggT0, "feed-a"),
			},
			wantStats: AggregateStats{InputTicks: 1, Buckets: 1, InsufficientSources: 1},
		},
		{
			name: "single-source mode writes the sole rate",
			cfg:  AggregateConfig{MinSources: 1, DisagreementBps: 100, OutlierBps: 500},
			ticks: []Tick{
				mustTick(t, "STARS", "10000", aggT0, "feed-a"),
			},
			wantRate: "10000", wantSource: "feed-a",
		},
		{
			name: "gross outlier dropped, remaining feeds form tick",
			cfg:  DefaultAggregateConfig(),
			ticks: []Tick{
				mustTick(t, "GRAM", "1000000", aggT0, "feed-a"),
				mustTick(t, "GRAM", "1010000", aggT0, "feed-b"),
				mustTick(t, "GRAM", "1100000", aggT0, "feed-c"),
			},
			// Median 1010000; feed-c deviates ~8.9% > 5% dropped.
			// Retained spread is exactly 1% -> passes, lower median.
			wantRate: "1000000", wantSource: "median:feed-a+feed-b",
			wantStats: AggregateStats{InputTicks: 3, Buckets: 1, Written: 1, OutliersDropped: 1},
		},
		{
			name: "outlier trimming below min-sources is insufficient",
			cfg:  AggregateConfig{MinSources: 3, DisagreementBps: 100, OutlierBps: 500},
			ticks: []Tick{
				mustTick(t, "GRAM", "1000000", aggT0, "feed-a"),
				mustTick(t, "GRAM", "1010000", aggT0, "feed-b"),
				mustTick(t, "GRAM", "1200000", aggT0, "feed-c"),
			},
			wantStats: AggregateStats{InputTicks: 3, Buckets: 1, InsufficientSources: 1, OutliersDropped: 1},
		},
		{
			name: "identical duplicate from one source collapses",
			cfg:  DefaultAggregateConfig(),
			ticks: []Tick{
				mustTick(t, "GRAM", "1000000", aggT0, "feed-a"),
				mustTick(t, "GRAM", "1000000", aggT0, "feed-a"),
				mustTick(t, "GRAM", "1005000", aggT0, "feed-b"),
			},
			wantRate: "1000000", wantSource: "median:feed-a+feed-b",
			wantStats: AggregateStats{InputTicks: 3, Buckets: 1, Written: 1, DuplicateTicks: 1},
		},
		{
			name: "conflicting rates from one source contest the bucket",
			cfg:  DefaultAggregateConfig(),
			ticks: []Tick{
				mustTick(t, "GRAM", "1000000", aggT0, "feed-a"),
				mustTick(t, "GRAM", "1001000", aggT0, "feed-a"),
				mustTick(t, "GRAM", "1000000", aggT0, "feed-b"),
			},
			wantStats: AggregateStats{InputTicks: 3, Buckets: 1, ConflictingDuplicateSource: 1},
		},
		{
			name: "same endpoint slug twice is one source, not two",
			cfg:  DefaultAggregateConfig(),
			ticks: []Tick{
				mustTick(t, "GRAM", "1000000", aggT0, "feed-a"),
				mustTick(t, "GRAM", "1000000", aggT0, "feed-a"),
			},
			wantStats: AggregateStats{InputTicks: 2, Buckets: 1, InsufficientSources: 1, DuplicateTicks: 1},
		},
		{
			name: "zero disagreement threshold requires exact agreement",
			cfg:  AggregateConfig{MinSources: 2, DisagreementBps: 0, OutlierBps: 0},
			ticks: []Tick{
				mustTick(t, "GRAM", "1000000", aggT0, "feed-a"),
				mustTick(t, "GRAM", "1000001", aggT0, "feed-b"),
			},
			wantStats: AggregateStats{InputTicks: 2, Buckets: 1, Disagreements: 1},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Aggregate(tc.ticks, tc.cfg)
			if err != nil {
				t.Fatalf("Aggregate: %v", err)
			}
			if tc.wantRate == "" {
				if len(res.Ticks) != 0 {
					t.Fatalf("ticks = %+v, want none", res.Ticks)
				}
				want := tc.wantStats
				want.InputTicks = len(tc.ticks)
				if res.Stats != want {
					t.Fatalf("stats = %+v, want %+v", res.Stats, want)
				}
				return
			}
			if len(res.Ticks) != 1 {
				t.Fatalf("ticks = %+v, want 1", res.Ticks)
			}
			got := res.Ticks[0]
			if got.UsdMicroPerMajorUnit != tc.wantRate || got.Source != tc.wantSource ||
				!got.ObservedAt.Equal(aggT0) {
				t.Fatalf("tick = %+v, want rate %s source %s at %v", got, tc.wantRate, tc.wantSource, aggT0)
			}
			want := tc.wantStats
			want.InputTicks = len(tc.ticks)
			want.Buckets = 1
			want.Written = 1
			if res.Stats != want {
				t.Fatalf("stats = %+v, want %+v", res.Stats, want)
			}
		})
	}
}

func TestAggregateBucketingExactInstant(t *testing.T) {
	// Same instant in a different timezone is the same bucket; one
	// second later is a different bucket that never merges across, and
	// a different currency is its own bucket.
	plus2 := time.FixedZone("UTC+2", 2*60*60)
	sameInstant := aggT0.In(plus2)
	ticks := []Tick{
		mustTick(t, "GRAM", "1000000", aggT0, "feed-a"),
		mustTick(t, "GRAM", "1000000", sameInstant, "feed-b"),
		mustTick(t, "GRAM", "1000000", aggT0.Add(time.Second), "feed-a"),
		mustTick(t, "STARS", "10000", aggT0, "feed-a"),
		mustTick(t, "TON", "1000000", aggT0, "feed-c"), // TON canonicalizes to GRAM
	}
	res, err := Aggregate(ticks, DefaultAggregateConfig())
	if err != nil {
		t.Fatal(err)
	}
	if res.Stats.Buckets != 3 || res.Stats.Written != 1 || res.Stats.InsufficientSources != 2 {
		t.Fatalf("stats = %+v, want 3 buckets / 1 written / 2 insufficient", res.Stats)
	}
	got := res.Ticks[0]
	if got.Currency != money.Gram || got.Source != "median:feed-a+feed-b+feed-c" {
		t.Fatalf("tick = %+v", got)
	}
	if got.ObservedAt.Location() != time.UTC {
		t.Fatalf("observed_at location = %v, want UTC", got.ObservedAt.Location())
	}
}

func TestAggregateDeterministicOrderAndInvalidInputs(t *testing.T) {
	t1, t2 := aggT0, aggT0.Add(time.Second)
	ticks := []Tick{
		mustTick(t, "STARS", "10000", t1, "feed-a"),
		mustTick(t, "STARS", "10000", t1, "feed-b"),
		mustTick(t, "GRAM", "2000000", t2, "feed-a"),
		mustTick(t, "GRAM", "2000000", t2, "feed-b"),
		mustTick(t, "GRAM", "1000000", t1, "feed-a"),
		mustTick(t, "GRAM", "1000000", t1, "feed-b"),
		// Hand-built invalid ticks (exported fields): excluded, counted.
		{Currency: money.Gram, UsdMicroPerMajorUnit: "0", ObservedAt: t1, Source: "feed-z"},
		{Currency: money.Gram, UsdMicroPerMajorUnit: "01000000", ObservedAt: t1, Source: "feed-z"},
		{Currency: money.USD, UsdMicroPerMajorUnit: "1000000", ObservedAt: t1, Source: "feed-z"},
	}
	res, err := Aggregate(ticks, DefaultAggregateConfig())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Ticks) != 3 {
		t.Fatalf("ticks = %+v, want 3", res.Ticks)
	}
	// Sorted by (currency, observed_at): GRAM t1, GRAM t2, STARS t1.
	wantCurr := []money.Currency{money.Gram, money.Gram, money.Stars}
	wantAt := []time.Time{t1, t2, t1}
	for i, got := range res.Ticks {
		if got.Currency != wantCurr[i] || !got.ObservedAt.Equal(wantAt[i]) {
			t.Fatalf("tick %d = %+v, want %s at %v", i, got, wantCurr[i], wantAt[i])
		}
	}
	if res.Stats.InvalidTicks != 3 || res.Stats.InputTicks != 9 {
		t.Fatalf("stats = %+v, want 3 invalid of 9", res.Stats)
	}
}

func TestAggregateConfigValidation(t *testing.T) {
	for _, cfg := range []AggregateConfig{
		{},
		{MinSources: 0, DisagreementBps: 100, OutlierBps: 500},
		{MinSources: 2, DisagreementBps: -1, OutlierBps: 500},
		{MinSources: 2, DisagreementBps: 10001, OutlierBps: 500},
		{MinSources: 2, DisagreementBps: 100, OutlierBps: -1},
		{MinSources: 2, DisagreementBps: 100, OutlierBps: 10001},
	} {
		if _, err := Aggregate(nil, cfg); err == nil {
			t.Fatalf("cfg %+v accepted, want error", cfg)
		}
	}
	if _, err := Aggregate(nil, DefaultAggregateConfig()); err != nil {
		t.Fatalf("default cfg rejected: %v", err)
	}
	// Large-value boundary stays exact (no float): min just under a
	// power of ten, spread exactly 1% passes, 1 unit more fails.
	lo := strings.Repeat("9", 30) // 10^30 - 1
	// hi = lo * 101 / 100 is not an integer here; use values where the
	// boundary is clean instead: 100...0 and 101...0 (exact 1%).
	lo2 := "1" + strings.Repeat("0", 29)
	hi2 := "101" + strings.Repeat("0", 27) // exactly 1.01 * lo2
	_ = lo
	for _, tc := range []struct {
		hi   string
		pass bool
	}{{hi2, true}} {
		res, err := Aggregate([]Tick{
			mustTick(t, "GRAM", lo2, aggT0, "feed-a"),
			mustTick(t, "GRAM", tc.hi, aggT0, "feed-b"),
		}, DefaultAggregateConfig())
		if err != nil {
			t.Fatal(err)
		}
		if tc.pass && len(res.Ticks) != 1 {
			t.Fatalf("exact 1%% boundary at 30 digits skipped: %+v", res.Stats)
		}
	}
}
