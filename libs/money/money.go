// Package money handles exact, nonnegative amounts in integer minor units (§7.3).
package money

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

type Currency string

const (
	Stars Currency = "STARS"
	Gram  Currency = "GRAM"
	USD   Currency = "USD"
)

// Scale follows the plan's provisional nine-decimal GRAM convention. Spike B
// must confirm upstream units before a live source adapter is enabled.
func (c Currency) Scale() (int, error) {
	switch c {
	case Stars:
		return 0, nil
	case Gram:
		return 9, nil
	case USD:
		return 6, nil
	default:
		return 0, fmt.Errorf("unsupported currency %q", c)
	}
}

func ParseCurrency(value string) (Currency, error) {
	c := Currency(strings.ToUpper(value))
	if c == "TON" {
		c = Gram
	}
	_, err := c.Scale()
	return c, err
}

// Amount is immutable. Keeping the minor units as canonical digits avoids both
// float rounding and int64 overflow for PostgreSQL NUMERIC(38, 0) values.
type Amount struct {
	currency Currency
	minor    string
}

func Parse(currency, decimal string) (Amount, error) {
	c, err := ParseCurrency(currency)
	if err != nil {
		return Amount{}, err
	}
	scale, _ := c.Scale()
	if len(decimal) == 0 || len(decimal) > 40 {
		return Amount{}, errors.New("amount must be a plain decimal string")
	}
	parts := strings.Split(decimal, ".")
	if len(parts) > 2 || !digits(parts[0]) || (len(parts[0]) > 1 && parts[0][0] == '0') {
		return Amount{}, errors.New("amount must be an unsigned decimal without leading zeros")
	}
	fraction := ""
	if len(parts) == 2 {
		fraction = parts[1]
		if !digits(fraction) || len(fraction) > scale {
			return Amount{}, errors.New("amount exceeds currency precision")
		}
	}
	minor := strings.TrimLeft(parts[0]+fraction+strings.Repeat("0", scale-len(fraction)), "0")
	if minor == "" {
		minor = "0"
	}
	if len(minor) > 38 {
		return Amount{}, errors.New("amount exceeds 38 minor-unit digits")
	}
	return Amount{currency: c, minor: minor}, nil
}

// FromMinor builds an Amount from canonical integer minor units (for
// example a PostgreSQL NUMERIC(38,0) price column read back as text).
func FromMinor(currency, minor string) (Amount, error) {
	c, err := ParseCurrency(currency)
	if err != nil {
		return Amount{}, err
	}
	if len(minor) == 0 || len(minor) > 38 || !digits(minor) || (len(minor) > 1 && minor[0] == '0') {
		return Amount{}, errors.New("minor units must be canonical digits within 38 digits")
	}
	return Amount{currency: c, minor: minor}, nil
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func (a Amount) Currency() Currency { return a.currency }
func (a Amount) MinorUnits() string { return a.minor }
func (a Amount) IsZero() bool       { return a.minor == "0" }

func (a Amount) Decimal() string {
	scale, err := a.currency.Scale()
	if err != nil || a.minor == "" {
		return ""
	}
	if scale == 0 {
		return a.minor
	}
	digits := a.minor
	if len(digits) <= scale {
		digits = strings.Repeat("0", scale+1-len(digits)) + digits
	}
	return digits[:len(digits)-scale] + "." + digits[len(digits)-scale:]
}

func (a Amount) MarshalJSON() ([]byte, error) {
	if a.Decimal() == "" {
		return nil, errors.New("cannot serialize an uninitialized amount")
	}
	return json.Marshal(struct {
		Currency Currency `json:"currency"`
		Amount   string   `json:"amount"`
	}{a.currency, a.Decimal()})
}

func (a *Amount) UnmarshalJSON(data []byte) error {
	var wire struct {
		Currency string `json:"currency"`
		Amount   string `json:"amount"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("expected one money object")
	}
	value, err := Parse(wire.Currency, wire.Amount)
	if err == nil {
		*a = value
	}
	return err
}
