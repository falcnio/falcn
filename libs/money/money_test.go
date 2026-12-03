package money

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExactAmounts(t *testing.T) {
	for _, tc := range []struct{ currency, input, minor, output string }{
		{"TON", "1250", "1250000000000", "1250.000000000"},
		{"GRAM", "0.000000001", "1", "0.000000001"},
		{"USD", "1190.75", "1190750000", "1190.750000"},
		{"STARS", "9007199254740993", "9007199254740993", "9007199254740993"},
		{"STARS", strings.Repeat("9", 38), strings.Repeat("9", 38), strings.Repeat("9", 38)},
		{"USD", "0", "0", "0.000000"},
	} {
		t.Run(tc.currency+tc.input, func(t *testing.T) {
			a, err := Parse(tc.currency, tc.input)
			if err != nil || a.MinorUnits() != tc.minor || a.Decimal() != tc.output {
				t.Fatalf("got %+v (%v), want %s / %s", a, err, tc.minor, tc.output)
			}
			data, err := json.Marshal(a)
			if err != nil {
				t.Fatal(err)
			}
			var restored Amount
			if err := json.Unmarshal(data, &restored); err != nil || a != restored {
				t.Fatalf("round trip: %s, %+v, %v", data, restored, err)
			}
		})
	}
}

func TestRejectLossyAndInvalidMoney(t *testing.T) {
	for _, input := range []string{"", "-1", "+1", "1e9", "NaN", " 1", "01", ".1", "1.", "1.0000000001", strings.Repeat("9", 39)} {
		if _, err := Parse("GRAM", input); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
	for _, input := range []string{`{"currency":"STARS","amount":42}`, `{"currency":"STARS","amount":"1.1"}`, `{"currency":"BTC","amount":"1"}`, `null`, `{"currency":"STARS","amount":"1","extra":true}`} {
		var a Amount
		if err := json.Unmarshal([]byte(input), &a); err == nil {
			t.Errorf("accepted %s", input)
		}
	}
	if _, err := json.Marshal(Amount{}); err == nil {
		t.Fatal("serialized an uninitialized amount")
	}
}

func FuzzRoundTrip(f *testing.F) {
	f.Add("GRAM", "0.000000001")
	f.Add("STARS", "9007199254740993")
	f.Fuzz(func(t *testing.T, currency, decimal string) {
		a, err := Parse(currency, decimal)
		if err != nil {
			return
		}
		b, err := Parse(string(a.Currency()), a.Decimal())
		if err != nil || a != b {
			t.Fatalf("lost precision: %+v -> %+v (%v)", a, b, err)
		}
	})
}
