package scheduler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lochin-app/lochin/libs/money"
	"github.com/lochin-app/lochin/libs/sources"
	"github.com/lochin-app/lochin/libs/tonapi"
)

// TON sale enrichment (plan 6.3.1/6.3.4).
//
// Evidence: the official TonAPI v2 OpenAPI document
// (https://tonapi.io/v2/openapi.json, fetched 2026-12-12; see
// docs/verification/2026-12-12-phase1-ton-resale-prices.md) documents
// GET /v2/nfts/{account_id} -> NftItem with an optional Sale{market,
// price}; Sale.market is an AccountAddress whose display name is the
// only marketplace signal, and Price{currency_type, value (string
// integer), decimals, token_name} carries the exact price. libs/
// tonapi's CaptureNFTSale decodes only those fields (owner, market
// and sale addresses, metadata and previews are ignored by omission).
//
// What enrichment produces: one TONSaleObservation per priced item —
// a scheduler-shaped priced fact (registry marketplace, registry
// currency, exact minor-unit price) attached to the enumeration item.
// Conversion rules are fail-closed and counted, never guessed:
//
//   - Marketplace: sale.market.name, trimmed, matched
//     case-insensitively and exactly against the scheduler TON
//     registry names "getgems" and "fragment" (the only markets
//     TONSweep accepts). A missing or any other name is
//     skipped+counted as unknown marketplace.
//   - Currency: only currency_type "native" is accepted. token_name
//     goes through libs/money.ParseCurrency (TON is an alias for
//     GRAM; "Gram" upper-cases to GRAM); only GRAM and STARS survive,
//     because sources.Listing admits no other currency. Anything
//     else is skipped+counted as unknown token.
//   - Price: provider value+decimals are rescaled to the currency's
//     libs/money minor units with exact integer (string) math. A
//     rescale that would drop a non-zero digit, a zero price, or a
//     result beyond money's 38 minor-unit digits is
//     skipped+counted as a rejected price. No float ever appears.
//
// What enrichment still cannot produce: a sources.Listing. Neither
// the enumeration shape nor the sale shape carries a slug or gift
// num (the provider int64 index is not a num), and fabricating one
// is forbidden. TONSaleToListing therefore takes the slug/num as
// explicit caller-supplied observed facts (mirroring
// IndexedSaleToListing); without them, priced observations stay
// observations and enumeration sweeps emit no listing events.

var (
	tonSaleValuePattern = regexp.MustCompile(`^(?:0|[1-9][0-9]*)$`)
	// maxTonSaleValueDigits bounds conversion input defensively;
	// libs/tonapi already bounds decoded values.
	maxTonSaleValueDigits = 200
)

// TONSaleFetcher is the bounded single-item sale reader the live
// enrichment needs. *tonapi.Client satisfies it.
type TONSaleFetcher interface {
	CaptureNFTSale(ctx context.Context, address string) (tonapi.NFTSale, tonapi.Call, error)
}

var _ TONSaleFetcher = (*tonapi.Client)(nil)

// TONSaleObservation is one priced sale fact in scheduler shape:
// registry marketplace and currency plus the exact minor-unit price.
type TONSaleObservation struct {
	Market      string `json:"market"`
	Currency    string `json:"currency"`
	PriceNative string `json:"price_native"`
	TokenName   string `json:"token_name"`
}

func (o TONSaleObservation) Validate() error {
	if (o.Market != "getgems" && o.Market != "fragment") ||
		(o.Currency != "GRAM" && o.Currency != "STARS") ||
		!tonSalePositiveMinor(o.PriceNative) ||
		len(o.TokenName) == 0 || len(o.TokenName) > 64 || !utf8.ValidString(o.TokenName) {
		return ErrInvalid
	}
	return nil
}

func tonSalePositiveMinor(value string) bool {
	return len(value) >= 1 && len(value) <= 38 && value != "0" && tonSaleValuePattern.MatchString(value)
}

func (o *TONSaleObservation) UnmarshalJSON(data []byte) error {
	type plain TONSaleObservation
	var v plain
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		return ErrInvalid
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return ErrInvalid
	}
	*o = TONSaleObservation(v)
	return o.Validate()
}

// TONSaleSkipKind classifies one rejected sale conversion. Skips are
// counted per kind in enrichment results and task reports; nothing
// rejected is ever partially converted into an observation.
type TONSaleSkipKind string

const (
	TONSaleSkipUnknownMarketplace TONSaleSkipKind = "unknown_marketplace"
	TONSaleSkipUnknownToken       TONSaleSkipKind = "unknown_token"
	TONSaleSkipRejectedPrice      TONSaleSkipKind = "rejected_price"
)

// rescaleTonSalePrice converts a provider integer value+decimals to
// libs/money minor units for currency by exact string math. ok=false
// means the conversion is not exact (non-zero dropped digit), the
// price is zero, or the result exceeds the 38-digit minor-unit bound.
func rescaleTonSalePrice(value string, decimals int, currency money.Currency) (string, bool) {
	if len(value) == 0 || len(value) > maxTonSaleValueDigits || !tonSaleValuePattern.MatchString(value) || decimals < 0 || decimals > 36 {
		return "", false
	}
	scale, err := currency.Scale()
	if err != nil {
		return "", false
	}
	minor := value
	switch {
	case decimals < scale:
		minor = value + strings.Repeat("0", scale-decimals)
	case decimals > scale:
		drop := decimals - scale
		if len(value) <= drop {
			return "", false // nonzero fraction would be truncated
		}
		if value[len(value)-drop:] != strings.Repeat("0", drop) {
			return "", false
		}
		minor = value[:len(value)-drop]
	}
	minor = strings.TrimLeft(minor, "0")
	if minor == "" {
		minor = "0"
	}
	if minor == "0" || len(minor) > 38 {
		return "", false
	}
	if _, err := money.FromMinor(string(currency), minor); err != nil {
		return "", false
	}
	return minor, true
}

// TONSaleObservationFromTonAPI converts one decoded sale fact. The
// second result is the skip kind when conversion fails closed; it is
// empty only alongside a valid observation.
func TONSaleObservationFromTonAPI(info tonapi.NFTSaleInfo) (TONSaleObservation, TONSaleSkipKind) {
	if info.Validate() != nil || info.MarketName == nil {
		return TONSaleObservation{}, TONSaleSkipUnknownMarketplace
	}
	market := strings.ToLower(strings.TrimSpace(*info.MarketName))
	if market != "getgems" && market != "fragment" {
		return TONSaleObservation{}, TONSaleSkipUnknownMarketplace
	}
	if info.CurrencyType != "native" {
		return TONSaleObservation{}, TONSaleSkipUnknownToken
	}
	currency, err := money.ParseCurrency(info.TokenName)
	if err != nil || (currency != money.Gram && currency != money.Stars) {
		return TONSaleObservation{}, TONSaleSkipUnknownToken
	}
	minor, ok := rescaleTonSalePrice(info.Value, info.Decimals, currency)
	if !ok {
		return TONSaleObservation{}, TONSaleSkipRejectedPrice
	}
	obs := TONSaleObservation{
		Market:      market,
		Currency:    string(currency),
		PriceNative: minor,
		TokenName:   info.TokenName,
	}
	if obs.Validate() != nil {
		return TONSaleObservation{}, TONSaleSkipRejectedPrice
	}
	return obs, ""
}

// TONEnrichmentCounts tallies one enrichment pass. Every enumerated
// item lands in exactly one bucket: Priced, Unpriced (provider
// reported no sale), or one skip kind.
type TONEnrichmentCounts struct {
	Priced             int
	Unpriced           int
	SkippedMarketplace int
	SkippedToken       int
	SkippedPrice       int
}

func (c *TONEnrichmentCounts) addSkip(kind TONSaleSkipKind) {
	switch kind {
	case TONSaleSkipUnknownMarketplace:
		c.SkippedMarketplace++
	case TONSaleSkipUnknownToken:
		c.SkippedToken++
	default:
		c.SkippedPrice++
	}
}

// EnrichTONEnumerationItems fetches the documented sale fact for
// each item (bounded by the item slice, at most one fetch per item)
// through fetcher, spacing starts via lim when non-nil (a nil limiter
// means unpaced direct calls; the scheduler always passes its shared
// limiter) and applying a per-call timeout when timeout > 0. Items
// are enriched in place copies: the input slice is not mutated.
// A fetch failure or an address mismatch fails the whole enrichment
// closed with the counts gathered so far; conversion problems skip
// only that item and are counted. Limiter parking on failure is the
// caller's job (the sweep wrapper owns it), so this function never
// records failures itself.
func EnrichTONEnumerationItems(ctx context.Context, items []TONEnumerationItem, fetcher TONSaleFetcher, lim *Limiter, timeout time.Duration) ([]TONEnumerationItem, TONEnrichmentCounts, error) {
	var counts TONEnrichmentCounts
	if fetcher == nil {
		return nil, counts, ErrInvalid
	}
	out := make([]TONEnumerationItem, len(items))
	copy(out, items)
	for i := range out {
		if out[i].Validate() != nil {
			return out, counts, ErrInvalid
		}
		if err := ctx.Err(); err != nil {
			return out, counts, err
		}
		if lim != nil {
			if err := lim.Wait(ctx); err != nil {
				return out, counts, err
			}
		}
		callCtx := ctx
		var cancel context.CancelFunc
		if timeout > 0 {
			callCtx, cancel = context.WithTimeout(ctx, timeout)
		}
		sale, _, err := fetcher.CaptureNFTSale(callCtx, out[i].Address)
		if cancel != nil {
			cancel()
		}
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return out, counts, ctxErr
			}
			return out, counts, err
		}
		if sale.Validate() != nil || sale.Address != out[i].Address {
			return out, counts, ErrSourceProtocol
		}
		if sale.Sale == nil {
			counts.Unpriced++
			continue
		}
		obs, skip := TONSaleObservationFromTonAPI(*sale.Sale)
		if skip != "" {
			counts.addSkip(skip)
			continue
		}
		obsCopy := obs
		out[i].Sale = &obsCopy
		counts.Priced++
	}
	return out, counts, nil
}

// TONSaleToListing maps one priced sale observation to a listing
// observation. Slug and num must be caller-supplied observed facts
// (for example from a Telegram item detail): neither the TonAPI
// enumeration shape nor the sale shape carries them, and the
// provider int64 index is never converted into a num. ListedAt and
// PriceChangedAt are the observation time (first-seen semantics, as
// in IndexedSaleToListing), because the documented Sale shape
// carries no timestamps.
func TONSaleToListing(obs TONSaleObservation, giftID, slug string, num uint32, observedAt time.Time) (sources.Listing, error) {
	if obs.Validate() != nil || !positiveGiftID(giftID) || observedAt.IsZero() {
		return sources.Listing{}, ErrInvalid
	}
	listing := sources.Listing{
		Meta:           sources.Meta{SchemaVersion: 1, Source: "ton", Provider: "tonapi", ObservedAt: observedAt},
		GiftID:         giftID,
		Slug:           slug,
		Num:            num,
		Market:         obs.Market,
		Currency:       obs.Currency,
		PriceNative:    obs.PriceNative,
		ListedAt:       observedAt,
		PriceChangedAt: observedAt,
	}
	if listing.Validate(observedAt) != nil {
		return sources.Listing{}, ErrInvalid
	}
	return listing, nil
}
