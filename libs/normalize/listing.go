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
	key := fmt.Sprintf("listing.created:%s:%s:%d:%d:%s:%s:%s", l.Slug, l.Market, l.ListedAt.UnixNano(), l.PriceChangedAt.UnixNano(), l.PriceNative, optStr(l.Currency2), optStr(l.PriceNative2))
	envelope, err := listingEnvelope("listing.created", key, l.Meta.Source, l.PriceChangedAt, l.ObservedAt)
	if err != nil {
		return events.Event{}, err
	}
	payload := events.ListingCreatedPayload{
		GiftID: l.GiftID, Slug: l.Slug, Num: l.Num, Market: l.Market, Currency: l.Currency,
		PriceNative: l.PriceNative, Currency2: l.Currency2, PriceNative2: l.PriceNative2,
		MissedCount: missedPtr(l.MissedCount),
		ListedAt:    l.ListedAt, PriceChangedAt: l.PriceChangedAt,
	}
	if payload.Validate() != nil {
		return events.Event{}, events.ErrInvalidPayload
	}
	return build(envelope, payload)
}

func missedPtr(n int) *int {
	if n <= 0 {
		return nil
	}
	return &n
}

func optStr(v *string) string {
	if v == nil {
		return "-"
	}
	return *v
}

// ListingPriceChanged builds listing.price_changed. previousPrice may be nil
// when the prior price was never observed; it is never guessed.
func ListingPriceChanged(l sources.Listing, previousPrice *string, now time.Time) (events.Event, error) {
	return listingPriceChanged(l, previousPrice, nil, nil, now)
}

// ListingPriceChangedWithSecondary is ListingPriceChanged plus the prior
// secondary price (nil when never observed).
func ListingPriceChangedWithSecondary(l sources.Listing, previousPrice, previousPrice2 *string, now time.Time) (events.Event, error) {
	return listingPriceChanged(l, previousPrice, previousPrice2, nil, now)
}

// ListingPriceChangedFull additionally carries the absolute missed-sweep
// count for sweep refresh events (0 = seen again, N = Nth consecutive
// complete sweep without this listing).
func ListingPriceChangedFull(l sources.Listing, previousPrice, previousPrice2 *string, missedCount *int, now time.Time) (events.Event, error) {
	return listingPriceChanged(l, previousPrice, previousPrice2, missedCount, now)
}

// ListingStaleMarked builds the floor-pass stale refresh for a previous
// listing: same prices/times as observed before, StaleMark set. The
// projector touches only is_stale + last_seq for these.
func ListingStaleMarked(prev sources.Listing, now time.Time) (events.Event, error) {
	return listingPriceChangedStale(prev, &prev.PriceNative, prev.PriceNative2, nil, true, now)
}

func listingPriceChanged(l sources.Listing, previousPrice, previousPrice2 *string, missedCount *int, now time.Time) (events.Event, error) {
	return listingPriceChangedStale(l, previousPrice, previousPrice2, missedCount, false, now)
}

func listingPriceChangedStale(l sources.Listing, previousPrice, previousPrice2 *string, missedCount *int, staleMark bool, now time.Time) (events.Event, error) {
	if l.Validate(now) != nil {
		return events.Event{}, sources.ErrInvalidObservation
	}
	old := optStr(previousPrice)
	missedKey := "-"
	if missedCount != nil {
		missedKey = fmt.Sprint(*missedCount)
	}
	staleKey := ""
	if staleMark {
		staleKey = ":stale"
	}
	key := fmt.Sprintf("listing.price_changed:%s:%s:%d:%s:%s:%s:%s:%s:%s%s", l.Slug, l.Market, l.PriceChangedAt.UnixNano(), old, l.PriceNative, optStr(l.Currency2), optStr(l.PriceNative2), optStr(previousPrice2), missedKey, staleKey)
	envelope, err := listingEnvelope("listing.price_changed", key, l.Meta.Source, l.PriceChangedAt, l.ObservedAt)
	if err != nil {
		return events.Event{}, err
	}
	payload := events.ListingPriceChangedPayload{
		GiftID: l.GiftID, Slug: l.Slug, Num: l.Num, Market: l.Market, Currency: l.Currency,
		OldPriceNative: previousPrice, NewPriceNative: l.PriceNative,
		Currency2: l.Currency2, PriceNative2: l.PriceNative2, OldPriceNative2: previousPrice2,
		MissedCount: missedCount, StaleMark: staleMark,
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
