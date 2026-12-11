package toncenter

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const fixPriceV4R1Hash = "6b95a6418b9c9d2359045d1e7559b8d549ae0e506f24caab58fa30c8fb1feb86"

func fixPriceWire(complete, soldAt int64) []byte {
	slots := []string{
		`{"PRIVATE_SECRET":"marketplace slot"}`,
		`["num","0x65000000"]`,
		`{"PRIVATE_SECRET":"nft slot"}`,
		`{"PRIVATE_SECRET":"nft slot"}`,
		`{"PRIVATE_SECRET":"seller slot"}`,
		`["num","0x470de4df82000"]`,
		`{"PRIVATE_SECRET":"fee slot"}`,
		`["num","0x61a8"]`,
		`{"PRIVATE_SECRET":"royalty slot"}`,
		`["num","0x1388"]`,
		fmt.Sprintf(`["num","0x%x"]`, soldAt),
		`["num","0x2a"]`,
		`{"PRIVATE_SECRET":"dict slot"}`,
	}
	slots[0] = fmt.Sprintf(`["num","%d"]`, complete)
	return []byte(`{"ok":true,"result":{"exit_code":0,"stack":[` + strings.Join(slots, ",") + `],"raw_state":"PRIVATE_SECRET"}}`)
}

func TestDecodeFixPriceGetterOutcomes(t *testing.T) {
	value, err := DecodeFixPriceGetter(fixPriceWire(0, 0), fixPriceV4R1Hash)
	if err != nil || value.Facts.Outcome != "active" || value.State.FullPrice == nil || *value.State.FullPrice != "1250000000000000" {
		t.Fatalf("active: %+v err=%v", value, err)
	}
	data, _ := json.Marshal(value)
	for _, forbidden := range []string{"PRIVATE_SECRET", "seller", "marketplaceAddress", "raw_state", "stack"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatalf("forbidden %q in projection: %s", forbidden, data)
		}
	}
	sold, err := DecodeFixPriceGetter(fixPriceWire(-1, 1700000000), fixPriceV4R1Hash)
	if err != nil || sold.Facts.Outcome != "sold" || sold.State.SoldAt == nil || *sold.State.SoldAt != 1700000000 {
		t.Fatalf("sold: %+v err=%v", sold, err)
	}
	cancelled, err := DecodeFixPriceGetter(fixPriceWire(-1, 0), fixPriceV4R1Hash)
	if err != nil || cancelled.Facts.Outcome != "cancelled" {
		t.Fatalf("cancelled: %+v err=%v", cancelled, err)
	}
	if _, err := DecodeFixPriceGetter(fixPriceWire(0, 5), fixPriceV4R1Hash); err == nil {
		t.Fatal("incomplete sale with soldAt accepted")
	}
	if _, err := DecodeFixPriceGetter(fixPriceWire(0, 0), telemintCatalogHash); err == nil {
		t.Fatal("telemint hash accepted for sale getter")
	}
	// JSON round trip preserves the projection.
	raw, _ := json.Marshal(sold)
	var restored FixPriceGetterSample
	if err := json.Unmarshal(raw, &restored); err != nil || restored.Facts.Outcome != "sold" {
		t.Fatalf("round trip: %v", err)
	}
	// Tampered facts / fabricated outcome are rejected on replay.
	tampered := strings.Replace(string(raw), `"outcome":"sold"`, `"outcome":"active"`, 1)
	var bad FixPriceGetterSample
	if err := json.Unmarshal([]byte(tampered), &bad); err == nil {
		t.Fatal("tampered outcome accepted")
	}
}
