package money

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"time"
)

// FX groundwork (plan sections 6.7, 6.11, 7.3). No live feed is called from
// this package: a rate enters only as an explicit tick (FxRate) supplied by
// a caller, stored in fx_ticks (migration 006) by a future feed service.
// When no fresh tick exists the conversion is unavailable (ok=false) --
// missing data is never fabricated into a USD value (AGENTS.md).
//
// Rate semantics: UsdMicroPerMajorUnit is integer USD micro-dollars
// (10^-6 USD) per ONE MAJOR unit of the rate currency (1 GRAM, 1 STARS or 1 USDT),
// not per minor unit. Conversion divides by 10^scale(currency), with the
// provisional scales of section 7.3 (GRAM 9 nano decimals, STARS 0):
//
//	usd_micro = round_half_even(minor * rate / 10^scale)
//
// Rounding is round-half-to-even (banker's rounding) on the exact rational
// minor*rate/10^scale, computed with big integers only; no float is ever
// involved. A result needing more than 38 digits is unavailable, never
// wrapped or truncated (Amount is bounded at 38 minor-unit digits).

// FxFreshnessTTL is the maximum age of a tick at the conversion instant
// (the listing event time for projected USD, wall-clock now for a live
// read). Justification: the plan is not silent on FX staleness. Section 6.7
// sets a one-tick-per-second Gram/USD feed and a versioned Stars/USD table,
// and section 6.11 freezes USD values after 5 minutes without a valid tick
// (usd_stale). Five minutes is that bound: with a 1s tick cadence a healthy
// feed is ~1s old, so 5 minutes only binds a silent or sparsely replayed
// feed, where the honest answer is unavailable rather than a stale guess.
// It is a named const so the live-feed lane can revisit it with evidence
// (in particular, a versioned Stars table must be re-observed as ticks at
// least this often, or converted Stars USD stays NULL).
const FxFreshnessTTL = 5 * time.Minute

var ErrFxRate = errors.New("invalid FX rate")

// FxRate is one observed tick: the USD micro-dollar value of one major
// unit of Currency at ObservedAt, as reported by Source. The zero value
// is not a usable rate. Construct via NewFxRate; ConvertToUsdMicro also
// re-validates defensively because the fields are exported.
type FxRate struct {
	Currency             Currency
	UsdMicroPerMajorUnit string // canonical digits, >0, <=38 digits
	USDExact             string // optional unrounded decimal USD per major unit
	ObservedAt           time.Time
	Source               string
}

// Decimal returns the observed precision, including for older micro-only ticks.
func (r FxRate) Decimal() string {
	if r.USDExact != "" {
		return r.USDExact
	}
	amount, _ := FromMinor("USD", r.UsdMicroPerMajorUnit)
	return amount.Decimal()
}

// Validated checks the optional higher-precision observation against the
// legacy representation. The accepted decimal domain is deliberately bounded.
func (r FxRate) Validated() (FxRate, error) {
	valid, err := NewFxRate(string(r.Currency), r.UsdMicroPerMajorUnit, r.ObservedAt, r.Source)
	if err != nil || r.USDExact == "" {
		return valid, err
	}
	whole, fraction, hasPoint := strings.Cut(r.USDExact, ".")
	if len(whole) > 38 || !digits(whole) || (hasPoint && (len(fraction) > 40 || !digits(fraction))) {
		return FxRate{}, ErrFxRate
	}
	value, ok := new(big.Rat).SetString(r.USDExact)
	if !ok || MicroDollars(value) != valid.UsdMicroPerMajorUnit {
		return FxRate{}, ErrFxRate
	}
	valid.USDExact = r.USDExact
	return valid, nil
}

// ExactDecimal is for finite decimal products of exchange quotes and native
// amounts. FloatString uses rational arithmetic, without a binary float.
func ExactDecimal(value *big.Rat) string {
	places, exact := value.FloatPrec()
	if !exact {
		return ""
	}
	return value.FloatString(places)
}

// QuoteUSD converts a native GRAM amount at the supplied market rate without
// rounding the rate first. The event-time microdollar projection stays separate.
func (r FxRate) QuoteUSD(amount Amount) string {
	if r.Currency != Gram || amount.Currency() != Gram {
		return ""
	}
	value, ok := new(big.Rat).SetString(amount.Decimal())
	if !ok {
		return ""
	}
	rate, ok := new(big.Rat).SetString(r.Decimal())
	if !ok {
		return ""
	}
	return ExactDecimal(value.Mul(value, rate))
}

// NewFxRate validates and builds a tick. The currency is canonicalized
// through ParseCurrency (TON becomes GRAM). USD ticks are rejected: USD
// converts to itself by definition and needs no feed. The rate must be
// canonical positive integer digits within 38 digits (the fx_ticks
// NUMERIC(38,0) domain); zero, negative, fractional or padded forms are
// rejected rather than normalized by guessing.
func NewFxRate(currency, usdMicroPerMajorUnit string, observedAt time.Time, source string) (FxRate, error) {
	c, err := ParseFxCurrency(currency)
	if err != nil {
		return FxRate{}, err
	}
	if c == USD {
		return FxRate{}, errors.New("USD needs no FX rate: it converts to itself")
	}
	if !canonicalPositiveDigits(usdMicroPerMajorUnit) {
		return FxRate{}, ErrFxRate
	}
	if observedAt.IsZero() {
		return FxRate{}, ErrFxRate
	}
	if strings.TrimSpace(source) == "" {
		return FxRate{}, ErrFxRate
	}
	return FxRate{Currency: c, UsdMicroPerMajorUnit: usdMicroPerMajorUnit, ObservedAt: observedAt, Source: source}, nil
}

// USDT can be quoted in USD without accepting it as a native listing price.
const USDT Currency = "USDT"

func ParseFxCurrency(value string) (Currency, error) {
	if strings.EqualFold(value, string(USDT)) {
		return USDT, nil
	}
	return ParseCurrency(value)
}

func canonicalPositiveDigits(s string) bool {
	if len(s) == 0 || len(s) > 38 || !digits(s) {
		return false
	}
	if len(s) > 1 && s[0] == '0' {
		return false
	}
	return s != "0"
}

// ConvertToUsdMicro converts amount to USD micro-dollars using rate as of
// the instant asOf (pass the listing event time for event-time USD per
// sections 6.7/7.3, or wall-clock now for a live value). ok=false means
// unavailable -- never fabricate: amount is uninitialized, the rate
// currency differs from the amount currency, the rate is zero/invalid,
// the tick is future-dated relative to asOf, the tick is older than
// FxFreshnessTTL at asOf, or the exact result exceeds 38 digits.
//
// USD is the identity: a USD amount converts to itself with ok=true and
// the rate (even the zero value) is ignored, because no feed defines it.
func ConvertToUsdMicro(amount Amount, rate FxRate, asOf time.Time) (Amount, bool) {
	if amount.minor == "" {
		return Amount{}, false
	}
	if amount.currency == USD {
		return amount, true
	}
	if asOf.IsZero() || rate.ObservedAt.IsZero() {
		return Amount{}, false
	}
	// Future-dated ticks and stale ticks are both unavailable. A tick
	// exactly FxFreshnessTTL old is still fresh (age <= TTL).
	if rate.ObservedAt.After(asOf) {
		return Amount{}, false
	}
	if asOf.Sub(rate.ObservedAt) > FxFreshnessTTL {
		return Amount{}, false
	}
	scale, err := amount.currency.Scale()
	if err != nil || rate.Currency != amount.currency {
		return Amount{}, false
	}
	if !canonicalPositiveDigits(rate.UsdMicroPerMajorUnit) {
		return Amount{}, false
	}
	minor, ok := new(big.Int).SetString(amount.minor, 10)
	if !ok {
		return Amount{}, false
	}
	perMajor, ok := new(big.Int).SetString(rate.UsdMicroPerMajorUnit, 10)
	if !ok {
		return Amount{}, false
	}
	numerator := new(big.Int).Mul(minor, perMajor)
	denominator := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)
	text := roundHalfEven(numerator, denominator).String()
	if len(text) > 38 {
		return Amount{}, false
	}
	return Amount{currency: USD, minor: text}, true
}

// MicroDollars rounds a positive, exact USD quote once, after any cross-rate multiplication.
func MicroDollars(usd *big.Rat) string {
	numerator := new(big.Int).Mul(usd.Num(), big.NewInt(1_000_000))
	return roundHalfEven(numerator, usd.Denom()).String()
}

func roundHalfEven(numerator, denominator *big.Int) *big.Int {
	quotient, remainder := new(big.Int), new(big.Int)
	quotient.QuoRem(numerator, denominator, remainder)
	// Round half to even on the exact remainder: compare 2*r with d.
	twice := new(big.Int).Lsh(remainder, 1)
	switch twice.Cmp(denominator) {
	case 1:
		quotient.Add(quotient, big.NewInt(1))
	case 0:
		if quotient.Bit(0) == 1 {
			quotient.Add(quotient, big.NewInt(1))
		}
	}
	return quotient
}

// FxSource is the feed-side contract for a live FX aggregator (plan 6.7:
// Gram/USD median of at least two independent feeds with >5% outlier
// rejection; Stars/USD versioned rate table). LatestRate returns the
// newest tick for currency observed at or before asOf, with ok=false when
// the source has none. No implementation ships in this package and no live
// endpoint is called: the live feed (endpoint choice, credentials,
// median/outlier aggregation, writing fx_ticks) is a documented missing
// piece. The projector reads stored ticks through its own tx-bound
// FxLookup (libs/projector), which a future FxSource-backed writer feeds.
type FxSource interface {
	LatestRate(ctx context.Context, currency Currency, asOf time.Time) (FxRate, bool, error)
}
