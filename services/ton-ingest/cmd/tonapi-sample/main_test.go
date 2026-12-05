package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lochin-app/lochin/libs/tonapi"
)

func TestReplayIsOfflineAndSummariesOmitAssetAndPrivateData(t *testing.T) {
	for _, name := range []string{"matched", "zero", "failed", "not_initialized", "parent_none", "index_mismatch", "parent_mismatch"} {
		path := filepath.Join("..", "..", "..", "..", "tests", "fixtures", "tonapi-nft-getter", name+".json")
		result, err := runWithFactory([]string{"-replay", path, "-credentials", "PRIVATE_SECRET_MISSING"}, func(string) (*tonapi.Client, error) {
			t.Fatal("offline replay created a client")
			return nil, tonapi.ErrInvalid
		})
		if err != nil {
			t.Fatal("offline replay failed", name)
		}
		summary := result.(map[string]any)
		if summary["source_requests"] != 0 || summary["recorded_request_count"] != 1 || summary["chain_verified"] != false {
			t.Fatal("replay invented calls/proof")
		}
		data, _ := json.Marshal(summary)
		for _, key := range []string{"PRIVATE_SECRET", "0:", "expected_index", "collection_address", "owner", "content", "stack"} {
			if strings.Contains(string(data), key) {
				t.Fatal("summary exposed source/private data")
			}
		}
	}
}
func TestInvalidBindingAndExistingOutputPrecedeCredentials(t *testing.T) {
	for _, args := range [][]string{{"-nft", "invalid", "-output", "new.json"}, {"-replay", "fixture.json", "-expected-index", "0"}, {"-nft", "0:" + strings.Repeat("a", 64), "-expected-index", "-1", "-expected-collection", "0:" + strings.Repeat("b", 64), "-output", "new.json"}} {
		if _, err := run(args); err != tonapi.ErrInvalid {
			t.Fatal("invalid mode accepted")
		}
	}
	path := filepath.Join(t.TempDir(), "existing.json")
	_ = os.WriteFile(path, []byte("existing"), 0600)
	if _, err := run([]string{"-nft", "0:" + strings.Repeat("a", 64), "-expected-index", "0", "-expected-collection", "0:" + strings.Repeat("b", 64), "-output", path, "-credentials", "PRIVATE_SECRET_MISSING"}); err != tonapi.ErrInvalid {
		t.Fatal("existing output reached credentials")
	}
}
