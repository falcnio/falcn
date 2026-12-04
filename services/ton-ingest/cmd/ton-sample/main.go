// ton-sample captures public NFT facts for Phase 0 replay, not production ingest.
package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lochin-app/lochin/libs/sources"
	"github.com/lochin-app/lochin/libs/toncenter"
)

func credentialsPath() string {
	if root := os.Getenv("LOCALAPPDATA"); root != "" {
		return filepath.Join(root, "Lochin", "secrets", "dev-credentials.json")
	}
	root, _ := os.UserHomeDir()
	return filepath.Join(root, ".config", "lochin", "secrets", "dev-credentials.json")
}

func loadKey(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", toncenter.ErrInvalid
	}
	absolute, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", toncenter.ErrInvalid
	}
	wd, _ := os.Getwd()
	for root := wd; ; root = filepath.Dir(root) {
		if data, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil && strings.Contains(string(data), "module github.com/lochin-app/lochin") {
			if strings.EqualFold(filepath.VolumeName(root), filepath.VolumeName(absolute)) {
				rel, err := filepath.Rel(root, absolute)
				if err != nil || rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel) {
					return "", toncenter.ErrInvalid
				}
			}
			break
		}
		if filepath.Dir(root) == root {
			break
		}
	}
	file, err := os.Open(absolute)
	if err != nil {
		return "", toncenter.ErrInvalid
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 65537))
	if err != nil || len(data) > 65536 || sources.ValidateJSON(data) != nil {
		return "", toncenter.ErrInvalid
	}
	var config struct {
		Version  uint16          `json:"schema_version"`
		Telegram json.RawMessage `json:"telegram"`
		Chain    json.RawMessage `json:"chain"`
	}
	var chain struct {
		Provider string `json:"provider"`
		APIKey   string `json:"api_key"`
	}
	if sources.DecodeObject(data, &config, []string{"schema_version", "chain"}, nil, "telegram") != nil || config.Version != 1 || sources.DecodeObject(config.Chain, &chain, []string{"provider", "api_key"}, nil) != nil || chain.Provider != "toncenter" {
		return "", toncenter.ErrInvalid
	}
	return chain.APIKey, nil
}

func readBounded(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, toncenter.ErrInvalid
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, toncenter.ErrInvalid
	}
	return data, nil
}

func loadGiftReference(path string) (toncenter.GiftReference, error) {
	var reference toncenter.GiftReference
	data, err := readBounded(path, 65536)
	if err != nil || json.Unmarshal(data, &reference) != nil {
		return reference, toncenter.ErrInvalid
	}
	return reference, nil
}

func discoveryResult(status string, bundle toncenter.DiscoveryBundle) map[string]any {
	return map[string]any{"status": status, "request_count": len(bundle.Calls),
		"nft_binding": bundle.Facts.NFTBinding, "collection_binding": bundle.Facts.CollectionBinding,
		"name_matches": bundle.Facts.NameMatches, "reason": bundle.Facts.Reason,
		"ownership_payload_retained": false, "scope": "observed_gift_binding_sample_only"}
}

func membershipResult(status string, bundle toncenter.MembershipBundle) map[string]any {
	var seqno *uint32
	if bundle.Snapshot.Head != nil {
		value := bundle.Snapshot.Head.Seqno
		seqno = &value
	}
	return map[string]any{"status": status, "membership": bundle.Facts.Status, "reason": bundle.Facts.Reason,
		"request_count": len(bundle.Snapshot.Calls), "masterchain_seqno": seqno,
		"scope": "provider_getter_membership_sample_only"}
}

func canonicalNFTAddress(value string) bool {
	parts := strings.Split(value, ":")
	if len(parts) != 2 || len(parts[1]) != 64 || parts[1] != strings.ToLower(parts[1]) {
		return false
	}
	workchain, err := strconv.ParseInt(parts[0], 10, 8)
	if err != nil || strconv.FormatInt(workchain, 10) != parts[0] {
		return false
	}
	_, err = hex.DecodeString(parts[1])
	return err == nil
}

func transferResult(bundle toncenter.Bundle, filtered bool) map[string]any {
	scope := "generic_nft_sample_only"
	if filtered {
		scope = "filtered_nft_sample_only"
	}
	return map[string]any{"status": "captured", "request_count": len(bundle.Calls), "msg_index": bundle.Facts.MsgIndex,
		"finality": bundle.Facts.Finality, "reason": bundle.Facts.Reason, "ownership_payload_retained": false, "scope": scope}
}

func runArgs(args []string) (any, error) {
	flags := flag.NewFlagSet("ton-sample", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	path := flags.String("credentials", credentialsPath(), "External protected development credential file")
	output := flags.String("output", "", "New public-fact sample file; existing files are refused")
	replay := flags.String("replay", "", "Replay an existing sanitized transfer bundle offline")
	replayDiscovery := flags.String("replay-discovery", "", "Replay an existing gift-discovery bundle offline")
	replayMembership := flags.String("replay-membership", "", "Replay an existing gift-membership bundle offline")
	giftReference := flags.String("gift-reference", "", "Existing closed public Telegram gift reference")
	verifyMembership := flags.String("verify-membership", "", "Verify saved gift-discovery evidence through contract getters")
	nftAddress := flags.String("nft-address", "", "Optional exact canonical raw NFT address for live transfer sampling")
	if flags.Parse(args) != nil || flags.NArg() != 0 {
		return nil, toncenter.ErrInvalid
	}
	modes := 0
	for _, value := range []string{*replay, *replayDiscovery, *replayMembership, *giftReference, *verifyMembership, *nftAddress} {
		if value != "" {
			modes++
		}
	}
	if modes > 1 || *nftAddress != "" && !canonicalNFTAddress(*nftAddress) {
		return nil, toncenter.ErrInvalid
	}
	if *replay != "" || *replayDiscovery != "" || *replayMembership != "" {
		input := *replay
		if *replayDiscovery != "" {
			input = *replayDiscovery
		}
		if *replayMembership != "" {
			input = *replayMembership
		}
		data, err := readBounded(input, sources.MaxObservationBytes)
		if err != nil {
			return nil, toncenter.ErrInvalid
		}
		if *replayMembership != "" {
			var bundle toncenter.MembershipBundle
			if json.Unmarshal(data, &bundle) != nil {
				return nil, toncenter.ErrInvalid
			}
			return membershipResult("replayed", bundle), nil
		}
		if *replayDiscovery != "" {
			var bundle toncenter.DiscoveryBundle
			if json.Unmarshal(data, &bundle) != nil {
				return nil, toncenter.ErrInvalid
			}
			return discoveryResult("replayed", bundle), nil
		}
		var bundle toncenter.Bundle
		if json.Unmarshal(data, &bundle) != nil {
			return nil, toncenter.ErrInvalid
		}
		return map[string]any{"status": "replayed", "msg_index": bundle.Facts.MsgIndex, "finality": bundle.Facts.Finality, "reason": bundle.Facts.Reason}, nil
	}
	if *output == "" {
		return nil, toncenter.ErrInvalid
	}
	if _, err := os.Lstat(*output); !os.IsNotExist(err) {
		return nil, toncenter.ErrInvalid
	}
	var reference toncenter.GiftReference
	if *giftReference != "" {
		var err error
		reference, err = loadGiftReference(*giftReference)
		if err != nil {
			return nil, toncenter.ErrInvalid
		}
	}
	var discovery toncenter.DiscoveryBundle
	if *verifyMembership != "" {
		data, err := readBounded(*verifyMembership, sources.MaxObservationBytes)
		if err != nil || json.Unmarshal(data, &discovery) != nil {
			return nil, toncenter.ErrInvalid
		}
	}
	key, err := loadKey(*path)
	if err != nil {
		return nil, &toncenter.APIError{Code: "CREDENTIAL_CONFIG_UNAVAILABLE"}
	}
	client, err := toncenter.NewClient(key)
	if err != nil {
		return nil, err
	}
	var captured any
	var summary map[string]any
	if *verifyMembership != "" {
		bundle, err := client.VerifyMembership(context.Background(), discovery)
		if err != nil {
			return nil, err
		}
		captured = bundle
		summary = membershipResult("captured", bundle)
	} else if *giftReference != "" {
		bundle, err := client.DiscoverGift(context.Background(), reference)
		if err != nil {
			return nil, err
		}
		captured = bundle
		summary = discoveryResult("captured", bundle)
	} else {
		var bundle toncenter.Bundle
		if *nftAddress != "" {
			bundle, err = client.CaptureNFT(context.Background(), *nftAddress)
		} else {
			bundle, err = client.Capture(context.Background())
		}
		if err != nil {
			return nil, err
		}
		captured = bundle
		summary = transferResult(bundle, *nftAddress != "")
	}
	data, err := json.MarshalIndent(captured, "", "  ")
	if err != nil || len(data) > sources.MaxObservationBytes {
		return nil, toncenter.ErrInvalid
	}
	if os.MkdirAll(filepath.Dir(*output), 0700) != nil {
		return nil, toncenter.ErrInvalid
	}
	file, err := os.OpenFile(*output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, toncenter.ErrInvalid
	}
	_, err = file.Write(append(data, '\n'))
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return nil, toncenter.ErrInvalid
	}
	return summary, nil
}

func run() (any, error) {
	return runArgs(os.Args[1:])
}

func main() {
	value, err := run()
	if err != nil {
		value = map[string]any{"status": "unavailable", "detail": "Credential, provider or observation unavailable; no raw response retained."}
		if failure, ok := err.(*toncenter.APIError); ok {
			value = map[string]any{"status": "unavailable", "code": failure.Code, "http_status": failure.HTTPStatus, "retry_after_seconds": failure.RetryAfterSeconds}
		}
	}
	data, _ := json.MarshalIndent(value, "", "  ")
	fmt.Println(string(data))
	if err != nil {
		os.Exit(2)
	}
}
