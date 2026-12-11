package sources

import (
	"time"
	"unicode/utf8"

	"github.com/lochin-app/lochin/libs/ids"
)

// Listing is one observed marketplace listing fact for a gift slug. Prices
// are exact integer minor-unit strings (Stars whole units; Gram nano-units
// per the provisional money convention). USD conversion is never inferred
// here; adapters that cannot observe a price do not produce this DTO.
type Listing struct {
	Meta
	GiftID         string    `json:"gift_id"`
	Slug           string    `json:"slug"`
	Num            uint32    `json:"num"`
	Market         string    `json:"market"`
	Currency       string    `json:"currency"`
	PriceNative    string    `json:"price_native"`
	ListedAt       time.Time `json:"listed_at"`
	PriceChangedAt time.Time `json:"price_changed_at"`
}

// Known markets (adapter-facing names; projector maps them to plan ids).
var KnownMarkets = map[string]bool{
	"telegram": true, "fragment": true, "getgems": true,
	"mrkt": true, "portals": true, "tonnel": true,
}

func (l Listing) Validate(now time.Time) error {
	if utf8.ValidString(l.Slug) == false {
		return ErrInvalidObservation
	}
	if l.Meta.Validate(now, l.Meta.Source) != nil || !positiveID(l.GiftID) || !validSlugNum(l.Slug, l.Num) ||
		!KnownMarkets[l.Market] || (l.Currency != "STARS" && l.Currency != "GRAM") ||
		!positiveDecimalString(l.PriceNative) ||
		l.ListedAt.IsZero() || l.PriceChangedAt.IsZero() || l.PriceChangedAt.Before(l.ListedAt) ||
		l.ListedAt.After(l.Meta.ObservedAt) || l.PriceChangedAt.After(l.Meta.ObservedAt) {
		return ErrInvalidObservation
	}
	return nil
}

func validSlugNum(slug string, num uint32) bool {
	parsed, err := ids.ParseGiftSlug(slug)
	return err == nil && parsed.Num == num
}

func positiveDecimalString(v string) bool {
	if v == "" || len(v) > 38 {
		return false
	}
	for _, c := range v {
		if c < '0' || c > '9' {
			return false
		}
	}
	if len(v) > 1 && v[0] == '0' {
		return false
	}
	return v != "0"
}
