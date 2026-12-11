package normalize

import (
	"fmt"
	"time"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/sources"
)

// NameStateChanged builds name.state_changed from an observed state change.
// Source is the observing system ("ton" for telemint chain facts, "telegram"
// for Fragment collectible info); asset type follows the name kind.
func NameStateChanged(payload events.NameStateChangedPayload, source string, observedAt, now time.Time) (events.Event, error) {
	if payload.Validate() != nil || observedAt.IsZero() || observedAt.After(now) || (source != "ton" && source != "telegram") {
		return events.Event{}, sources.ErrInvalidObservation
	}
	asset := events.Username
	if payload.Kind == events.NameNumber {
		asset = events.Number
	}
	priceKey := "-"
	if payload.PriceNative != nil {
		priceKey = *payload.PriceNative
	}
	fromKey := "-"
	if payload.FromState != nil {
		fromKey = *payload.FromState
	}
	key := fmt.Sprintf("name.state_changed:%s:%s:%s:%s:%s:%d", payload.Kind, payload.Value, fromKey, payload.ToState, priceKey, observedAt.UnixNano())
	id, err := events.ID(source, key)
	if err != nil {
		return events.Event{}, events.ErrInvalidPayload
	}
	envelope := events.Envelope{
		EventID: id, EventType: "name.state_changed", AssetType: asset,
		EventTime: observedAt, IngestedAt: observedAt,
		Source: source, Finality: events.Final, SchemaVersion: 1,
	}
	return build(envelope, payload)
}
