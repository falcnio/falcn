package main

import (
	"encoding/json"
	"strings"
	"testing"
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

func TestChainGiftOf(t *testing.T) {
	good := metadata("Fixture Bloom #12", media+"12.webp", "Alpha", "Orbit", "Slate")
	gift, ok := chainGiftOf("FixtureBloom", good)
	if want := (chainGift{Num: 12, Model: "Alpha", Pattern: "Orbit", Backdrop: "Slate"}); !ok || gift != want {
		t.Fatalf("gift=%+v ok=%v", gift, ok)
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
		if gift, ok := chainGiftOf("FixtureBloom", raw); ok {
			t.Errorf("%s: read %+v", name, gift)
		}
	}
	if _, ok := chainGiftOf("", good); ok {
		t.Error("read a gift without an observed prefix")
	}
}

func TestUnknownCounts(t *testing.T) {
	record := collectionRecord{
		prefix: "FixtureBloom",
		nums:   map[uint32]bool{1: false, 2: true},
		traits: map[trait]bool{{kindModel, "Alpha"}: true, {kindPattern, "Orbit"}: true, {kindBackdrop, "Slate"}: true},
	}
	var counts unknownCounts
	for _, raw := range []json.RawMessage{
		metadata("Fixture Bloom #1", media+"1.webp", "Alpha", "Orbit", "Slate"),
		metadata("Fixture Bloom #2", media+"2.webp", "Alpha", "Orbit", "Slate"),
		metadata("Fixture Bloom #3", media+"3.webp", "Alpha", "Orbit", "Slate"),
		metadata("Fixture Bloom #4", media+"4.webp", "Beta", "Orbit", "Mist"),
		nil,
	} {
		counts.add(record, raw)
	}
	want := unknownCounts{
		Unknown: 5, Unreadable: 1, OnRecordNoAddress: 1, OnRecordOtherAddress: 1,
		NotOnRecord: 2, TraitsStored: 1, MissingModel: 1, MissingBackdrop: 1,
	}
	if counts != want {
		t.Fatalf("counts=%+v", counts)
	}
}
