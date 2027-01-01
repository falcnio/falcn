package gateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/lib/pq"

	"github.com/falcnio/falcn/libs/money"
)

// DBFxSource reads latest ticks from fx_ticks (migration 006). The
// table's CHECK bounds currencies to GRAM/STARS/USDT; USD has no tick by
// definition (money.NewFxRate) and is rejected here too.
type DBFxSource struct {
	db *sql.DB
}

func NewDBFxSource(db *sql.DB) (*DBFxSource, error) {
	if db == nil {
		return nil, errors.New("fx source requires a database")
	}
	configurePool(db)
	return &DBFxSource{db: db}, nil
}

// LatestTicks returns the newest tick per currency with
// observed_at <= now+fxFutureSkew (future-dated rows beyond the skew
// are excluded before selection, so an older admissible tick still
// wins). currencies empty means every currency present in fx_ticks.
// No rows is an empty result, not an error: the table exists, there
// are simply no ticks yet. A stored row failing libs/money validation
// (the table CHECKs should prevent it) is an error, which the handler
// surfaces as an honest 503.
func (s *DBFxSource) LatestTicks(ctx context.Context, currencies []money.Currency, now time.Time) ([]money.FxRate, error) {
	if s == nil || s.db == nil {
		return nil, errors.New("fx projection unavailable")
	}
	if now.IsZero() {
		return nil, errors.New("fx tick read requires an observation instant")
	}
	names, err := fxCurrencyNames(currencies)
	if err != nil {
		return nil, err
	}
	ctx, cancel := dbQueryCtx(ctx)
	defer cancel()
	cutoff := now.Add(fxFutureSkew)
	query := `
		SELECT DISTINCT ON (currency) currency, usd_micro_per_unit::text, observed_at, source, COALESCE(usd_exact, '')
		FROM fx_ticks
		WHERE observed_at <= $1`
	args := []any{cutoff}
	if len(names) > 0 {
		query += ` AND currency = ANY($2::text[])`
		args = append(args, pq.Array(names))
	}
	query += ` ORDER BY currency ASC, observed_at DESC`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rates := []money.FxRate{}
	for rows.Next() {
		var currencyText, perMajor, source, exact string
		var observedAt time.Time
		if err := rows.Scan(&currencyText, &perMajor, &observedAt, &source, &exact); err != nil {
			return nil, err
		}
		rate, err := money.NewFxRate(currencyText, perMajor, observedAt, source)
		if err != nil {
			return nil, fmt.Errorf("invalid stored fx tick: %w", err)
		}
		rate.USDExact = exact
		rates = append(rates, rate)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return rates, nil
}

// fxCurrencyNames canonicalizes and bounds a currency filter for the
// SQL ANY() predicate: at most fxMaxCurrencies entries, de-duplicated,
// GRAM/STARS/USDT (TON canonicalizes to GRAM via money.ParseFxCurrency).
func fxCurrencyNames(currencies []money.Currency) ([]string, error) {
	if len(currencies) > fxMaxCurrencies {
		return nil, fmt.Errorf("at most %d currencies per request", fxMaxCurrencies)
	}
	seen := make(map[money.Currency]bool, len(currencies))
	names := []string{}
	for _, currency := range currencies {
		canonical, err := money.ParseFxCurrency(string(currency))
		if err != nil {
			return nil, err
		}
		if canonical == money.USD {
			return nil, errors.New("USD needs no FX rate: it converts to itself")
		}
		if !seen[canonical] {
			seen[canonical] = true
			names = append(names, string(canonical))
		}
	}
	return names, nil
}
