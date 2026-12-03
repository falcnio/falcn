package sources

import (
	"encoding/json"
	"strconv"
	"time"

	"github.com/lochin-app/lochin/libs/ids"
	"github.com/lochin-app/lochin/libs/money"
)

// GiftValue is Telegram's localized estimate and market summary. It is not a
// Lochin valuation, an FX conversion, or proof of a collection-wide floor in
// another currency. All source minor units remain exact decimal strings.
type GiftValue struct {
	Meta
	GiftID              string       `json:"gift_id"`
	Slug                string       `json:"slug"`
	Estimate            money.Fiat   `json:"estimate"`
	InitialStars        money.Amount `json:"initial_stars"`
	InitialPrice        money.Fiat   `json:"initial_price"`
	InitialSaleAt       *time.Time   `json:"initial_sale_at"`
	LastPrice           *money.Fiat  `json:"last_price"`
	LastSaleAt          *time.Time   `json:"last_sale_at"`
	Floor               *money.Fiat  `json:"floor"`
	Average             *money.Fiat  `json:"average"`
	ListedCount         *uint32      `json:"listed_count"`
	FragmentListedCount *uint32      `json:"fragment_listed_count"`
	LastSaleOnFragment  bool         `json:"last_sale_on_fragment"`
	ValueIsAverage      bool         `json:"value_is_average"`
}

func valueMinor(value string) bool {
	n, err := strconv.ParseInt(value, 10, 64)
	return err == nil && n >= 0 && strconv.FormatInt(n, 10) == value
}

func (v GiftValue) Validate(now time.Time) error {
	_, err := ids.ParseGiftSlug(v.Slug)
	if v.Meta.Validate(now, "telegram") != nil || !positiveID(v.GiftID) || err != nil || v.InitialStars.Currency() != money.Stars || !valueMinor(v.InitialStars.MinorUnits()) {
		return ErrInvalidObservation
	}
	for _, price := range []*money.Fiat{&v.Estimate, &v.InitialPrice, v.LastPrice, v.Floor, v.Average} {
		if price != nil && (price.Currency() != v.Estimate.Currency() || !valueMinor(price.MinorUnits())) {
			return ErrInvalidObservation
		}
	}
	for _, date := range []*time.Time{v.InitialSaleAt, v.LastSaleAt} {
		if date != nil && (date.IsZero() || date.Unix() <= 0 || date.After(v.ObservedAt)) {
			return ErrInvalidObservation
		}
	}
	for _, count := range []*uint32{v.ListedCount, v.FragmentListedCount} {
		if count != nil && *count > 2147483647 {
			return ErrInvalidObservation
		}
	}
	return nil
}

func (v *GiftValue) UnmarshalJSON(data []byte) error {
	type plain GiftValue
	var value plain
	if DecodeObject(data, &value, []string{"schema_version", "source", "provider", "observed_at", "gift_id", "slug", "estimate", "initial_stars", "initial_price", "initial_sale_at", "last_price", "last_sale_at", "floor", "average", "listed_count", "fragment_listed_count", "last_sale_on_fragment", "value_is_average"}, []string{"initial_sale_at", "last_price", "last_sale_at", "floor", "average", "listed_count", "fragment_listed_count"}) != nil {
		return ErrInvalidObservation
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return ErrInvalidObservation
	}
	var stars struct {
		Currency string `json:"currency"`
		Amount   string `json:"amount"`
	}
	if DecodeObject(fields["initial_stars"], &stars, []string{"currency", "amount"}, nil) != nil || stars.Currency != "STARS" {
		return ErrInvalidObservation
	}
	*v = GiftValue(value)
	return v.Validate(v.ObservedAt)
}
