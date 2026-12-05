package sources

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func collectibleFixture(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../tests/fixtures/telegram-collectibles", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct {
		Records []struct{ Observation json.RawMessage }
	}
	if json.Unmarshal(data, &bundle) != nil || len(bundle.Records) != 1 {
		t.Fatal("invalid synthetic collectible bundle")
	}
	return bundle.Records[0].Observation
}

func TestCollectiblePurchaseSyntheticReplays(t *testing.T) {
	for _, name := range []string{"username_usd", "number_jpy", "unknown_units"} {
		t.Run(name, func(t *testing.T) {
			var value CollectiblePurchase
			if err := json.Unmarshal(collectibleFixture(t, name), &value); err != nil || value.Validate(time.Now().UTC()) != nil {
				t.Fatalf("invalid purchase replay: %v", err)
			}
			if value.CryptoPrice.MinorUnits != "9223372036854775807" || value.CryptoPrice.Exponent != nil || value.CryptoPrice.Decimal != nil {
				t.Fatal("source crypto units changed")
			}
			if name == "username_usd" && (value.Value != "fixture_name" || value.FiatPrice.MinorUnits() != "9007199254740993") || name == "number_jpy" && (value.AssetType != "number" || value.Value != "88800000001" || value.FiatPrice.MinorUnits() != "0") || name == "unknown_units" && (value.FiatPrice.Currency() != "ZZZ" || value.CryptoPrice.Currency != "BTC") {
				t.Fatal("purchase identity or units changed")
			}
			data, err := json.Marshal(value)
			var roundtrip CollectiblePurchase
			if err != nil || json.Unmarshal(data, &roundtrip) != nil || roundtrip.Validate(time.Now().UTC()) != nil {
				t.Fatal("purchase JSON round trip failed")
			}
		})
	}
}

func TestCollectiblePurchaseRejectsInvalidAndPrivateJSON(t *testing.T) {
	for _, name := range []string{"private", "case_alias", "missing", "null", "duplicate", "nested_duplicate", "fiat_alias", "fiat_overflow", "crypto_overflow", "crypto_number", "crypto_private", "crypto_scale", "crypto_decimal", "crypto_missing_scale", "crypto_currency", "noncanonical_name", "invalid_name", "invalid_kind", "invalid_number", "invalid_time", "fractional_time", "source", "trailing"} {
		t.Run(name, func(t *testing.T) {
			data := collectibleFixture(t, "username_usd")
			var wire map[string]any
			if json.Unmarshal(data, &wire) != nil {
				t.Fatal("invalid fixture")
			}
			fiat := wire["fiat_price"].(map[string]any)
			crypto := wire["crypto_price"].(map[string]any)
			switch name {
			case "private":
				wire["owner_wallet"] = "PRIVATE_SECRET"
			case "case_alias":
				wire["Value"] = wire["value"]
				delete(wire, "value")
			case "missing":
				delete(wire, "purchased_at")
			case "null":
				wire["purchased_at"] = nil
			case "fiat_alias":
				fiat["Minor_Units"] = fiat["minor_units"]
				delete(fiat, "minor_units")
			case "fiat_overflow":
				fiat["minor_units"] = "9223372036854775808"
				fiat["decimal"] = "92233720368547758.08"
			case "crypto_overflow":
				crypto["minor_units"] = "9223372036854775808"
			case "crypto_number":
				crypto["minor_units"] = 42
			case "crypto_private":
				crypto["url"] = "PRIVATE_SECRET"
			case "crypto_scale":
				crypto["exponent"] = 9
			case "crypto_decimal":
				crypto["decimal"] = "1.000000000"
			case "crypto_missing_scale":
				delete(crypto, "exponent")
			case "crypto_currency":
				crypto["currency"] = "TON\n"
			case "noncanonical_name":
				wire["value"] = "@Fixture_Name"
			case "invalid_name":
				wire["value"] = "Ｆoo"
			case "invalid_kind":
				wire["asset_type"] = "gift"
			case "invalid_number":
				wire["asset_type"] = "number"
				wire["value"] = "998900000000"
			case "invalid_time":
				wire["purchased_at"] = "2026-12-05T00:00:00Z"
			case "fractional_time":
				wire["purchased_at"] = "2026-12-01T00:00:00.001Z"
			case "source":
				wire["provider"] = "toncenter"
			}
			if name == "duplicate" {
				data = []byte(strings.Replace(string(data), `"asset_type": "username"`, `"asset_type": "username", "asset_type": "number"`, 1))
			} else if name == "nested_duplicate" {
				data = []byte(strings.Replace(string(data), `"currency": "TON"`, `"currency": "TON", "currency": "BTC"`, 1))
			} else if name == "trailing" {
				data = append(data, []byte(" {}")...)
			} else {
				data, _ = json.Marshal(wire)
			}
			var value CollectiblePurchase
			if json.Unmarshal(data, &value) == nil {
				t.Fatal("accepted invalid purchase")
			}
		})
	}
}

func TestCollectiblePurchaseValidateRejectsInvalidProgrammaticValues(t *testing.T) {
	var value CollectiblePurchase
	if json.Unmarshal(collectibleFixture(t, "username_usd"), &value) != nil {
		t.Fatal("invalid fixture")
	}
	if value.Validate(value.ObservedAt.Add(-time.Second)) == nil {
		t.Fatal("observation from the future must fail")
	}
	for _, date := range []time.Time{time.Time{}, time.Unix(0, 0), time.Unix(2147483648, 0), value.PurchasedAt.Add(time.Nanosecond)} {
		changed := value
		changed.PurchasedAt = date
		if changed.Validate(time.Now().UTC()) == nil {
			t.Fatal("invalid source date accepted")
		}
	}
}

func FuzzCollectiblePurchaseJSON(f *testing.F) {
	for _, name := range []string{"username_usd", "number_jpy", "unknown_units"} {
		f.Add(collectibleFixture(f, name))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var value CollectiblePurchase
		if json.Unmarshal(data, &value) == nil {
			if value.Validate(value.ObservedAt) != nil {
				t.Fatal("decoded invalid purchase")
			}
			encoded, err := json.Marshal(value)
			var roundtrip CollectiblePurchase
			if err != nil || json.Unmarshal(encoded, &roundtrip) != nil {
				t.Fatal("validated purchase cannot round trip")
			}
		}
	})
}
