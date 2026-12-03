package money

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"sync"
)

//go:embed telegram-fiat-currencies.json
var fiatPin []byte

var ErrFiat = errors.New("invalid fiat amount or currency metadata")
var fiatOnce sync.Once
var fiatExponents map[string]int
var fiatError error

func loadFiatRegistry() {
	var pin struct {
		Version   int            `json:"schema_version"`
		Source    string         `json:"source_url"`
		Hash      string         `json:"exponents_sha256"`
		Exponents map[string]int `json:"exponents"`
	}
	if json.Unmarshal(fiatPin, &pin) != nil || pin.Version != 1 || pin.Source != "https://core.telegram.org/bots/payments/currencies.json" || len(pin.Exponents) == 0 {
		fiatError = ErrFiat
		return
	}
	data, _ := json.Marshal(pin.Exponents)
	digest := sha256.Sum256(data)
	if pin.Hash != hex.EncodeToString(digest[:]) {
		fiatError = ErrFiat
		return
	}
	for code, exponent := range pin.Exponents {
		if !regexp.MustCompile(`^[A-Z]{3}$`).MatchString(code) || exponent < 0 || exponent > 9 {
			fiatError = ErrFiat
			return
		}
	}
	fiatExponents = pin.Exponents
}

// Fiat preserves the source's integer minor units and currency. Unknown currency
// metadata leaves exponent/decimal unavailable; no USD or FX rate is inferred.
type Fiat struct {
	currency string
	minor    string
	exponent *int
	decimal  *string
}

func FiatFromMinor(currency, minor string) (Fiat, error) {
	fiatOnce.Do(loadFiatRegistry)
	if fiatError != nil || !regexp.MustCompile(`^[A-Z]{3}$`).MatchString(currency) || !digits(minor) || len(minor) > 38 || len(minor) > 1 && minor[0] == '0' {
		return Fiat{}, ErrFiat
	}
	value := Fiat{currency: currency, minor: minor}
	if exponent, known := fiatExponents[currency]; known {
		value.exponent = &exponent
		decimal := minor
		if exponent > 0 {
			if len(decimal) <= exponent {
				decimal = strings.Repeat("0", exponent+1-len(decimal)) + decimal
			}
			decimal = decimal[:len(decimal)-exponent] + "." + decimal[len(decimal)-exponent:]
		}
		value.decimal = &decimal
	}
	return value, nil
}

func (f Fiat) Currency() string   { return f.currency }
func (f Fiat) MinorUnits() string { return f.minor }

// AsUSD converts known source USD minor units into Lochin's exact six-decimal
// USD representation. It never converts another fiat currency through a guess.
func (f Fiat) AsUSD() (Amount, bool, error) {
	if f.currency != "USD" || f.exponent == nil || *f.exponent != 2 || f.decimal == nil {
		return Amount{}, false, nil
	}
	value, err := Parse("USD", *f.decimal)
	return value, err == nil, err
}

func (f Fiat) MarshalJSON() ([]byte, error) {
	if f.minor == "" {
		return nil, ErrFiat
	}
	return json.Marshal(struct {
		Currency string  `json:"currency"`
		Minor    string  `json:"minor_units"`
		Exponent *int    `json:"exponent"`
		Decimal  *string `json:"decimal"`
	}{f.currency, f.minor, f.exponent, f.decimal})
}

func (f *Fiat) UnmarshalJSON(data []byte) error {
	if len(data) > 1024 {
		return ErrFiat
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return ErrFiat
	}
	fields := make(map[string]json.RawMessage)
	for decoder.More() {
		token, err := decoder.Token()
		name, ok := token.(string)
		if err != nil || !ok || fields[name] != nil || name != "currency" && name != "minor_units" && name != "exponent" && name != "decimal" {
			return ErrFiat
		}
		var raw json.RawMessage
		if decoder.Decode(&raw) != nil {
			return ErrFiat
		}
		fields[name] = raw
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') || len(fields) != 4 {
		return ErrFiat
	}
	if _, err := decoder.Token(); err != io.EOF {
		return ErrFiat
	}
	var wire struct {
		Currency string  `json:"currency"`
		Minor    string  `json:"minor_units"`
		Exponent *int    `json:"exponent"`
		Decimal  *string `json:"decimal"`
	}
	filtered, _ := json.Marshal(fields)
	if json.Unmarshal(filtered, &wire) != nil {
		return ErrFiat
	}
	value, err := FiatFromMinor(wire.Currency, wire.Minor)
	if err != nil {
		return ErrFiat
	}
	canonical, _ := json.Marshal(value)
	if !bytes.Equal(canonical, mustFiatWire(wire.Currency, wire.Minor, wire.Exponent, wire.Decimal)) {
		return ErrFiat
	}
	*f = value
	return nil
}

func mustFiatWire(currency, minor string, exponent *int, decimal *string) []byte {
	data, _ := json.Marshal(struct {
		Currency string  `json:"currency"`
		Minor    string  `json:"minor_units"`
		Exponent *int    `json:"exponent"`
		Decimal  *string `json:"decimal"`
	}{currency, minor, exponent, decimal})
	return data
}
