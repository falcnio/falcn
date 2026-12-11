package normalize

import (
	"fmt"
	"time"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/sources"
)

func listingEnvelope(eventType, key, source string, happenedAt, observedAt time.Time) (events.Envelope, error) {
	id, err := events.ID(source, key)
	if err != nil {
		return events.Envelope{}, events.ErrInvalidPayload
	}
	return events.Envelope{
		EventID: id, EventType: eventType, AssetType: events.Gift,
		EventTime: happenedAt, IngestedAt: observedAt,
		Source: source, Finality: events.Final, SchemaVersion: 1,
	}, nil
}

// ListingCreated builds listing.created from one observed listing.
func ListingCreated(l sources.Listing, now time.Time) (events.Event, error) {
	if l.Validate(now) != nil {
		return events.Event{}, sources.ErrInvalidObservation
	}
	key := fmt.Sprintf("listing.created:%s:%s:%d:%d:%s", l.Slug, l.Market, l.ListedAt.UnixNano(), l.PriceChangedAt.UnixNano(), l.PriceNative)
	envelope, err := listingEnvelope("listing.created", key, l.Meta.Source, l.PriceChangedAt, l.ObservedAt)
	if err != nil {
		return events.Event{}, err
	}
	payload := events.ListingCreatedPayload{
		GiftID: l.GiftID, Slug: l.Slug, Num: l.Num, Market: l.Market, Currency: l.Currency,
		PriceNative: l.PriceNative, ListedAt: l.ListedAt, PriceChangedAt: l.PriceChangedAt,
	}
	if payload.Validate() != nil {
		return events.Event{}, events.ErrInvalidPayload
	}
	return build(envelope, payload)
}

// ListingPriceChanged builds listing.price_changed. previousPrice may be nil
// when the prior price was never observed; it is never guessed.
func ListingPriceChanged(l sources.Listing, previousPrice *string, now time.Time) (events.Event, error) {
	if l.Validate(now) != nil {
		return events.Event{}, sources.ErrInvalidObservation
	}
	old := "-"
	if previousPrice != nil {
		old = *previousPrice
	}
	key := fmt.Sprintf("listing.price_changed:%s:%s:%d:%s:%s", l.Slug, l.Market, l.PriceChangedAt.UnixNano(), old, l.PriceNative)
	envelope, err := listingEnvelope("listing.price_changed", key, l.Meta.Source, l.PriceChangedAt, l.ObservedAt)
	if err != nil {
		return events.Event{}, err
	}
	payload := events.ListingPriceChangedPayload{
		GiftID: l.GiftID, Slug: l.Slug, Num: l.Num, Market: l.Market, Currency: l.Currency,
		OldPriceNative: previousPrice, NewPriceNative: l.PriceNative,
		ListedAt: l.ListedAt, PriceChangedAt: l.PriceChangedAt,
	}
	if payload.Validate() != nil {
		return events.Event{}, events.ErrInvalidPayload
	}
	return build(envelope, payload)
}

// ListingRemoved builds listing.removed from a poller/adapter observation
// that an active listing is gone. lastPrice is the last observed price when
// known and stays null otherwise.
func ListingRemoved(giftID, slug string, num uint32, market, reason string, lastPrice *string, source string, observedAt, now time.Time) (events.Event, error) {
	if observedAt.IsZero() || observedAt.After(now) || (source != "telegram" && source != "ton") {
		return events.Event{}, sources.ErrInvalidObservation
	}
	payload := events.ListingRemovedPayload{
		GiftID: giftID, Slug: slug, Num: num, Market: market, Reason: reason, PriceNative: lastPrice,
	}
	if payload.Validate() != nil {
		return events.Event{}, events.ErrInvalidPayload
	}
	key := fmt.Sprintf("listing.removed:%s:%s:%s:%d", slug, market, reason, observedAt.UnixNano())
	envelope, err := listingEnvelope("listing.removed", key, source, observedAt, observedAt)
	if err != nil {
		return events.Event{}, err
	}
	return build(envelope, payload)
}
