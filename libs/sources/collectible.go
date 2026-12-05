package sources

import (
	"regexp"
	"time"

	"github.com/lochin-app/lochin/libs/ids"
	"github.com/lochin-app/lochin/libs/money"
)

var cryptoCode = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,15}$`)

// SourceCryptoPrice preserves the method's smallest units and exact currency
// name. The method does not supply a scale; neither TON nor another name is
// silently converted to Lochin's provisional GRAM convention.
type SourceCryptoPrice struct {
	Currency   string  `json:"currency"`
	MinorUnits string  `json:"minor_units"`
	Exponent   *uint8  `json:"exponent"`
	Decimal    *string `json:"decimal"`
}

func (p SourceCryptoPrice) Validate() error {
	if !cryptoCode.MatchString(p.Currency) || !valueMinor(p.MinorUnits) || p.Exponent != nil || p.Decimal != nil {
		return ErrInvalidObservation
	}
	return nil
}

func (p *SourceCryptoPrice) UnmarshalJSON(data []byte) error {
	type plain SourceCryptoPrice
	var value plain
	if DecodeObject(data, &value, []string{"currency", "minor_units", "exponent", "decimal"}, []string{"exponent", "decimal"}) != nil {
		return ErrInvalidObservation
	}
	*p = SourceCryptoPrice(value)
	return p.Validate()
}

// CollectiblePurchase is a session-visible Fragment purchase observation,
// associated with the request's collectible. It is not current ownership,
// assignment, an active listing, an independently verified sale or coverage.
// Telegram profile identifiers, wallets and source URLs are absent by design.
type CollectiblePurchase struct {
	Meta
	AssetType   string            `json:"asset_type"`
	Value       string            `json:"value"`
	PurchasedAt time.Time         `json:"purchased_at"`
	FiatPrice   money.Fiat        `json:"fiat_price"`
	CryptoPrice SourceCryptoPrice `json:"crypto_price"`
}

func (p CollectiblePurchase) Validate(now time.Time) error {
	var canonical string
	var err error
	switch p.AssetType {
	case "username":
		canonical, err = ids.Username(p.Value)
	case "number":
		canonical, err = ids.Number(p.Value)
	default:
		return ErrInvalidObservation
	}
	if err != nil || canonical != p.Value || p.Meta.Validate(now, "telegram") != nil || p.PurchasedAt.Unix() <= 0 || p.PurchasedAt.Unix() > 2147483647 || p.PurchasedAt.Nanosecond() != 0 || p.PurchasedAt.After(p.ObservedAt) || !valueMinor(p.FiatPrice.MinorUnits()) || p.CryptoPrice.Validate() != nil {
		return ErrInvalidObservation
	}
	return nil
}

func (p *CollectiblePurchase) UnmarshalJSON(data []byte) error {
	type plain CollectiblePurchase
	var value plain
	if DecodeObject(data, &value, []string{"schema_version", "source", "provider", "observed_at", "asset_type", "value", "purchased_at", "fiat_price", "crypto_price"}, nil) != nil {
		return ErrInvalidObservation
	}
	*p = CollectiblePurchase(value)
	return p.Validate(p.ObservedAt)
}
