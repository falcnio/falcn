package normalize

import (
	"testing"

	"github.com/lochin-app/lochin/libs/events"
)

func TestNameStateChangedConverter(t *testing.T) {
	price := "500"
	payload := events.NameStateChangedPayload{Kind: "username", Value: "alice_1", ToState: "auction", PriceNative: &price, Currency: func() *string { s := "GRAM"; return &s }()}
	event, err := NameStateChanged(payload, "ton", observed, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if event.EventType != "name.state_changed" || event.AssetType != events.Username || event.Source != "ton" {
		t.Fatalf("envelope=%+v", event.Envelope)
	}
	again, err := NameStateChanged(payload, "ton", observed, testNow)
	if err != nil || again.EventID != event.EventID {
		t.Fatalf("identity unstable: err=%v", err)
	}
	numberPayload := events.NameStateChangedPayload{Kind: "number", Value: "8881234", ToState: "available"}
	numberEvent, err := NameStateChanged(numberPayload, "telegram", observed, testNow)
	if err != nil || numberEvent.AssetType != events.Number {
		t.Fatalf("number event=%+v err=%v", numberEvent.Envelope, err)
	}
	if _, err := NameStateChanged(payload, "carrier-pigeon", observed, testNow); err == nil {
		t.Fatal("unknown source accepted")
	}
}
