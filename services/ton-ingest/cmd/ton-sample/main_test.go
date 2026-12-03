package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lochin-app/lochin/libs/toncenter"
)

func TestExternalCredentialFileAndProviderValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	good := `{"schema_version":1,"telegram":{"api_hash":"synthetic"},"chain":{"provider":"toncenter","api_key":"synthetic_key_for_tests_only"}}`
	if os.WriteFile(path, []byte(good), 0600) != nil {
		t.Fatal("test configuration write failed")
	}
	if key, err := loadKey(path); err != nil || key != "synthetic_key_for_tests_only" {
		t.Fatal("external configuration failed, including cross-volume Windows paths")
	}
	for _, bad := range []string{
		`{"schema_version":1,"chain":{"provider":"tonapi","api_key":"synthetic_key_for_tests_only"}}`,
		`{"schema_version":1,"chain":{"provider":"tonapi","Provider":"toncenter","api_key":"synthetic_key_for_tests_only"}}`,
		`{"schema_version":1,"chain":{"provider":"toncenter","api_key":"synthetic_key_for_tests_only","api_key":"duplicate"}}`,
	} {
		if os.WriteFile(path, []byte(bad), 0600) != nil {
			t.Fatal("test configuration write failed")
		}
		if _, err := loadKey(path); err == nil {
			t.Fatal("ambiguous or wrong-provider credentials accepted")
		}
	}
}

func TestGiftReferenceLoaderPreservesObservedIdentityAndMissingNFT(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reference.json")
	for _, nft := range []any{nil, "0:" + strings.Repeat("a", 64)} {
		reference := map[string]any{
			"schema_version": 1, "dataset": "synthetic-telegram-gift-reference-v1",
			"source_bundle_sha256": strings.Repeat("a", 64), "source_records_sha256": strings.Repeat("b", 64),
			"schema_selection_sha256": strings.Repeat("c", 64), "client_layer": 233,
			"observed_at": "2026-12-01T00:00:00Z", "gift_id": "5000000000000000001",
			"title": "A display name", "slug": "FixtureBloom-1", "num": 1, "nft_address": nft,
		}
		data, _ := json.Marshal(reference)
		if os.WriteFile(path, data, 0600) != nil {
			t.Fatal("reference write failed")
		}
		loaded, err := loadGiftReference(path)
		if err != nil || loaded.Slug != "FixtureBloom-1" || loaded.GiftID != "5000000000000000001" || (loaded.NFTAddress == nil) != (nft == nil) {
			t.Fatal("valid observed gift reference unavailable")
		}
		reference["owner_id"] = "PRIVATE_SECRET_OWNER"
		data, _ = json.Marshal(reference)
		if os.WriteFile(path, data, 0600) != nil {
			t.Fatal("invalid reference write failed")
		}
		if _, err := loadGiftReference(path); err == nil {
			t.Fatal("reference accepted private fields")
		}
	}
	for _, invalid := range []string{`{"schema_version":1,"schema_version":1}`, strings.Repeat(" ", 65537)} {
		if os.WriteFile(path, []byte(invalid), 0600) != nil {
			t.Fatal("invalid reference write failed")
		}
		if _, err := loadGiftReference(path); err == nil {
			t.Fatal("ambiguous or oversized reference accepted")
		}
	}
}

func TestCLIModesRefuseAmbiguousRequestsBeforeLoadingCredentials(t *testing.T) {
	for _, args := range [][]string{
		{"-replay", "transfer.json", "-replay-discovery", "discovery.json"},
		{"-replay", "transfer.json", "-gift-reference", "reference.json"},
		{"-replay-discovery", "discovery.json", "-gift-reference", "reference.json"},
		{"-nft-address", "0:" + strings.Repeat("a", 64), "-gift-reference", "reference.json"},
		{"-nft-address", "0:" + strings.Repeat("a", 64), "-replay", "transfer.json"},
		{"-nft-address", "0:" + strings.Repeat("a", 64), "-replay-discovery", "discovery.json"},
		{"-unknown-private-flag", "PRIVATE_SECRET"},
	} {
		if _, err := runArgs(args); err != toncenter.ErrInvalid {
			t.Fatal("ambiguous command was not rejected before credentials or network")
		}
	}
	output := filepath.Join(t.TempDir(), "existing.json")
	if os.WriteFile(output, []byte("existing evidence"), 0600) != nil {
		t.Fatal("test output write failed")
	}
	if _, err := runArgs([]string{"-output", output, "-gift-reference", "missing-reference.json", "-credentials", "missing-credentials.json"}); err != toncenter.ErrInvalid {
		t.Fatal("existing evidence was not protected before credentials or network")
	}
	data, _ := os.ReadFile(output)
	if string(data) != "existing evidence" {
		t.Fatal("existing evidence changed")
	}
}

func TestFilteredTransferAddressMustBeCanonicalBeforeCredentials(t *testing.T) {
	for _, address := range []string{
		"EQCtBEcSCzqcgKm66LlYe-rF1lD1YMrRrE3E2iRjDzYOHq0g",
		"0:" + strings.Repeat("A", 64), "00:" + strings.Repeat("a", 64),
		"-0:" + strings.Repeat("a", 64), "128:" + strings.Repeat("a", 64),
		"-129:" + strings.Repeat("a", 64), "0:" + strings.Repeat("a", 63),
		"0:" + strings.Repeat("g", 64), "PRIVATE_SECRET_ADDRESS",
	} {
		if _, err := runArgs([]string{"-nft-address", address, "-output", "unused-new-output.json", "-credentials", "missing-credentials.json"}); err != toncenter.ErrInvalid {
			t.Fatal("noncanonical transfer address was not rejected before credentials")
		}
	}
	for _, address := range []string{"0:" + strings.Repeat("a", 64), "-1:" + strings.Repeat("0", 64)} {
		if !canonicalNFTAddress(address) {
			t.Fatal("canonical raw transfer address rejected")
		}
	}
}

func TestTransferSummaryDistinguishesFilteredScopeWithoutLeakingAddresses(t *testing.T) {
	path := filepath.Join("..", "..", "..", "..", "tests", "fixtures", "toncenter", "synthetic.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("synthetic transfer fixture unavailable")
	}
	var bundle toncenter.Bundle
	if json.Unmarshal(data, &bundle) != nil {
		t.Fatal("synthetic transfer fixture invalid")
	}
	for _, filtered := range []bool{false, true} {
		summary := transferResult(bundle, filtered)
		want := "generic_nft_sample_only"
		if filtered {
			want = "filtered_nft_sample_only"
		}
		if summary["scope"] != want || summary["request_count"] != 3 {
			t.Fatal("transfer summary scope or request count incorrect")
		}
		output, _ := json.Marshal(summary)
		for _, private := range []string{"0:", "nft_address", "collection_address", "PRIVATE_SECRET"} {
			if strings.Contains(string(output), private) {
				t.Fatal("transfer summary exposed source addresses or private input")
			}
		}
	}
}

func TestOfflineReplaysDoNotReadCredentialsAndReturnOnlyAggregateFacts(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..")
	for _, sample := range []struct{ flag, path string }{
		{"-replay", filepath.Join(root, "tests", "fixtures", "toncenter", "synthetic.json")},
		{"-replay-discovery", filepath.Join(root, "tests", "fixtures", "gift-discovery", "synthetic.json")},
	} {
		t.Run(sample.flag, func(t *testing.T) {
			if _, err := os.Stat(sample.path); os.IsNotExist(err) {
				t.Skip("optional discovery fixture not available yet")
			}
			result, err := runArgs([]string{sample.flag, sample.path, "-credentials", "PRIVATE_SECRET_MISSING_CREDENTIALS"})
			if err != nil {
				t.Fatal("offline replay unexpectedly required credentials or failed")
			}
			summary, ok := result.(map[string]any)
			if !ok || summary["status"] != "replayed" {
				t.Fatal("offline replay summary unavailable")
			}
			data, _ := json.Marshal(summary)
			for _, private := range []string{"PRIVATE_SECRET", "owner", "recipient", "sender", "0:", "FixtureBloom"} {
				// The fixed ownership_payload_retained=false marker is allowed.
				filtered := strings.ReplaceAll(string(data), "ownership_payload_retained", "")
				if strings.Contains(filtered, private) {
					t.Fatal("offline replay returned item facts or private input")
				}
			}
		})
	}
}
