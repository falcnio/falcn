package money

import (
	"strings"
	"testing"
	"time"
)

var fxNow = time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

func mustRate(t *testing.T, currency, perMajor string, observedAt time.Time) FxRate {
	t.Helper()
	r, err := NewFxRate(currency, perMajor, observedAt, "test-feed")
	if err != nil {
		t.Fatalf("NewFxRate(%q,%q): %v", currency, perMajor, err)
	}
	return r
}

func mustAmount(t *testing.T, currency, decimal string) Amount {
	t.Helper()
	a, err := Parse(currency, decimal)
	if err != nil {
		t.Fatalf("Parse(%q,%q): %v", currency, decimal, err)
	}
	return a
}

func TestConvertToUsdMicroExact(t *testing.T) {
	// 1250 GRAM at $1.95/GRAM = $2437.50. 1250 GRAM is 1250*10^9 nano;
	// 1_950_000 micro per major unit; 1250e9 * 1950000 / 10^9 = 2437500000.
	rate := mustRate(t, "GRAM", "1950000", fxNow.Add(-time.Second))
	got, ok := ConvertToUsdMicro(mustAmount(t, "GRAM", "1250"), rate, fxNow)
	if !ok || got.Currency() != USD || got.MinorUnits() != "2437500000" || got.Decimal() != "2437.500000" {
		t.Fatalf("gram convert: %+v ok=%v", got, ok)
	}

	// TON alias normalizes to GRAM on both sides.
	aliasRate := mustRate(t, "TON", "1950000", fxNow.Add(-time.Second))
	if aliasRate.Currency != Gram {
		t.Fatalf("TON rate currency=%q, want GRAM", aliasRate.Currency)
	}
	got, ok = ConvertToUsdMicro(mustAmount(t, "TON", "1250"), aliasRate, fxNow)
	if !ok || got.MinorUnits() != "2437500000" {
		t.Fatalf("alias convert: %+v ok=%v", got, ok)
	}

	// STARS scale 0: 140000 stars at $0.01/star (10000 micro) = $1400.
	starRate := mustRate(t, "STARS", "10000", fxNow.Add(-time.Minute))
	got, ok = ConvertToUsdMicro(mustAmount(t, "STARS", "140000"), starRate, fxNow)
	if !ok || got.MinorUnits() != "1400000000" || got.Decimal() != "1400.000000" {
		t.Fatalf("stars convert: %+v ok=%v", got, ok)
	}

	// Zero amount converts to zero USD when a fresh rate exists.
	got, ok = ConvertToUsdMicro(mustAmount(t, "GRAM", "0"), rate, fxNow)
	if !ok || !got.IsZero() {
		t.Fatalf("zero convert: %+v ok=%v", got, ok)
	}
}

func TestConvertToUsdMicroRoundingHalfEven(t *testing.T) {
	// 1 nano-GRAM (minor 1, scale 9): usd_micro = rate/10^9 exactly.
	// These pin round-half-to-even on exact ties and ordinary up/down
	// behaviour just beside a tie. No float is involved anywhere.
	nano := mustAmount(t, "GRAM", "0.000000001")
	cases := []struct {
		ratePerMajor string
		wantMinor    string
	}{
		{"499999999", "0"},      // 0.499999999 -> down
		{"500000000", "0"},      // 0.5 tie -> even (0)
		{"500000001", "1"},      // 0.500000001 -> up
		{"1500000000", "2"},     // 1.5 tie -> even (2)
		{"2500000000", "2"},     // 2.5 tie -> even (2, not 3)
		{"3500000000", "4"},     // 3.5 tie -> even (4)
		{"2000000000", "2"},     // exact
		{"123456789012", "123"}, // 123.456789012 -> down
	}
	for _, tc := range cases {
		rate := mustRate(t, "GRAM", tc.ratePerMajor, fxNow)
		got, ok := ConvertToUsdMicro(nano, rate, fxNow)
		if !ok || got.MinorUnits() != tc.wantMinor {
			t.Fatalf("rate %s: got %q ok=%v, want %s", tc.ratePerMajor, got.MinorUnits(), ok, tc.wantMinor)
		}
	}
}

func TestConvertToUsdMicroUsdIdentity(t *testing.T) {
	usd := mustAmount(t, "USD", "12.340000")
	// Identity holds with no rate at all: USD is defined as itself.
	got, ok := ConvertToUsdMicro(usd, FxRate{}, fxNow)
	if !ok || got != usd {
		t.Fatalf("usd identity (zero rate): %+v ok=%v", got, ok)
	}
	// ... and regardless of a bogus/stale rate's freshness.
	stale := FxRate{Currency: Gram, UsdMicroPerMajorUnit: "1", ObservedAt: fxNow.Add(-24 * time.Hour)}
	got, ok = ConvertToUsdMicro(usd, stale, fxNow)
	if !ok || got != usd {
		t.Fatalf("usd identity (stale rate): %+v ok=%v", got, ok)
	}
}

func TestConvertToUsdMicroUnavailable(t *testing.T) {
	amount := mustAmount(t, "GRAM", "10")
	fresh := mustRate(t, "GRAM", "2000000", fxNow.Add(-time.Second))

	cases := []struct {
		name   string
		amount Amount
		rate   FxRate
		asOf   time.Time
	}{
		{"zero rate value", amount, FxRate{}, fxNow},
		{"zero tick time", amount, FxRate{Currency: Gram, UsdMicroPerMajorUnit: "2000000"}, fxNow},
		{"future tick", amount, mustRate(t, "GRAM", "2000000", fxNow.Add(time.Second)), fxNow},
		{"stale tick", amount, mustRate(t, "GRAM", "2000000", fxNow.Add(-FxFreshnessTTL-time.Second)), fxNow},
		{"currency mismatch", amount, mustRate(t, "STARS", "2000000", fxNow.Add(-time.Second)), fxNow},
		{"zero rate", amount, FxRate{Currency: Gram, UsdMicroPerMajorUnit: "0", ObservedAt: fxNow}, fxNow},
		{"negative rate text", amount, FxRate{Currency: Gram, UsdMicroPerMajorUnit: "-5", ObservedAt: fxNow}, fxNow},
		{"padded rate text", amount, FxRate{Currency: Gram, UsdMicroPerMajorUnit: "02000000", ObservedAt: fxNow}, fxNow},
		{"fractional rate text", amount, FxRate{Currency: Gram, UsdMicroPerMajorUnit: "1.5", ObservedAt: fxNow}, fxNow},
		{"overlong rate text", amount, FxRate{Currency: Gram, UsdMicroPerMajorUnit: strings.Repeat("9", 39), ObservedAt: fxNow}, fxNow},
		{"zero asOf", amount, fresh, time.Time{}},
		{"uninitialized amount", Amount{}, fresh, fxNow},
	}
	for _, tc := range cases {
		if got, ok := ConvertToUsdMicro(tc.amount, tc.rate, tc.asOf); ok {
			t.Fatalf("%s: got %+v ok=true, want unavailable", tc.name, got)
		}
	}

	// Boundary: a tick exactly FxFreshnessTTL old is still fresh.
	boundary := mustRate(t, "GRAM", "2000000", fxNow.Add(-FxFreshnessTTL))
	if _, ok := ConvertToUsdMicro(amount, boundary, fxNow); !ok {
		t.Fatal("tick exactly at TTL boundary rejected, want fresh")
	}
	// One second inside the bound is fresh; the stale case above is TTL+1s.
	inside := mustRate(t, "GRAM", "2000000", fxNow.Add(-FxFreshnessTTL+time.Second))
	if _, ok := ConvertToUsdMicro(amount, inside, fxNow); !ok {
		t.Fatal("tick inside TTL rejected, want fresh")
	}
}

func TestConvertToUsdMicroOverflowUnavailable(t *testing.T) {
	// STARS scale 0: 38-digit amount times a 10-digit rate needs 48 digits
	// -> unavailable, never wrapped/truncated.
	huge, err := FromMinor("STARS", strings.Repeat("9", 38))
	if err != nil {
		t.Fatal(err)
	}
	rate := mustRate(t, "STARS", "9999999999", fxNow)
	if got, ok := ConvertToUsdMicro(huge, rate, fxNow); ok {
		t.Fatalf("48-digit result accepted: %+v", got)
	}
	// Just inside the bound: 10^37 * 9 = 9*10^37 (38 digits) fits.
	big, err := FromMinor("STARS", "1"+strings.Repeat("0", 37))
	if err != nil {
		t.Fatal(err)
	}
	nineRate := mustRate(t, "STARS", "9", fxNow)
	got, ok := ConvertToUsdMicro(big, nineRate, fxNow)
	if !ok || got.MinorUnits() != "9"+strings.Repeat("0", 37) {
		t.Fatalf("38-digit result: %q ok=%v", got.MinorUnits(), ok)
	}
	// GRAM at the bound: the maximum 38-digit nano amount at $1.000000/GRAM
	// (10^9 micro per major) divides back to the same 38 digits.
	maxGram, err := FromMinor("GRAM", strings.Repeat("9", 38))
	if err != nil {
		t.Fatal(err)
	}
	oneDollar := mustRate(t, "GRAM", "1000000000", fxNow)
	got, ok = ConvertToUsdMicro(maxGram, oneDollar, fxNow)
	if !ok || got.MinorUnits() != strings.Repeat("9", 38) {
		t.Fatalf("max gram at $1: %q ok=%v", got.MinorUnits(), ok)
	}
	// ... but at $2 it needs 39 digits -> unavailable.
	twoDollar := mustRate(t, "GRAM", "2000000000", fxNow)
	if got, ok := ConvertToUsdMicro(maxGram, twoDollar, fxNow); ok {
		t.Fatalf("39-digit gram result accepted: %+v", got)
	}
}

func TestNewFxRateValidation(t *testing.T) {
	for _, tc := range []struct {
		name       string
		currency   string
		perMajor   string
		observedAt time.Time
		source     string
		wantErr    bool
	}{
		{"gram", "GRAM", "1950000", fxNow, "feed-a", false},
		{"ton alias", "TON", "1950000", fxNow, "feed-a", false},
		{"lowercase", "gram", "1950000", fxNow, "feed-a", false},
		{"stars one micro", "STARS", "1", fxNow, "feed-a", false},
		{"max digits", "GRAM", strings.Repeat("9", 38), fxNow, "feed-a", false},
		{"usd rejected", "USD", "1000000", fxNow, "feed-a", true},
		{"unknown currency", "BTC", "1000000", fxNow, "feed-a", true},
		{"empty currency", "", "1000000", fxNow, "feed-a", true},
		{"zero rate", "GRAM", "0", fxNow, "feed-a", true},
		{"negative rate", "GRAM", "-1", fxNow, "feed-a", true},
		{"fractional rate", "GRAM", "1.95", fxNow, "feed-a", true},
		{"padded rate", "GRAM", "01950000", fxNow, "feed-a", true},
		{"empty rate", "GRAM", "", fxNow, "feed-a", true},
		{"39 digit rate", "GRAM", strings.Repeat("9", 39), fxNow, "feed-a", true},
		{"zero observed", "GRAM", "1950000", time.Time{}, "feed-a", true},
		{"empty source", "GRAM", "1950000", fxNow, "", true},
		{"blank source", "GRAM", "1950000", fxNow, "  ", true},
	} {
		_, err := NewFxRate(tc.currency, tc.perMajor, tc.observedAt, tc.source)
		if tc.wantErr && err == nil {
			t.Fatalf("%s: accepted, want error", tc.name)
		}
		if !tc.wantErr && err != nil {
			t.Fatalf("%s: rejected: %v", tc.name, err)
		}
	}
}
