package sources

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The JSON shape below is exactly what the Python adapter normalize_listing
// emits (snake_case meta + listing fields); this guards the cross-language
// contract without a live capture.
func TestListingJSONContract(t *testing.T) {
	raw := `{"schema_version":1,"source":"telegram","provider":"telegram","observed_at":"2026-12-01T00:00:00Z","gift_id":"5000000000000000001","slug":"FixtureBloom-1","num":1,"market":"telegram","currency":"STARS","price_native":"140000","listed_at":"2026-12-01T00:00:00Z","price_changed_at":"2026-12-01T00:00:00Z"}`
	var listing Listing
	if err := DecodeObject([]byte(raw), &listing, []string{"schema_version", "source", "provider", "observed_at", "gift_id", "slug", "num", "market", "currency", "price_native", "listed_at", "price_changed_at"}, nil); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 1, 0, 0, 0, time.UTC)
	if err := listing.Validate(now); err != nil {
		t.Fatal(err)
	}
	// Private/extra fields, zero price, fractional-negative nanos price and
	// slug/num mismatch all fail closed.
	for name, bad := range map[string]string{
		"private":    strings.Replace(raw, `"market":"telegram"`, `"owner_id":"PRIVATE","market":"telegram"`, 1),
		"zero":       strings.Replace(raw, `"140000"`, `"0"`, 1),
		"decimal":    strings.Replace(raw, `"140000"`, `"1.5"`, 1),
		"slugnum":    strings.Replace(raw, `"num":1`, `"num":2`, 1),
		"badmarket":  strings.Replace(raw, `"telegram","currency"`, `"unknown","currency"`, 1),
		"badcurr":    strings.Replace(raw, `"STARS"`, `"EUR"`, 1),
		"beforewhen": strings.Replace(raw, `"listed_at":"2026-12-01T00:00:00Z"`, `"listed_at":"2026-12-02T00:00:00Z"`, 1),
	} {
		var value Listing
		err := DecodeObject([]byte(bad), &value, []string{"schema_version", "source", "provider", "observed_at", "gift_id", "slug", "num", "market", "currency", "price_native", "listed_at", "price_changed_at"}, nil)
		if err == nil {
			err = value.Validate(now)
		}
		if err == nil {
			t.Errorf("%s accepted", name)
		}
		if err != nil && strings.Contains(err.Error(), "PRIVATE") {
			t.Errorf("%s echoed private input: %v", name, err)
		}
	}
	// Round trip preserves exact price string.
	data, err := json.Marshal(listing)
	if err != nil || !strings.Contains(string(data), `"140000"`) {
		t.Fatalf("round trip dropped price: %s err=%v", data, err)
	}
}
