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

func TestMembershipCaptureAndReplayWithoutIndexedAnchorAreOfflineAndImmutable(t *testing.T) {
	// A nil client can finish the missing-anchor path without dereferencing its
	// network state. Any regression that attempts HTTP fails in-process and can
	// never contact an upstream, independently of global transport configuration.
	constructions := 0
	construct := func(string) (*toncenter.Client, error) {
		constructions++
		return nil, nil
	}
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
	result, err := runArgsWithClientFactory([]string{"-verify-membership", input, "-output", output, "-credentials", config}, construct)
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
	if constructions != 1 {
		t.Fatal("offline replay unexpectedly constructed a source client")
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

func TestSaleReplayIsOfflineAndSummaryContainsNoAssetOrPersonalFacts(t *testing.T) {
	for _, name := range []string{"not_complete", "complete", "unknown", "empty"} {
		path := filepath.Join("..", "..", "..", "..", "tests", "fixtures", "toncenter-sales", name+".json")
		value, err := runArgsWithClientFactory([]string{"-replay-sale", path, "-credentials", "PRIVATE_SECRET_MISSING"}, func(string) (*toncenter.Client, error) {
			t.Fatal("sale replay constructed a source client")
			return nil, toncenter.ErrInvalid
		})
		if err != nil {
			t.Fatal("offline indexed-sale replay failed", err)
		}
		summary := value.(map[string]any)
		if summary["status"] != "replayed" || summary["source_requests"] != 0 || summary["recorded_request_count"] != 1 || summary["scope"] != "provider_indexed_sale_state_only" {
			t.Fatal("sale replay fabricated a request or scope")
		}
		encoded, _ := json.Marshal(value)
		for _, private := range []string{"0:", "PRIVATE_SECRET", "full_price", "owner", "bidder", "finality"} {
			if strings.Contains(string(encoded), private) {
				t.Fatal("indexed-sale summary leaked private/asset facts")
			}
		}
	}
}

func TestSaleModesRejectMissingBindingAndMixedInputsBeforeCredentials(t *testing.T) {
	contract, nft := "0:"+strings.Repeat("b", 64), "0:"+strings.Repeat("a", 64)
	for _, args := range [][]string{
		{"-sale-contract", contract}, {"-sale-nft", nft},
		{"-sale-contract", nft, "-sale-nft", nft},
		{"-sale-contract", "invalid", "-sale-nft", nft},
		{"-sale-contract", contract, "-sale-nft", nft, "-replay", "transfer.json"},
		{"-sale-contract", contract, "-sale-nft", nft, "-gift-reference", "ref.json"},
		{"-replay-sale", "sale.json", "-replay-membership", "member.json"},
		{"-replay-sale", "sale.json", "-sale-nft", nft},
	} {
		_, err := runArgsWithClientFactory(args, func(string) (*toncenter.Client, error) {
			t.Fatal("invalid sale mode reached source construction")
			return nil, toncenter.ErrInvalid
		})
		if err != toncenter.ErrInvalid {
			t.Fatal("ambiguous sale capture mode accepted")
		}
	}
}

func TestAuctionReplayUsesNoCredentialsOrSourceAndReturnsOnlySafeFacts(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "tests", "fixtures", "toncenter-auctions")
	for _, name := range []string{"not_ended", "ended", "canceled", "zero_bid", "unknown", "empty"} {
		result, err := runArgsWithClientFactory([]string{"-replay-auction", filepath.Join(root, name+".json"), "-credentials", "PRIVATE_SECRET_MISSING"}, func(string) (*toncenter.Client, error) {
			t.Fatal("offline auction replay constructed a source client")
			return nil, toncenter.ErrInvalid
		})
		if err != nil {
			t.Fatal("auction replay failed", name)
		}
		summary := result.(map[string]any)
		if summary["status"] != "replayed" || summary["source_requests"] != 0 || summary["recorded_request_count"] != 1 || summary["scope"] != "provider_indexed_auction_state_only" {
			t.Fatal("auction replay misreported source work")
		}
		data, _ := json.Marshal(summary)
		for _, forbidden := range []string{"PRIVATE_SECRET", "0:", "last_bid", "owner", "bidder", "winner", "finality", "freshness"} {
			if strings.Contains(string(data), forbidden) {
				t.Fatal("auction summary exposed asset or personal details")
			}
		}
	}
}

func TestAuctionModesRejectAmbiguityBeforeCredentials(t *testing.T) {
	contract, nft := "0:"+strings.Repeat("e", 64), "0:"+strings.Repeat("a", 64)
	for _, args := range [][]string{
		{"-auction-contract", contract}, {"-auction-nft", nft},
		{"-auction-contract", nft, "-auction-nft", nft},
		{"-auction-contract", "invalid", "-auction-nft", nft},
		{"-auction-contract", contract, "-auction-nft", nft, "-sale-contract", contract, "-sale-nft", nft},
		{"-auction-contract", contract, "-auction-nft", nft, "-replay", "transfer.json"},
		{"-auction-contract", contract, "-auction-nft", nft, "-verify-membership", "member.json"},
		{"-replay-auction", "auction.json", "-replay-sale", "sale.json"},
		{"-replay-auction", "auction.json", "-auction-nft", nft},
		{"-replay-auction", "auction.json", "-sale-nft", nft},
	} {
		_, err := runArgsWithClientFactory(args, func(string) (*toncenter.Client, error) {
			t.Fatal("ambiguous auction mode reached credentials/source")
			return nil, toncenter.ErrInvalid
		})
		if err != toncenter.ErrInvalid {
			t.Fatal("ambiguous auction mode accepted")
		}
	}
}

func TestTelemintReplayIsOfflineAndReturnsNoAssetOrPersonalFacts(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "tests", "fixtures", "toncenter-telemint")
	for _, name := range []string{"username", "number", "missing_name", "zero_bid", "past_deadline", "empty"} {
		result, err := runArgsWithClientFactory([]string{"-replay-telemint", filepath.Join(root, name+".json"), "-credentials", "PRIVATE_SECRET_MISSING"}, func(string) (*toncenter.Client, error) {
			t.Fatal("offline telemint replay constructed a source client")
			return nil, toncenter.ErrInvalid
		})
		if err != nil {
			t.Fatal("offline telemint replay failed", name)
		}
		summary := result.(map[string]any)
		if summary["status"] != "replayed" || summary["source_requests"] != 0 || summary["recorded_request_count"] != 1 || summary["outcome"] != "unavailable" || summary["scope"] != "provider_indexed_telemint_asset_facts_only" {
			t.Fatal("replay fabricated source work or an outcome")
		}
		data, _ := json.Marshal(summary)
		for _, forbidden := range []string{"PRIVATE_SECRET", "0:", "fixture_user", "88812345678", "token_name", "bidder", "beneficiary", "owner", "finality", "freshness"} {
			if strings.Contains(string(data), forbidden) {
				t.Fatal("telemint summary exposed asset or personal facts")
			}
		}
	}
}

func TestTelemintModesRequireCanonicalCompleteIndependentContext(t *testing.T) {
	nft := "0:" + strings.Repeat("d", 64)
	valid := []string{"-telemint-nft", nft, "-telemint-kind", "username", "-telemint-value", "fixture_user"}
	for _, args := range [][]string{
		{"-telemint-nft", nft}, {"-telemint-kind", "username"}, {"-telemint-value", "fixture_user"},
		{"-telemint-nft", nft, "-telemint-kind", "username"},
		{"-telemint-nft", nft, "-telemint-kind", "gift", "-telemint-value", "fixture_user"},
		{"-telemint-nft", nft, "-telemint-kind", "username", "-telemint-value", "@Fixture_User"},
		{"-telemint-nft", "invalid", "-telemint-kind", "username", "-telemint-value", "fixture_user"},
		append(append([]string{}, valid...), "-replay-auction", "auction.json"),
		append(append([]string{}, valid...), "-nft-address", nft),
		append(append([]string{}, valid...), "-sale-contract", "0:"+strings.Repeat("e", 64), "-sale-nft", nft),
		{"-replay-telemint", "telemint.json", "-replay-sale", "sale.json"},
		{"-replay-telemint", "telemint.json", "-telemint-kind", "username"},
	} {
		_, err := runArgsWithClientFactory(args, func(string) (*toncenter.Client, error) {
			t.Fatal("invalid telemint context reached source construction")
			return nil, toncenter.ErrInvalid
		})
		if err != toncenter.ErrInvalid {
			t.Fatal("ambiguous/noncanonical telemint mode accepted")
		}
	}
}

func TestAuctionGetterReplayIsOfflineAndDoesNotClaimDeploymentOrIdentity(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "tests", "fixtures", "ton-auction-getters")
	for _, name := range []string{"telemint", "gift_v1", "gift_v2_pending", "zero", "no_auction", "failed"} {
		result, err := runArgsWithClientFactory([]string{"-replay-auction-getter", filepath.Join(root, name+".json"), "-credentials", "PRIVATE_SECRET_MISSING"}, func(string) (*toncenter.Client, error) {
			t.Fatal("getter replay constructed a source client")
			return nil, toncenter.ErrInvalid
		})
		if err != nil {
			t.Fatal("getter replay failed", name)
		}
		summary := result.(map[string]any)
		if summary["source_requests"] != 0 || summary["deployment_verified"] != false || summary["outcome"] != "unavailable" || summary["dataset"] != "synthetic-ton-auction-getter-v1" {
			t.Fatal("getter replay inferred source work or deployment/lifecycle proof")
		}
		data, _ := json.Marshal(summary)
		for _, forbidden := range []string{"PRIVATE_SECRET", "code_hash", "bidder", "bid_ts", "winner", "finality", "freshness"} {
			if strings.Contains(string(data), forbidden) {
				t.Fatal("getter summary exposed private or unsupported facts")
			}
		}
	}
	_, err := runArgsWithClientFactory([]string{"-replay-auction-getter", "getter.json", "-replay-auction", "auction.json"}, func(string) (*toncenter.Client, error) {
		t.Fatal("ambiguous replay constructed a client")
		return nil, toncenter.ErrInvalid
	})
	if err != toncenter.ErrInvalid {
		t.Fatal("ambiguous getter replay accepted")
	}
}

func TestCodeReplayIsOfflineAndKeepsPrivateAndProofFactsOutOfSummary(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "tests", "fixtures", "toncenter-code")
	for _, name := range []string{"matched_library", "unrecognized", "inactive", "suspended", "missing_code", "missing_suspension"} {
		result, err := runArgsWithClientFactory([]string{"-replay-code", filepath.Join(root, name+".json"), "-credentials", "PRIVATE_SECRET_MISSING"}, func(string) (*toncenter.Client, error) {
			t.Fatal("offline code replay created client")
			return nil, toncenter.ErrInvalid
		})
		if err != nil {
			t.Fatal("code replay failed", name)
		}
		s := result.(map[string]any)
		if s["source_requests"] != 0 || s["recorded_request_count"] != 2 || s["deployment_verified"] != false || s["outcome"] != "unavailable" {
			t.Fatal("replay fabricated requests or proof")
		}
		data, _ := json.Marshal(s)
		for _, key := range []string{"PRIVATE_SECRET", "0:", "code_hash", "root_hash", "owner", "bidder", "balance", "boc"} {
			if strings.Contains(string(data), key) {
				t.Fatal("code summary exposed source/personal details")
			}
		}
	}
	for _, args := range [][]string{{"-capture-code", "invalid"}, {"-capture-code", "0:" + strings.Repeat("a", 64), "-replay-code", "code.json"}, {"-replay-code", "code.json", "-replay-auction-getter", "getter.json"}} {
		_, err := runArgsWithClientFactory(args, func(string) (*toncenter.Client, error) {
			t.Fatal("invalid mode reached client")
			return nil, toncenter.ErrInvalid
		})
		if err != toncenter.ErrInvalid {
			t.Fatal("ambiguous/noncanonical code mode accepted")
		}
	}
}

func TestAuctionCaptureReplayIsOfflineAndOmitsAddressesAndBidderFacts(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "tests", "fixtures", "ton-auction-capture")
	for _, name := range []string{"observed", "zero", "no_auction", "failed", "unrecognized", "inactive", "suspended", "missing_code", "missing_suspension"} {
		result, err := runArgsWithClientFactory([]string{"-replay-auction-capture", filepath.Join(root, name+".json"), "-credentials", "PRIVATE_SECRET_MISSING"}, func(string) (*toncenter.Client, error) {
			t.Fatal("offline auction capture replay created client")
			return nil, toncenter.ErrInvalid
		})
		if err != nil {
			t.Fatal("auction capture replay failed", name)
		}
		s := result.(map[string]any)
		want := 2
		if name == "observed" || name == "zero" || name == "no_auction" || name == "failed" {
			want = 3
		}
		if s["source_requests"] != 0 || s["recorded_request_count"] != want || s["deployment_verified"] != false || s["outcome"] != "unavailable" {
			t.Fatal("replay invented source calls or proof")
		}
		data, _ := json.Marshal(s)
		for _, forbidden := range []string{"PRIVATE_SECRET", "0:", "code_hash", "root_hash", "bidder", "owner", "balance", "boc"} {
			if strings.Contains(string(data), forbidden) {
				t.Fatal("auction capture summary exposed source or private facts")
			}
		}
	}
	for _, args := range [][]string{
		{"-capture-auction-getter", "invalid"},
		{"-capture-auction-getter", "0:" + strings.Repeat("a", 64), "-replay-auction-capture", "sample.json"},
		{"-replay-auction-capture", "sample.json", "-replay-auction-getter", "getter.json"},
	} {
		if _, err := runArgsWithClientFactory(args, func(string) (*toncenter.Client, error) {
			t.Fatal("invalid mode reached source")
			return nil, toncenter.ErrInvalid
		}); err != toncenter.ErrInvalid {
			t.Fatal("ambiguous/invalid capture mode accepted")
		}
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
