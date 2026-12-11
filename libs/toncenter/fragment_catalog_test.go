package toncenter

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestFragmentCatalogLookup(t *testing.T) {
	cases := map[string]string{
		"4d4eb9bfa2b210d890833a712be244081fddadb07f031f361ea5cf7f1a130651": FragmentUsernameCollectionFamily,
		"88410c220f822181668269ce83eb9cc0d3b39c21999c8b55de03360a20e7c282": FragmentNumberCollectionFamily,
		"a7a2616a4d639a076c2f67e7cce0423fd2a1c2ee550ad651c1eda16ee13bcaca": FragmentUsernameItemFamily,
		"5b092991650fbc48b3288b08acc7677b22e4c25d48458c56d2a17f23e806b6b4": FragmentNumberItemFamily,
	}
	for hash, family := range cases {
		ref, err := FragmentReferenceForCodeHash(hash)
		if err != nil || ref == nil || ref.Family != family || ref.Validate() != nil {
			t.Errorf("lookup %s = %+v err=%v, want family %s", hash, ref, err, family)
		}
	}
	// Getgems and telemint-only hashes must not match the Fragment catalog.
	for _, hash := range []string{
		"24221fa571e542e055c77bedfdbf527c7af460cfdc7f344c450787b4cfa1eb4d",
		"8b711e6809672c0335dc61d1da1dcc4059c973248af707bd586245085ea70b32",
		strings.Repeat("0", 64),
	} {
		ref, err := FragmentReferenceForCodeHash(hash)
		if err != nil || ref != nil {
			t.Errorf("foreign hash %s matched: %+v err=%v", hash, ref, err)
		}
	}
	if _, err := FragmentReferenceForCodeHash(strings.Repeat("A", 64)); err == nil {
		t.Fatal("noncanonical hash accepted")
	}
}

func TestFragmentReferenceJSONClosedBoundary(t *testing.T) {
	ref, err := FragmentReferenceForCodeHash("88410c220f822181668269ce83eb9cc0d3b39c21999c8b55de03360a20e7c282")
	if err != nil || ref == nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(ref)
	var restored FragmentReference
	if json.Unmarshal(data, &restored) != nil || restored != *ref {
		t.Fatal("reference did not round trip")
	}
	bad := strings.Replace(string(data), `"number_collection"`, `"username_collection"`, 1)
	var value FragmentReference
	if json.Unmarshal([]byte(bad), &value) == nil {
		t.Fatal("family-tampered reference accepted")
	}
}
