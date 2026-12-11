package toncenter

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGetgemsCatalogLookup(t *testing.T) {
	// Pinned hashes from data/getgems/info.toml at the pinned revision.
	sale, err := GetgemsReferenceForCodeHash("24221fa571e542e055c77bedfdbf527c7af460cfdc7f344c450787b4cfa1eb4d")
	if err != nil || sale == nil || sale.Contract != "GetgemsNftFixpriceSaleV3R3" || sale.Family != GetgemsFixpriceSale {
		t.Fatalf("sale lookup failed: %+v err=%v", sale, err)
	}
	auction, err := GetgemsReferenceForCodeHash("ce5a78534eaaa6ceed8dafd486d076eb60a9b0d6dbfb53676f662649c0689956")
	if err != nil || auction == nil || auction.Contract != "GetgemsNftAuctionV4R1" || auction.Family != GetgemsAuction {
		t.Fatalf("auction lookup failed: %+v err=%v", auction, err)
	}
	legacy, err := GetgemsReferenceForCodeHash("dd24e54caaa1a2b8e70514fc39bfc4cbc4b1543ca74d2cc6fc0eb35429e1b9d5")
	if err != nil || legacy == nil || legacy.Family != GetgemsFixpriceSale {
		t.Fatalf("legacy sale lookup failed: %+v err=%v", legacy, err)
	}
	unknown, err := GetgemsReferenceForCodeHash(strings.Repeat("0", 64))
	if err != nil || unknown != nil {
		t.Fatalf("unknown hash = %+v err=%v, want nil/nil", unknown, err)
	}
	if _, err := GetgemsReferenceForCodeHash(strings.Repeat("A", 64)); err == nil {
		t.Fatal("noncanonical hash accepted")
	}
	// A telemint hash must not be guessed into the Getgems catalog.
	cross, err := GetgemsReferenceForCodeHash("a7a2616a4d639a076c2f67e7cce0423fd2a1c2ee550ad651c1eda16ee13bcaca")
	if err != nil || cross != nil {
		t.Fatalf("telemint hash matched Getgems catalog: %+v err=%v", cross, err)
	}
}

func TestGetgemsReferenceJSONClosedBoundary(t *testing.T) {
	ref, err := GetgemsReferenceForCodeHash("24221fa571e542e055c77bedfdbf527c7af460cfdc7f344c450787b4cfa1eb4d")
	if err != nil || ref == nil || ref.Validate() != nil {
		t.Fatalf("valid reference rejected: %+v err=%v", ref, err)
	}
	data, err := json.Marshal(ref)
	if err != nil {
		t.Fatal(err)
	}
	var restored GetgemsReference
	if json.Unmarshal(data, &restored) != nil || restored != *ref {
		t.Fatal("reference did not round trip")
	}
	// Family tampering, unknown code hash and private extra fields all fail.
	for name, bad := range map[string]string{
		"family":     strings.Replace(string(data), `"fixprice_sale"`, `"auction"`, 1),
		"hash":       strings.Replace(string(data), "24221fa5", "00000000", 1),
		"private":    strings.Replace(string(data), `"code_hash"`, `"owner":"PRIVATE","code_hash"`, 1),
		"deployment": strings.Replace(string(data), `"info_sha256"`, `"deployment_verified":true,"info_sha256"`, 1),
	} {
		var value GetgemsReference
		if json.Unmarshal([]byte(bad), &value) == nil {
			t.Errorf("%s-tampered reference accepted", name)
		}
	}
}
