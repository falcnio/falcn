package money

import (
	"encoding/json"
	"testing"
)

func TestSourceFiatUnitsAndUSDConversion(t *testing.T) {
	for _, test := range []struct{ currency, minor, decimal string }{
		{"USD", "12345", "123.45"}, {"JPY", "12345", "12345"}, {"BHD", "12345", "12.345"}, {"USD", "9007199254740993", "90071992547409.93"}, {"USD", "0", "0.00"},
	} {
		value, err := FiatFromMinor(test.currency, test.minor)
		if err != nil || value.decimal == nil || *value.decimal != test.decimal {
			t.Fatal("source fiat amount rounded or assigned the wrong unit")
		}
		data, _ := json.Marshal(value)
		var restored Fiat
		if json.Unmarshal(data, &restored) != nil || restored.MinorUnits() != test.minor {
			t.Fatal("fiat round trip lost minor units")
		}
		usd, available, err := value.AsUSD()
		if err != nil || available != (test.currency == "USD") {
			t.Fatal("FX rate was assumed")
		}
		if available && test.minor == "12345" && usd.Decimal() != "123.450000" {
			t.Fatal("USD cents were confused with microdollars")
		}
	}
	unknown, err := FiatFromMinor("ZZZ", "123")
	if err != nil || unknown.exponent != nil || unknown.decimal != nil || unknown.MinorUnits() != "123" {
		t.Fatal("unknown units were fabricated")
	}
}

func TestFiatRejectsAmbiguousOrInconsistentWire(t *testing.T) {
	for _, wire := range []string{
		`{"currency":"USD","minor_units":"123","exponent":2,"decimal":"1.230000"}`,
		`{"currency":"USD","minor_units":"123","exponent":6,"decimal":"0.000123"}`,
		`{"currency":"USD","minor_units":"123","minor_units":"124","exponent":2,"decimal":"1.24"}`,
		`{"currency":"USD","minor_units":123,"exponent":2,"decimal":"1.23"}`,
		`{"currency":"USD","minor_units":"-1","exponent":2,"decimal":"-0.01"}`,
		`{"Currency":"USD","minor_units":"123","exponent":2,"decimal":"1.23"}`,
		`{"currency":"ZZZ","minor_units":"123","exponent":2,"decimal":"1.23"}`,
	} {
		var value Fiat
		if json.Unmarshal([]byte(wire), &value) == nil {
			t.Fatal("invalid fiat wire accepted")
		}
	}
}
