package sources

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func auctionFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../tests/fixtures/telegram-auctions", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct {
		Records []struct{ Observation json.RawMessage }
	}
	if json.Unmarshal(data, &bundle) != nil || len(bundle.Records) != 1 {
		t.Fatal("invalid synthetic auction bundle")
	}
	return bundle.Records[0].Observation
}

func TestGiftAuctionSyntheticReplays(t *testing.T) {
	for _, name := range []string{"active", "finished", "not_modified"} {
		t.Run(name, func(t *testing.T) {
			var value GiftAuction
			if err := json.Unmarshal(auctionFixture(t, name), &value); err != nil || value.Validate(time.Now().UTC()) != nil {
				t.Fatalf("invalid auction replay: %v", err)
			}
			if value.GiftID != "5000000000000000001" {
				t.Fatal("gift identity changed")
			}
			switch name {
			case "active":
				if value.State != "active_or_pending" || value.Active.MinBid.MinorUnits() != "9007199254740993" || value.Active.BidLevels[0].Amount.MinorUnits() != "9223372036854775807" || value.Active.Rounds[0].ExtendTop != nil || *value.Active.Rounds[1].ExtendWindowS != 30 {
					t.Fatal("exact money or round evidence changed")
				}
			case "finished":
				if value.Finished.FragmentListedCount != nil || value.Finished.ListedCount == nil || *value.Finished.ListedCount != 0 {
					t.Fatal("unavailable and observed zero must remain distinct")
				}
			case "not_modified":
				if value.Active != nil || value.Finished != nil || value.RequestedVersion != 7 {
					t.Fatal("control response fabricated a state")
				}
			}
			encoded, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			var roundtrip GiftAuction
			if json.Unmarshal(encoded, &roundtrip) != nil || roundtrip.Validate(time.Now().UTC()) != nil {
				t.Fatal("auction JSON round trip failed")
			}
		})
	}
}

func TestGiftAuctionRejectsInvalidAndPrivateJSON(t *testing.T) {
	for _, name := range []string{"private", "case_alias", "missing", "null", "duplicate", "money_alias", "money_precision", "money_overflow", "nested_private", "position_order", "round_extension", "mixed_state", "invalid_time", "trailing"} {
		t.Run(name, func(t *testing.T) {
			data := auctionFixture(t, "active")
			var wire map[string]any
			if json.Unmarshal(data, &wire) != nil {
				t.Fatal("invalid fixture")
			}
			active := wire["active"].(map[string]any)
			amount := active["min_bid"].(map[string]any)
			switch name {
			case "private":
				wire["user_state"] = "PRIVATE_SECRET"
			case "case_alias":
				wire["Gift_ID"] = wire["gift_id"]
				delete(wire, "gift_id")
			case "missing":
				delete(active, "gifts_left")
			case "null":
				active["gifts_left"] = nil
			case "money_alias":
				amount["currency"] = "stars"
			case "money_precision":
				amount["amount"] = "1.0"
			case "money_overflow":
				amount["amount"] = "9223372036854775808"
			case "nested_private":
				active["bid_levels"].([]any)[0].(map[string]any)["bidder"] = "PRIVATE_SECRET"
			case "position_order":
				active["bid_levels"].([]any)[1].(map[string]any)["position"] = 1
			case "round_extension":
				active["rounds"].([]any)[0].(map[string]any)["extend_top"] = 1
			case "mixed_state":
				wire["state"] = "finished"
			case "invalid_time":
				active["start_at"] = "2026-12-03T00:00:00Z"
			}
			if name == "duplicate" {
				data = []byte(strings.Replace(string(data), `"version": 7`, `"version": 7, "version": 8`, 1))
			} else if name == "trailing" {
				data = append(data, []byte(" {}")...)
			} else {
				data, _ = json.Marshal(wire)
			}
			var value GiftAuction
			if err := json.Unmarshal(data, &value); err != ErrInvalidObservation && name != "trailing" {
				t.Fatalf("expected safe observation rejection, got %v", err)
			} else if err == nil {
				t.Fatal("accepted invalid observation")
			}
		})
	}
}

func TestGiftAuctionVersionAndFinalStateBoundaries(t *testing.T) {
	var value GiftAuction
	if json.Unmarshal(auctionFixture(t, "not_modified"), &value) != nil {
		t.Fatal("invalid fixture")
	}
	value.RequestedVersion = 0
	if value.Validate(time.Now().UTC()) == nil {
		t.Fatal("unbound not_modified must fail")
	}
	if json.Unmarshal(auctionFixture(t, "active"), &value) != nil {
		t.Fatal("invalid fixture")
	}
	value.RequestedVersion = value.Active.Version + 1
	if value.Validate(time.Now().UTC()) != nil {
		t.Fatal("older response evidence must be preserved without applying a cache update")
	}
	value.Active.BidLevels = nil
	if value.Validate(time.Now().UTC()) == nil {
		t.Fatal("nil must not replace an observed empty vector")
	}
	if json.Unmarshal(auctionFixture(t, "finished"), &value) != nil {
		t.Fatal("invalid fixture")
	}
	value.Finished.EndAt = value.ObservedAt.Add(time.Second)
	if value.Validate(time.Now().UTC()) == nil {
		t.Fatal("future finished outcome must fail")
	}
}

func FuzzGiftAuctionJSON(f *testing.F) {
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"state":"not_modified","requested_version":0}`))
	data, err := os.ReadFile("../../tests/fixtures/telegram-auctions/active.json")
	var bundle struct {
		Records []struct{ Observation json.RawMessage }
	}
	if err != nil || json.Unmarshal(data, &bundle) != nil || len(bundle.Records) != 1 {
		f.Fatal("valid synthetic auction seed is required")
	}
	f.Add([]byte(bundle.Records[0].Observation))
	f.Fuzz(func(t *testing.T, data []byte) {
		var value GiftAuction
		if json.Unmarshal(data, &value) == nil {
			if value.Validate(value.ObservedAt) != nil {
				t.Fatal("decoded invalid auction")
			}
			encoded, err := json.Marshal(value)
			if err != nil {
				t.Fatal("accepted auction cannot be serialized")
			}
			var again GiftAuction
			if json.Unmarshal(encoded, &again) != nil {
				t.Fatal("accepted auction cannot round trip")
			}
		}
	})
}
