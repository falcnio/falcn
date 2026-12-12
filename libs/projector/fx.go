package projector

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/lib/pq"

	"github.com/lochin-app/lochin/libs/money"
)

// FX population for listings.price_usd_micro (plan sections 6.7, 7.3):
// at listing.created / listing.price_changed apply time the projector
// looks up the newest fx_ticks row for the listing currency observed at
// or before the EVENT time (the envelope event_time, never wall-clock
// now, so replay reproduces the USD value the event carried) and converts
// with libs/money.ConvertToUsdMicro, whose freshness bound is
// money.FxFreshnessTTL measured against that same event time. No tick,
// a stale tick, a future-dated tick (impossible from the <= query but
// still refused by the conversion), an invalid tick, or a result that
// cannot be stored all yield NULL -- the pre-FX behaviour -- never a
// fabricated USD value.
//
// Deployment order: migrations run first (the migrate runner applies
// 001-006 in order), so fx_ticks exists in any migrated deployment. A
// database still at 001-005 has no table; DBFxLookup maps that one
// missing-table error to "no tick" so pre-006 deployments keep the old
// NULL behaviour instead of quarantining every listing event. Every
// other lookup error propagates: transient failures abort the batch for
// retry (see isTransientApplyError), permanent ones quarantine the one
// event under its savepoint, exactly like other apply failures.

// FxQuerier is the tx-bound query surface a lookup runs on, so the tick
// read shares the apply transaction's snapshot. *sql.Tx and *sql.DB both
// satisfy it.
type FxQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// FxLookup resolves the FX tick governing a listing price at an event
// time. ok=false means no tick is available and the USD price must stay
// NULL. Implementations must not invent a rate.
type FxLookup interface {
	LatestRateAt(ctx context.Context, q FxQuerier, currency money.Currency, at time.Time) (money.FxRate, bool, error)
}

// DBFxLookup is the Postgres FxLookup over fx_ticks (migration 006). It
// returns the newest tick with observed_at <= at for the currency.
type DBFxLookup struct{}

func (DBFxLookup) LatestRateAt(ctx context.Context, q FxQuerier, currency money.Currency, at time.Time) (money.FxRate, bool, error) {
	if q == nil {
		return money.FxRate{}, false, ErrInvalid
	}
	var currencyText, perMajor, source string
	var observedAt time.Time
	err := q.QueryRowContext(ctx, `
		SELECT currency, usd_micro_per_unit::text, observed_at, source
		FROM fx_ticks
		WHERE currency=$1 AND observed_at <= $2
		ORDER BY observed_at DESC
		LIMIT 1`, string(currency), at).Scan(&currencyText, &perMajor, &observedAt, &source)
	if errors.Is(err, sql.ErrNoRows) {
		return money.FxRate{}, false, nil
	}
	if err != nil {
		// Pre-006 databases have no fx_ticks table (42P01). Deployment
		// order is migrations first, but treating the missing table as
		// "no ticks yet" preserves the old NULL behaviour there instead
		// of quarantining listing events. All other errors propagate.
		var perr *pq.Error
		if errors.As(err, &perr) && string(perr.Code) == "42P01" {
			return money.FxRate{}, false, nil
		}
		return money.FxRate{}, false, err
	}
	rate, err := money.NewFxRate(currencyText, perMajor, observedAt, source)
	if err != nil {
		// A stored row that fails validation (defence in depth: the
		// table CHECKs should prevent it) is unavailable, not fatal.
		return money.FxRate{}, false, nil
	}
	return rate, true, nil
}

// fxLookup returns the projector's configured lookup, defaulting to the
// Postgres implementation so existing New(db) callers gain FX population
// with no wiring change.
func (p *Projector) fxLookup() FxLookup {
	if p != nil && p.fx != nil {
		return p.fx
	}
	return DBFxLookup{}
}

// eventTimeOf extracts the envelope event_time scanned from the events
// table (pq returns time.Time). Anything else carries no usable event
// time, and FX conversion is then unavailable rather than guessed.
func eventTimeOf(v any) (time.Time, bool) {
	t, ok := v.(time.Time)
	if !ok || t.IsZero() {
		return time.Time{}, false
	}
	return t, true
}

// listingPriceUSD computes the listings.price_usd_micro value for one
// listing application: canonical minor-unit digits as int64 for a fresh
// conversion, or nil (SQL NULL) when USD is unavailable. Unavailability
// covers: no usable event time, no tick, stale/future/invalid tick, a
// conversion result over 38 digits (money layer), a result that rounds
// to zero, and a result beyond int64 -- listings.price_usd_micro is
// BIGINT CHECK > 0 (migration 001), so zero and overflow are NULL here,
// never wrapped or clamped. Lookup/conversion errors other than the
// tick-absent cases propagate to the caller's quarantine/transient
// handling.
func (p *Projector) listingPriceUSD(ctx context.Context, q FxQuerier, currency, priceNative string, eventTime any) (any, error) {
	amount, err := money.FromMinor(currency, priceNative)
	if err != nil {
		return nil, &quarantineError{reason: reasonInvalidPayload}
	}
	at, ok := eventTimeOf(eventTime)
	if !ok {
		return nil, nil
	}
	rate, found, err := p.fxLookup().LatestRateAt(ctx, q, amount.Currency(), at)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	usd, ok := money.ConvertToUsdMicro(amount, rate, at)
	if !ok {
		return nil, nil
	}
	value, err := strconv.ParseInt(usd.MinorUnits(), 10, 64)
	if err != nil || value <= 0 {
		// Over int64 range (ParseInt rejects), zero after rounding, or
		// otherwise unstoreable under BIGINT CHECK > 0: unavailable.
		return nil, nil
	}
	return value, nil
}
