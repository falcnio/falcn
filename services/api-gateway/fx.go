package gateway

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/falcnio/falcn/libs/money"
)

// GET /v1/fx (plan sections 6.7, 6.11, 11.3): the latest FX tick per
// currency from fx_ticks (migration 006), so clients can see the rates
// behind derived USD values. Semantics inherited from libs/money and
// section 6.11: a tick older than money.FxFreshnessTTL (5 minutes) is
// reported usd_stale=true -- frozen, never presented as fresh -- and no
// tick is ever fabricated: with a connected source but no ticks the
// answer is an honest 200 with an empty list, while a missing or
// failing source is 503 (mirroring the items/names no-DB pattern).

// fxFutureSkew tolerates feed/gateway clock drift: a tick observed up
// to this far in the future relative to the read instant is still
// eligible; anything further future-dated is excluded from latest
// selection (by the DB query's observed_at bound and, defensively, by
// the handler) rather than shown as a current rate.
const fxFutureSkew = 60 * time.Second

// fxMaxCurrencies bounds the ?currency= list (raw tokens, before
// de-duplication) so a request cannot grow the tick query without limit.
const fxMaxCurrencies = 16

// FxTick is one currency's latest observed tick on the wire. The rate
// is an exact decimal string alongside the legacy integer USD microdollars
// per major unit. Both representations avoid binary floating point.
type FxTick struct {
	Currency             string    `json:"currency"`
	UsdMicroPerMajorUnit string    `json:"usd_micro_per_major_unit"`
	USDPerMajorUnit      string    `json:"usd_per_major_unit"`
	ObservedAt           time.Time `json:"observed_at"`
	Source               string    `json:"source"`
	UsdStale             bool      `json:"usd_stale"`
}

// FxResponse is the GET /v1/fx body. Ticks is always present (empty,
// never null, when no admissible tick exists) and sorted by currency.
type FxResponse struct {
	Ticks       []FxTick  `json:"ticks"`
	GeneratedAt time.Time `json:"generated_at"`
}

// FxSource returns the latest FX tick per requested currency as of now:
// at most one tick per currency, the newest observed_at at or before
// now+fxFutureSkew, for the currencies in fx_ticks (GRAM, STARS, USDT) or,
// when currencies is empty, every currency present. Implementations
// must return no fabricated rate: an absent tick is simply omitted.
// This is distinct from money.FxSource (the feed-side aggregator
// contract in libs/money); the gateway reads stored ticks.
type FxSource interface {
	LatestTicks(ctx context.Context, currencies []money.Currency, now time.Time) ([]money.FxRate, error)
}

func (s *Server) fxSource() (FxSource, bool) {
	if s.options.Fx == nil {
		return nil, false
	}
	return s.options.Fx, true
}

func (s *Server) fx(w http.ResponseWriter, r *http.Request) {
	source, ok := s.fxSource()
	if !ok {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "FX tick projection is not connected.")
		return
	}
	values := r.URL.Query()
	for key := range values {
		if key != "currency" {
			s.problem(w, 400, "VALIDATION_FAILED", "Unsupported query parameter.")
			return
		}
	}
	currencies, valid := parseFxCurrencies(values)
	if !valid {
		s.problem(w, 400, "VALIDATION_FAILED", "Invalid currency filter: use a comma-separated or repeated list of at most 16 of GRAM, STARS, USDT (TON is an alias for GRAM).")
		return
	}
	// One read instant bounds both the source query and the stale /
	// future computation, so the response is self-consistent.
	now := s.options.Now().UTC()
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	rates, err := source.LatestTicks(ctx, currencies, now)
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "FX tick projection is unavailable.")
		return
	}
	ticks, err := latestFxTicks(rates, currencies, now)
	if err != nil {
		s.problem(w, 503, "SOURCE_UNAVAILABLE", "FX tick projection is unavailable.")
		return
	}
	s.json(w, 200, FxResponse{Ticks: ticks, GeneratedAt: now})
}

// parseFxCurrencies parses the repeatable/comma-separated ?currency=
// parameter. Absent means "all currencies present" (nil slice).
// Present values are canonicalized through money.ParseFxCurrency
// (case-insensitive; TON becomes GRAM) and de-duplicated; unknown
// currencies, empty tokens, USD (which needs no FX tick -- it converts
// to itself, see money.NewFxRate), and more than fxMaxCurrencies raw
// tokens are invalid (400, following the items/names filter precedent
// of rejecting unknown filter values rather than returning empty).
func parseFxCurrencies(values url.Values) (currencies []money.Currency, valid bool) {
	rawValues, present := values["currency"]
	if !present {
		return nil, true
	}
	seen := make(map[money.Currency]bool)
	tokens := 0
	for _, raw := range rawValues {
		for _, part := range strings.Split(raw, ",") {
			tokens++
			if tokens > fxMaxCurrencies {
				return nil, false
			}
			token := strings.TrimSpace(part)
			if token == "" {
				return nil, false
			}
			currency, err := money.ParseFxCurrency(token)
			if err != nil || currency == money.USD {
				return nil, false
			}
			if !seen[currency] {
				seen[currency] = true
				currencies = append(currencies, currency)
			}
		}
	}
	if tokens == 0 {
		return nil, false
	}
	return currencies, true
}

// latestFxTicks reduces source ticks to the wire view at instant now:
// future-dated ticks beyond fxFutureSkew are excluded, the newest
// admissible tick wins per currency (the DB source already selects
// latest in SQL; this keeps the handler correct for any FxSource),
// ticks outside the requested filter are dropped, and usd_stale is
// age > money.FxFreshnessTTL (exactly TTL old is still fresh, matching
// money.ConvertToUsdMicro). A tick that fails libs/money validation is
// a source error, surfaced as 503 by the caller, never silently shown.
func latestFxTicks(rates []money.FxRate, requested []money.Currency, now time.Time) ([]FxTick, error) {
	var wanted map[money.Currency]bool
	if len(requested) > 0 {
		wanted = make(map[money.Currency]bool, len(requested))
		for _, currency := range requested {
			wanted[currency] = true
		}
	}
	cutoff := now.Add(fxFutureSkew)
	best := make(map[money.Currency]money.FxRate)
	for _, rate := range rates {
		if rate.ObservedAt.After(cutoff) {
			continue
		}
		valid, err := rate.Validated()
		if err != nil {
			return nil, err
		}
		if wanted != nil && !wanted[valid.Currency] {
			continue
		}
		if current, ok := best[valid.Currency]; !ok || valid.ObservedAt.After(current.ObservedAt) {
			best[valid.Currency] = valid
		}
	}
	currencies := make([]money.Currency, 0, len(best))
	for currency := range best {
		currencies = append(currencies, currency)
	}
	sort.Slice(currencies, func(i, j int) bool { return currencies[i] < currencies[j] })
	ticks := make([]FxTick, 0, len(currencies))
	for _, currency := range currencies {
		rate := best[currency]
		ticks = append(ticks, FxTick{
			Currency:             string(rate.Currency),
			UsdMicroPerMajorUnit: rate.UsdMicroPerMajorUnit,
			USDPerMajorUnit:      rate.Decimal(),
			ObservedAt:           rate.ObservedAt.UTC(),
			Source:               rate.Source,
			UsdStale:             now.Sub(rate.ObservedAt) > money.FxFreshnessTTL,
		})
	}
	return ticks, nil
}
