package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/events"
)

func metadata(name, image, model, symbol, backdrop string) json.RawMessage {
	data, _ := json.Marshal(map[string]any{
		"name": name, "image": image,
		"original_details": map[string]string{"sender_name": "Never read"},
		"attributes": []map[string]string{
			{"trait_type": "Model", "value": model},
			{"trait_type": "Backdrop", "value": backdrop},
			{"trait_type": "Symbol", "value": symbol},
		},
	})
	return data
}

const media = "https://nft.fragment.com/gift/fixturebloom-"

// gift is the metadata of FixtureBloom-num with the given model.
func gift(num, model string) json.RawMessage {
	return metadata("Fixture Bloom #"+num, media+num+".webp", model, "Orbit", "Slate")
}

func TestChainGiftOf(t *testing.T) {
	good := gift("12", "Alpha")
	got, ok := chainGiftOf("FixtureBloom", good)
	if want := (chainGift{Num: 12, Model: "Alpha", Pattern: "Orbit", Backdrop: "Slate"}); !ok || got != want {
		t.Fatalf("gift=%+v ok=%v", got, ok)
	}
	for name, raw := range map[string]json.RawMessage{
		"no number":         metadata("Fixture Bloom", media+"12.webp", "Alpha", "Orbit", "Slate"),
		"leading zero":      metadata("Fixture Bloom #012", media+"012.webp", "Alpha", "Orbit", "Slate"),
		"zero":              metadata("Fixture Bloom #0", media+"0.webp", "Alpha", "Orbit", "Slate"),
		"number disagrees":  metadata("Fixture Bloom #12", media+"13.webp", "Alpha", "Orbit", "Slate"),
		"longer number":     metadata("Fixture Bloom #1", media+"12.webp", "Alpha", "Orbit", "Slate"),
		"other collection":  metadata("Fixture Bloom #12", "https://nft.fragment.com/gift/other-12.webp", "Alpha", "Orbit", "Slate"),
		"no backdrop":       metadata("Fixture Bloom #12", media+"12.webp", "Alpha", "Orbit", ""),
		"two models":        json.RawMessage(strings.Replace(string(good), `"Symbol"`, `"Model"`, 1)),
		"not an object":     json.RawMessage(`"text"`),
		"no metadata":       nil,
		"other trait types": json.RawMessage(`{"name":"Fixture Bloom #12","image":"` + media + `12.webp","attributes":[]}`),
	} {
		if got, ok := chainGiftOf("FixtureBloom", raw); ok {
			t.Errorf("%s: read %+v", name, got)
		}
	}
	if _, ok := chainGiftOf("", good); ok {
		t.Error("read a gift without an observed prefix")
	}
}

type fakeStore struct {
	events  []events.Event
	deduped bool
	err     error
}

func (f *fakeStore) Append(_ context.Context, e events.Event, _ time.Time) (events.Event, bool, error) {
	if f.err == nil && !f.deduped {
		f.events = append(f.events, e)
	}
	return e, f.deduped, f.err
}

func fixtureTrait(id int64, name, document string, rarity any) storedTrait {
	facts := events.MintedAttribute{Name: name, DocumentID: document}
	switch r := rarity.(type) {
	case int:
		permille := uint16(r)
		facts.RarityPermille = &permille
	case string:
		facts.RarityTier = r
	}
	return storedTrait{id: id, facts: facts}
}

// fixtureSweep has gift 1 stored without an address, gift 2 stored with one,
// and a crafted model beside the ordinary one.
func fixtureSweep(store appender, known map[string]knownItem) *collectionSweep {
	backdropID := uint32(7)
	backdrop := fixtureTrait(3, "Slate", "", 20)
	backdrop.facts.BackdropID = &backdropID
	backdrop.facts.Colors = &events.MintedColors{Center: "#101010", Edge: "#202020", Pattern: "#303030", Text: "#ffffff"}
	record := &collectionRecord{
		prefix: "FixtureBloom",
		items: map[uint32]storedItem{
			1: {model: 1, pattern: 2, backdrop: 3, state: itemInTelegram},
			2: {model: 1, pattern: 2, backdrop: 3, state: itemOnChain, addressed: true},
		},
		traits: map[trait]storedTrait{
			{kindModel, "Alpha"}:    fixtureTrait(1, "Alpha", "11", 15),
			{kindModel, "Forged"}:   fixtureTrait(4, "Forged", "44", "legendary"),
			{kindPattern, "Orbit"}:  fixtureTrait(2, "Orbit", "22", 30),
			{kindBackdrop, "Slate"}: backdrop,
		},
		absent: map[trait]bool{},
	}
	return &collectionSweep{
		giftID: "5000000000000000001", known: known, stored: record, counts: &unknownCounts{},
		summary: &runSummary{}, store: store, mint: true,
	}
}

func address(c string) string { return "0:" + strings.Repeat(c, 64) }

func TestSweepKnownNFT(t *testing.T) {
	store := &fakeStore{}
	stored := knownItem{GiftID: "5000000000000000001", Slug: "FixtureBloom-2", Num: 2, NFTAddress: address("2")}
	sweep := fixtureSweep(store, map[string]knownItem{address("2"): stored})
	got, ok := sweep.giftOf(context.Background(), address("2"), gift("2", "Alpha"), time.Now())
	if !ok || got.Slug != stored.Slug || len(store.events) != 0 || sweep.summary.Matched != 1 || sweep.summary.GiftsRecorded != 0 {
		t.Fatalf("got=%+v ok=%v events=%d summary=%+v", got, ok, len(store.events), *sweep.summary)
	}
}

func TestSweepUnknownNFT(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	store := &fakeStore{}
	sweep := fixtureSweep(store, map[string]knownItem{})
	item, ok := sweep.giftOf(context.Background(), address("5"), gift("5", "Alpha"), now)
	if !ok || item.Slug != "FixtureBloom-5" || item.Num != 5 || item.State != itemOnChain || item.Owner != nil {
		t.Fatalf("item=%+v ok=%v", item, ok)
	}
	if len(store.events) != 1 || sweep.summary.GiftsRecorded != 1 || sweep.summary.Matched != 0 {
		t.Fatalf("events=%d summary=%+v", len(store.events), *sweep.summary)
	}
	event := store.events[0]
	var payload events.ItemMintedPayload
	if err := json.Unmarshal(event.Payload, &payload); err != nil || payload.Validate() != nil {
		t.Fatalf("payload %s: %v", event.Payload, err)
	}
	if event.EventType != "item.minted" || event.Source != "ton" || payload.Custody != events.CustodyOnChain ||
		payload.Origin != events.OriginUpgrade || payload.NFTAddress == nil || *payload.NFTAddress != address("5") ||
		payload.Attributes.Model.DocumentID != "11" || *payload.Attributes.Model.RarityPermille != 15 ||
		strings.Contains(string(event.Payload), "Never read") {
		t.Fatalf("event=%+v payload=%s", event.Envelope, event.Payload)
	}
	// A second NFT claiming the same number is left alone.
	if _, ok := sweep.giftOf(context.Background(), address("6"), gift("5", "Alpha"), now); ok || len(store.events) != 1 {
		t.Fatal("a number was stored twice")
	}
	// A crafted model marks the gift crafted.
	if _, ok := sweep.giftOf(context.Background(), address("7"), gift("7", "Forged"), now); !ok {
		t.Fatal("crafted gift left out")
	}
	if err := json.Unmarshal(store.events[1].Payload, &payload); err != nil || payload.Origin != events.OriginCraft || sweep.counts.Crafted != 1 {
		t.Fatalf("crafted payload=%s counts=%+v", store.events[1].Payload, *sweep.counts)
	}
	// Reading the same NFT again builds the same event.
	again := &fakeStore{}
	fixtureSweep(again, map[string]knownItem{}).giftOf(context.Background(), address("5"), gift("5", "Alpha"), now.Add(time.Hour))
	if again.events[0].EventID != event.EventID || string(again.events[0].Payload) != string(event.Payload) {
		t.Fatalf("not a redelivery: %s", again.events[0].Payload)
	}
}

func TestSweepGiftStoredWithoutAddress(t *testing.T) {
	store := &fakeStore{}
	sweep := fixtureSweep(store, map[string]knownItem{})
	item, ok := sweep.giftOf(context.Background(), address("1"), gift("1", "Alpha"), time.Now())
	if !ok || item.State != itemInTelegram || len(store.events) != 1 || sweep.summary.AddressesLinked != 1 || sweep.summary.GiftsRecorded != 0 {
		t.Fatalf("item=%+v ok=%v summary=%+v", item, ok, *sweep.summary)
	}
}

func TestSweepLeavesAlone(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	for name, test := range map[string]struct {
		raw    json.RawMessage
		change func(*collectionSweep)
		counts unknownCounts
	}{
		"unreadable": {raw: nil, counts: unknownCounts{Unknown: 1, Unreadable: 1}},
		"trait never stored": {raw: gift("5", "Beta"),
			counts: unknownCounts{Unknown: 1, NotOnRecord: 1, MissingModel: 1, MissingNames: 1}},
		"stored under another address": {raw: gift("2", "Alpha"),
			counts: unknownCounts{Unknown: 1, OnRecordOtherAddress: 1}},
		"stored with other traits": {raw: gift("1", "Forged"),
			counts: unknownCounts{Unknown: 1, OnRecordNoAddress: 1, OnRecordTraitsDiffer: 1}},
		"without -mint": {raw: gift("5", "Alpha"), change: func(s *collectionSweep) { s.mint = false },
			counts: unknownCounts{Unknown: 1, NotOnRecord: 1, TraitsStored: 1}},
	} {
		store := &fakeStore{}
		sweep := fixtureSweep(store, map[string]knownItem{})
		if test.change != nil {
			test.change(sweep)
		}
		if _, ok := sweep.giftOf(ctx, address("5"), test.raw, now); ok || len(store.events) != 0 {
			t.Errorf("%s: recorded", name)
		}
		if *sweep.counts != test.counts {
			t.Errorf("%s: counts=%+v", name, *sweep.counts)
		}
	}
	// A run that only counts loads nothing and stores nothing.
	off := &collectionSweep{known: map[string]knownItem{}, summary: &runSummary{}, mint: false}
	if _, ok := off.giftOf(ctx, address("5"), gift("5", "Alpha"), now); ok {
		t.Error("recorded without -mint or -dry-run")
	}
}

func TestSweepLimitDedupeAndErrors(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	store := &fakeStore{}
	sweep := fixtureSweep(store, map[string]knownItem{})
	sweep.limit = 1
	sweep.giftOf(ctx, address("5"), gift("5", "Alpha"), now)
	if _, ok := sweep.giftOf(ctx, address("6"), gift("6", "Alpha"), now); ok || len(store.events) != 1 || sweep.summary.OverLimit != 1 {
		t.Fatalf("limit ignored: %+v", *sweep.summary)
	}
	// An event an earlier run appended does not count toward the limit.
	sweep = fixtureSweep(&fakeStore{deduped: true}, map[string]knownItem{})
	sweep.limit = 1
	for _, num := range []string{"5", "6"} {
		if _, ok := sweep.giftOf(ctx, address(num), gift(num, "Alpha"), now); ok {
			t.Fatal("holder recorded again")
		}
	}
	if sweep.summary.RecordsDeduped != 2 || sweep.summary.GiftsRecorded != 0 || sweep.summary.OverLimit != 0 {
		t.Fatalf("summary=%+v", *sweep.summary)
	}
	sweep = fixtureSweep(&fakeStore{err: errors.New("down")}, map[string]knownItem{})
	if _, ok := sweep.giftOf(ctx, address("5"), gift("5", "Alpha"), now); ok || sweep.summary.Skipped != 1 {
		t.Fatalf("summary=%+v", *sweep.summary)
	}
	// A dry run builds the event and appends nothing.
	dry := &fakeStore{}
	sweep = fixtureSweep(dry, map[string]knownItem{})
	sweep.dryRun = true
	if _, ok := sweep.giftOf(ctx, address("5"), gift("5", "Alpha"), now); !ok || len(dry.events) != 0 || sweep.summary.GiftsRecorded != 1 {
		t.Fatalf("summary=%+v", *sweep.summary)
	}
}

func TestSweepComparesKnownGiftsInADryRun(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	sweep := fixtureSweep(&fakeStore{}, map[string]knownItem{address("2"): {Num: 2}})
	sweep.dryRun = true
	sweep.giftOf(ctx, address("2"), gift("2", "Alpha"), now)
	sweep.giftOf(ctx, address("2"), gift("2", "Forged"), now)
	if sweep.counts.Checked != 2 || sweep.counts.Differs != 1 {
		t.Fatalf("counts=%+v", *sweep.counts)
	}
}
