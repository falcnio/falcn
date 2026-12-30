package eventstore

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/events"
)

// These tests exercise the persistence-boundary validation exactly as
// Append runs it (precheck), without a database: invalid events must be
// rejected here, before any insert can happen.

var precheckNow = time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

func precheckEvent(t *testing.T, eventType string, payload json.RawMessage) events.Event {
	t.Helper()
	id, err := events.ID("ton", "precheck-"+eventType)
	if err != nil {
		t.Fatal(err)
	}
	return events.Event{Envelope: events.Envelope{
		EventID: id, EventType: eventType, AssetType: events.Gift,
		EventTime: precheckNow.Add(-time.Minute), IngestedAt: precheckNow.Add(-time.Second),
		Source: "ton", Finality: events.Pending, SchemaVersion: 1,
	}, Payload: payload}
}

func marshalPayload(t *testing.T, payload any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func validMintedPayload() events.ItemMintedPayload {
	permille := uint16(15)
	backdropID := uint32(77)
	return events.ItemMintedPayload{
		GiftID: "5000000000000000001", Slug: "FixtureBloom-1", Num: 1, Origin: events.OriginUpgrade,
		Attributes: events.MintedAttributes{
			Model:    events.MintedAttribute{Name: "Alpha", RarityPermille: &permille, DocumentID: "6000000000000000001"},
			Pattern:  events.MintedAttribute{Name: "Orbit", RarityTier: "rare", DocumentID: "6000000000000000002"},
			Backdrop: events.MintedAttribute{Name: "Charcoal", RarityTier: "uncommon", BackdropID: &backdropID, Colors: &events.MintedColors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
		},
	}
}

func validListingTimes() (time.Time, time.Time) {
	when := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	return when, when.Add(time.Hour)
}

func TestPrecheckAcceptsValidTypedPayloads(t *testing.T) {
	listedAt, changedAt := validListingTimes()
	wallet := "0:" + strings.Repeat("3", 64)
	price := "500"
	gram := "GRAM"
	issuedNew, totalNew := uint32(0), uint32(5)
	cases := map[string]json.RawMessage{
		"catalog.original_observed": marshalPayload(t, events.OriginalObservedPayload{GiftID: "1", Original: events.OriginalGift{DocumentID: "2", Stars: "100", MIMEType: "application/x-tgsticker"}}),
		"catalog.collection_added":  marshalPayload(t, events.CollectionAddedPayload{GiftID: "1"}),
		"catalog.supply_changed":    marshalPayload(t, events.SupplyChangedPayload{GiftID: "1", NewIssued: &issuedNew, NewTotal: &totalNew}),
		"item.minted":               marshalPayload(t, validMintedPayload()),
		"item.owner_changed": marshalPayload(t, events.OwnerChangedPayload{
			NFTAddress: "0:" + strings.Repeat("1", 64), CollectionAddress: "0:" + strings.Repeat("c", 64),
			ToWallet: &wallet, TxHash: strings.Repeat("a", 64), LT: "7",
		}),
		"listing.created": marshalPayload(t, events.ListingCreatedPayload{
			GiftID: "5000000000000000001", Slug: "FixtureBloom-1", Num: 1, Market: "mrkt",
			Currency: "GRAM", PriceNative: "1250000000000", ListedAt: listedAt, PriceChangedAt: changedAt,
		}),
		"listing.price_changed": marshalPayload(t, events.ListingPriceChangedPayload{
			GiftID: "5000000000000000001", Slug: "FixtureBloom-1", Num: 1, Market: "mrkt",
			Currency: "GRAM", NewPriceNative: "999", ListedAt: listedAt, PriceChangedAt: changedAt,
		}),
		"listing.removed": marshalPayload(t, events.ListingRemovedPayload{
			GiftID: "5000000000000000001", Slug: "FixtureBloom-1", Num: 1, Market: "mrkt", Reason: events.ListingRemovedDelisted,
		}),
		"name.state_changed": marshalPayload(t, events.NameStateChangedPayload{
			Kind: events.NameUsername, Value: "alice_1", ToState: "auction", PriceNative: &price, Currency: &gram,
		}),
	}
	for eventType, payload := range cases {
		if err := precheck(precheckEvent(t, eventType, payload), precheckNow); err != nil {
			t.Errorf("%s: valid typed payload rejected: %v", eventType, err)
		}
	}
}

// Known types without a typed payload struct yet keep the bounded-JSON
// fallback (documented limitation): the envelope type is known, but no
// per-family contract exists to enforce.
func TestPrecheckKnownUntypedFallsBackToBoundedJSON(t *testing.T) {
	event := precheckEvent(t, "sale.completed", json.RawMessage(`{"note":"bounded only"}`))
	if err := precheck(event, precheckNow); err != nil {
		t.Fatalf("known untyped family rejected: %v", err)
	}
}

func TestPrecheckRejectsInvalidTypedPayloads(t *testing.T) {
	listedAt, changedAt := validListingTimes()
	badMinted := validMintedPayload()
	badMinted.Num = 2 // slug says 1
	cases := map[string]struct {
		eventType string
		payload   json.RawMessage
	}{
		"collection noncanonical gift id": {"catalog.collection_added", json.RawMessage(`{"gift_id":"01","title":null}`)},
		"collection gift id wrong type":   {"catalog.collection_added", json.RawMessage(`{"gift_id":1,"title":null}`)},
		"original credential":             {"catalog.original_observed", json.RawMessage(`{"gift_id":"1","title":null,"original":{"document_id":"2","mime_type":"image/webp","stars":"100","file_reference":"secret"}}`)},
		"collection unknown field":        {"catalog.collection_added", json.RawMessage(`{"gift_id":"1","title":null,"sender":"mallory"}`)},
		"supply no change":                {"catalog.supply_changed", json.RawMessage(`{"gift_id":"1","old_issued":3,"new_issued":3,"old_total":9,"new_total":9}`)},
		"supply issued above total":       {"catalog.supply_changed", json.RawMessage(`{"gift_id":"1","old_issued":null,"new_issued":10,"old_total":null,"new_total":9}`)},
		"minted slug num mismatch":        {"item.minted", marshalPayload(t, badMinted)},
		"owner minimal lt only":           {"item.owner_changed", json.RawMessage(`{"lt":"7"}`)},
		"owner walletless transfer": {"item.owner_changed", marshalPayload(t, events.OwnerChangedPayload{
			NFTAddress: "0:" + strings.Repeat("1", 64), CollectionAddress: "0:" + strings.Repeat("c", 64),
			TxHash: strings.Repeat("a", 64), LT: "7",
		})},
		"owner zero lt": {"item.owner_changed", json.RawMessage(`{"slug":null,"nft_address":"0:` + strings.Repeat("1", 64) +
			`","collection_address":"0:` + strings.Repeat("c", 64) + `","from_wallet":null,"to_wallet":"0:` + strings.Repeat("3", 64) +
			`","tx_hash":"` + strings.Repeat("a", 64) + `","lt":"0","msg_index":0}`)},
		"listing zero price": {"listing.created", marshalPayload(t, events.ListingCreatedPayload{
			GiftID: "5000000000000000001", Slug: "FixtureBloom-1", Num: 1, Market: "mrkt",
			Currency: "GRAM", PriceNative: "0", ListedAt: listedAt, PriceChangedAt: changedAt,
		})},
		"listing unknown market": {"listing.created", marshalPayload(t, events.ListingCreatedPayload{
			GiftID: "5000000000000000001", Slug: "FixtureBloom-1", Num: 1, Market: "unknown-venue",
			Currency: "GRAM", PriceNative: "999", ListedAt: listedAt, PriceChangedAt: changedAt,
		})},
		"listing removed bad reason": {"listing.removed", marshalPayload(t, events.ListingRemovedPayload{
			GiftID: "5000000000000000001", Slug: "FixtureBloom-1", Num: 1, Market: "mrkt", Reason: "vanished",
		})},
		"name uppercase username":     {"name.state_changed", json.RawMessage(`{"kind":"username","value":"Alice","from_state":null,"to_state":"available","price_native":null,"currency":null,"owner_wallet":null,"nft_address":null,"auction_ends_at":null}`)},
		"name price without currency": {"name.state_changed", json.RawMessage(`{"kind":"username","value":"alice_1","from_state":null,"to_state":"auction","price_native":"500","currency":null,"owner_wallet":null,"nft_address":null,"auction_ends_at":null}`)},
		"payload not an object":       {"item.owner_changed", json.RawMessage(`[]`)},
		"payload empty":               {"item.owner_changed", nil},
		"payload trailing data":       {"catalog.collection_added", json.RawMessage(`{"gift_id":"1","title":null} {}`)},
		"payload nested unknown":      {"item.minted", json.RawMessage(`{"gift_id":"1","slug":"FixtureBloom-1","num":1,"nft_address":null,"origin":"upgrade","attributes":{"model":{"name":"A","rarity_permille":1,"rarity_tier":"","document_id":"1","sender":"x"},"pattern":{"name":"B","rarity_permille":1,"rarity_tier":"","document_id":"2"},"backdrop":{"name":"C","rarity_permille":null,"rarity_tier":"rare","backdrop_id":1,"colors":{"center":"#000000","edge":"#000000","pattern":"#000000","text":"#000000"}}}}`)},
	}
	for name, tc := range cases {
		err := precheck(precheckEvent(t, tc.eventType, tc.payload), precheckNow)
		if err == nil {
			t.Errorf("%s: invalid payload accepted", name)
			continue
		}
		if !errors.Is(err, ErrInvalidPayload) {
			t.Errorf("%s: err=%v, want ErrInvalidPayload", name, err)
		}
		if !errors.Is(err, events.ErrInvalidPayload) {
			t.Errorf("%s: err=%v, want match on events.ErrInvalidPayload", name, err)
		}
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err=%v, want match on ErrInvalid", name, err)
		}
	}
}

func TestPrecheckRejectsOversizePayload(t *testing.T) {
	payload := json.RawMessage(`{"gift_id":"` + strings.Repeat("1", events.MaxPayloadBytes) + `","title":null}`)
	err := precheck(precheckEvent(t, "catalog.collection_added", payload), precheckNow)
	if !errors.Is(err, ErrInvalidPayload) {
		t.Fatalf("oversize payload: err=%v, want ErrInvalidPayload", err)
	}
}

func TestPrecheckRejectsUnknownEventType(t *testing.T) {
	event := precheckEvent(t, "bogus.type", json.RawMessage(`{"gift_id":"1"}`))
	err := precheck(event, precheckNow)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown type: err=%v, want ErrInvalid", err)
	}
	if errors.Is(err, ErrInvalidPayload) {
		t.Fatalf("unknown type misclassified as payload error: %v", err)
	}
}
