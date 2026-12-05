package toncenter

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/lochin-app/lochin/api"
)

const telemintCatalogHash = "a7a2616a4d639a076c2f67e7cce0423fd2a1c2ee550ad651c1eda16ee13bcaca"

func auctionGetterWire() []byte {
	return []byte(`{"ok":true,"result":{"exit_code":0,"stack":[{"PRIVATE_SECRET":"bidder slot deliberately not decoded"},["num","0x20000000000001"],["num","0"],["num","1329227995784915872903807060280344575"],["num","0xffffffff"]],"raw_state":"PRIVATE_SECRET"},"address_book":{"PRIVATE_SECRET":{}}}`)
}

func auctionGetterFixture(t testing.TB, name string) AuctionGetterSample {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../tests/fixtures/ton-auction-getters", name+".json"))
	var sample AuctionGetterSample
	if err != nil || json.Unmarshal(data, &sample) != nil {
		t.Fatal("invalid synthetic auction getter fixture", name)
	}
	return sample
}

func TestPinnedAuctionCatalogChecksExactBytesAndReturnsCopies(t *testing.T) {
	catalog, err := readAuctionCatalog(api.TelemintReferences())
	if err != nil || len(catalog) != 3 {
		t.Fatal("pinned reference failed integrity checks", err)
	}
	for hash, expected := range catalog {
		ref, err := AuctionABIForCodeHash(hash)
		if err != nil || ref == nil || *ref != expected || ref.Validate() != nil {
			t.Fatal("catalog lookup lost reference identity")
		}
		ref.Contract = "MUTATED"
		again, _ := AuctionABIForCodeHash(hash)
		if again.Contract != expected.Contract {
			t.Fatal("caller mutated shared catalog state")
		}
	}
	if ref, err := AuctionABIForCodeHash(strings.Repeat("0", 64)); err != nil || ref != nil {
		t.Fatal("unknown hash guessed an ABI")
	}
	if _, err := AuctionABIForCodeHash(strings.ToUpper(telemintCatalogHash)); err == nil {
		t.Fatal("noncanonical hash accepted")
	}
	for _, name := range []string{"pin.json", "info.toml", "telemint_nft_item.types.tolk", "telegram_gift_nft_item.types.tolk", "LICENSE.txt"} {
		for _, remove := range []bool{false, true} {
			copyFS := fstest.MapFS{}
			_ = fs.WalkDir(api.TelemintReferences(), ".", func(path string, entry fs.DirEntry, err error) error {
				if err == nil && !entry.IsDir() {
					data, _ := fs.ReadFile(api.TelemintReferences(), path)
					copyFS[path] = &fstest.MapFile{Data: data}
				}
				return err
			})
			if remove {
				delete(copyFS, name)
			} else {
				copyFS[name].Data = append(copyFS[name].Data, '\n')
			}
			if _, err := readAuctionCatalog(copyFS); err == nil {
				t.Fatal("missing/tampered embedded reference accepted", name)
			}
		}
	}
}

func TestAuctionGetterSelectsNumericSlotsAndNeverRetainsBidder(t *testing.T) {
	value, err := DecodeAuctionGetter(auctionGetterWire(), telemintCatalogHash)
	if err != nil || value.State.Bid == nil || *value.State.Bid != "9007199254740993" || value.State.BidTS == nil || *value.State.BidTS != 0 || value.State.EndTimeUnix == nil || *value.State.EndTimeUnix != 4294967295 || value.Dataset != "unattributed-ton-auction-getter-v1" || value.DeploymentVerified || value.Facts.Outcome != "unavailable" {
		t.Fatal("getter projection lost exact source facts or inferred provenance", err)
	}
	data, _ := json.Marshal(value)
	for _, forbidden := range []string{"PRIVATE_SECRET", "bidder", "address", "raw_state", "stack", "winner", "freshness", "finality", "currency"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatal("private or unverified fields entered numeric getter projection")
		}
	}
	for _, fixture := range []string{"telemint", "gift_v1", "gift_v2_pending", "zero", "no_auction", "failed"} {
		sample := auctionGetterFixture(t, fixture)
		data, _ := json.Marshal(sample)
		var replay AuctionGetterSample
		if json.Unmarshal(data, &replay) != nil || replay.Facts.Outcome != "unavailable" || replay.DeploymentVerified {
			t.Fatal("fixture cannot replay or claims deployment/lifecycle proof")
		}
	}
}

func TestAuctionGetterFailuresDoNotRetainStacksOrFabricateZero(t *testing.T) {
	for _, code := range []int32{219, 333} {
		wire, _ := json.Marshal(map[string]any{"ok": true, "result": map[string]any{"exit_code": code, "stack": []any{"PRIVATE_SECRET"}}})
		sample, err := DecodeAuctionGetter(wire, telemintCatalogHash)
		if err != nil || sample.State.Bid != nil || sample.State.BidTS != nil || sample.State.MinBid != nil || sample.State.EndTimeUnix != nil || sample.Facts.Status != "unavailable" {
			t.Fatal("failed getter fabricated numeric fields or retained error stack")
		}
		if code == 219 && sample.Facts.Reason != "no_auction_reported" {
			t.Fatal("pinned no-auction exit code lost")
		}
	}
	for _, pair := range [][2]string{
		{`"0x20000000000001"`, `9007199254740993`},
		{`"0x20000000000001"`, `"-1"`},
		{`"0x20000000000001"`, `"1329227995784915872903807060280344576"`},
		{`"0xffffffff"`, `"4294967296"`},
		{`"0xffffffff"`, `"-1"`},
		{`["num","0"]`, `["num","4294967296"]`},
		{`"exit_code":0`, `"Exit_Code":0`},
		{`"exit_code":0`, `"exit_code":0,"exit_code":0`},
		{`"stack":`, `"Stack":`},
		{`"ok":true`, `"ok":false`},
	} {
		if _, err := DecodeAuctionGetter([]byte(strings.Replace(string(auctionGetterWire()), pair[0], pair[1], 1)), telemintCatalogHash); err == nil {
			t.Fatal("malformed, aliased or lossy getter accepted")
		}
	}
	for _, wire := range []string{`{}`, `{"ok":true,"result":{"exit_code":0,"stack":[]}}`, `{"ok":true,"result":{"exit_code":0,"stack":[0,0,0,0,0,0]}}`, string(auctionGetterWire()) + `{}`} {
		if _, err := DecodeAuctionGetter([]byte(wire), telemintCatalogHash); err == nil {
			t.Fatal("missing/ambiguous getter accepted")
		}
	}
	if _, err := DecodeAuctionGetter(auctionGetterWire(), strings.Repeat("0", 64)); err == nil {
		t.Fatal("unknown hash decoded using an invented ABI")
	}
}

func TestAuctionGetterSampleRejectsPrivateFieldsAndReferenceTampering(t *testing.T) {
	base, _ := json.Marshal(auctionGetterFixture(t, "telemint"))
	for _, scenario := range []string{"private", "nested", "missing", "alias", "contract", "hash", "revision", "types", "method", "deployment", "dataset", "outcome", "overflow", "failure_values"} {
		var wire map[string]any
		_ = json.Unmarshal(base, &wire)
		state := wire["state"].(map[string]any)
		ref := wire["reference"].(map[string]any)
		switch scenario {
		case "private":
			wire["bidder"] = "PRIVATE_SECRET"
		case "nested":
			state["bidder_address"] = "PRIVATE_SECRET"
		case "missing":
			delete(state, "bid_ts")
		case "alias":
			state["Bid"] = state["bid"]
			delete(state, "bid")
		case "contract":
			ref["contract"] = "Unknown"
		case "hash":
			ref["code_hash"] = strings.Repeat("0", 64)
		case "revision":
			ref["catalog_revision"] = strings.Repeat("0", 40)
		case "types":
			ref["types_sha256"] = strings.Repeat("0", 64)
		case "method":
			ref["method"] = "get_nft_data"
		case "deployment":
			wire["deployment_verified"] = true
		case "dataset":
			wire["dataset"] = "recorded-ton-auction-getter-v1"
		case "outcome":
			wire["facts"].(map[string]any)["outcome"] = "sold"
		case "overflow":
			state["bid"] = "1329227995784915872903807060280344576"
		case "failure_values":
			state["exit_code"] = 219
		}
		data, _ := json.Marshal(wire)
		var sample AuctionGetterSample
		if json.Unmarshal(data, &sample) == nil {
			t.Fatal("private/tampered getter sample accepted", scenario)
		}
	}
}

func BenchmarkDecodeAuctionGetter(b *testing.B) {
	wire := auctionGetterWire()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := DecodeAuctionGetter(wire, telemintCatalogHash); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzAuctionGetter(f *testing.F) {
	f.Add(auctionGetterWire())
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if sample, err := DecodeAuctionGetter(data, telemintCatalogHash); err == nil {
			encoded, _ := json.Marshal(sample)
			var replay AuctionGetterSample
			if json.Unmarshal(encoded, &replay) != nil || replay.Validate() != nil {
				t.Fatal("accepted getter cannot replay")
			}
		}
	})
}
