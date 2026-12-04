package main

import (
	"encoding/json"
	"net/http"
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
		{"-verify-membership", "discovery.json", "-replay-membership", "membership.json"},
		{"-verify-membership", "discovery.json", "-gift-reference", "reference.json"},
		{"-verify-membership", "discovery.json", "-nft-address", "0:" + strings.Repeat("a", 64)},
		{"-verify-membership", "discovery.json", "-replay", "transfer.json"},
		{"-replay-membership", "membership.json", "-replay-discovery", "discovery.json"},
		{"-replay-membership", "membership.json", "-nft-address", "0:" + strings.Repeat("a", 64)},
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

type blockedTransport func(*http.Request) (*http.Response, error)

func (f blockedTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

func TestMembershipCaptureAndReplayWithoutIndexedAnchorAreOfflineAndImmutable(t *testing.T) {
	// Missing indexed prerequisites must make no provider requests. Block transport
	// as well, so an implementation regression cannot reach a live provider.
	previousTransport := http.DefaultTransport
	requests := 0
	http.DefaultTransport = blockedTransport(func(*http.Request) (*http.Response, error) {
		requests++
		return nil, toncenter.ErrInvalid
	})
	t.Cleanup(func() { http.DefaultTransport = previousTransport })
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "tests", "fixtures", "gift-discovery", "synthetic.json"))
	if err != nil {
		t.Fatal("synthetic discovery unavailable")
	}
	var original toncenter.DiscoveryBundle
	if json.Unmarshal(data, &original) != nil {
		t.Fatal("synthetic discovery invalid")
	}
	reference := original.Snapshot.Reference
	reference.NFTAddress = nil
	discovery, err := toncenter.NewDiscoveryBundle(toncenter.DiscoverySnapshot{Reference: reference}, []toncenter.Call{}, "synthetic-toncenter-gift-discovery-v1")
	if err != nil {
		t.Fatal("unavailable discovery setup failed")
	}
	data, _ = json.Marshal(discovery)
	directory := t.TempDir()
	input, output, config := filepath.Join(directory, "discovery.json"), filepath.Join(directory, "membership.json"), filepath.Join(directory, "external-config.json")
	if os.WriteFile(input, data, 0600) != nil || os.WriteFile(config, []byte(`{"schema_version":1,"chain":{"provider":"toncenter","api_key":"synthetic_key_for_tests_only"}}`), 0600) != nil {
		t.Fatal("test setup write failed")
	}
	result, err := runArgs([]string{"-verify-membership", input, "-output", output, "-credentials", config})
	if err != nil {
		t.Fatal("bounded missing-anchor capture failed")
	}
	check := func(result any, status string) {
		t.Helper()
		summary, ok := result.(map[string]any)
		if !ok || summary["status"] != status || summary["membership"] != "unavailable" || summary["request_count"] != 0 || summary["scope"] != "provider_getter_membership_sample_only" {
			t.Fatal("membership summary lost outcome, bound or scope")
		}
		encoded, _ := json.Marshal(summary)
		var decoded map[string]any
		_ = json.Unmarshal(encoded, &decoded)
		if decoded["masterchain_seqno"] != nil {
			t.Fatal("missing head was replaced by a seqno")
		}
		for _, private := range []string{"PRIVATE_SECRET", "0:", "FixtureBloom", "nft_address", "api_key", "owner"} {
			if strings.Contains(string(encoded), private) {
				t.Fatal("membership summary leaked asset or private facts")
			}
		}
	}
	check(result, "captured")
	first, err := os.ReadFile(output)
	if err != nil {
		t.Fatal("membership evidence was not written")
	}
	var bundle toncenter.MembershipBundle
	if json.Unmarshal(first, &bundle) != nil {
		t.Fatal("captured membership failed closed replay")
	}
	result, err = runArgs([]string{"-replay-membership", output, "-credentials", "PRIVATE_SECRET_MISSING_CONFIG"})
	if err != nil {
		t.Fatal("offline membership replay read credentials or failed")
	}
	check(result, "replayed")
	if _, err := runArgs([]string{"-verify-membership", input, "-output", output, "-credentials", config}); err != toncenter.ErrInvalid {
		t.Fatal("membership capture accepted an existing output")
	}
	if second, _ := os.ReadFile(output); string(second) != string(first) {
		t.Fatal("existing membership evidence changed")
	}
	if requests != 0 {
		t.Fatal("missing-anchor capture or replay attempted transport")
	}
}

func TestMembershipSummaryPreservesAvailableHeadWithoutAssetDetails(t *testing.T) {
	bundle := toncenter.MembershipBundle{Snapshot: toncenter.MembershipSnapshot{Head: &toncenter.Head{Seqno: 123}}, Facts: toncenter.MembershipFacts{Status: "matched", Reason: "provider_getters_agree"}}
	encoded, err := json.Marshal(membershipResult("replayed", bundle))
	if err != nil {
		t.Fatal("membership summary encoding failed")
	}
	var summary map[string]any
	_ = json.Unmarshal(encoded, &summary)
	if summary["masterchain_seqno"] != float64(123) || summary["membership"] != "matched" {
		t.Fatal("membership summary lost the observed head or outcome")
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
