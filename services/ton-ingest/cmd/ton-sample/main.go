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
	key, err := sources.ReadExternalProviderKey(path, "toncenter")
	if err != nil {
		return "", toncenter.ErrInvalid
	}
	return key, nil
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

func saleResult(status string, bundle toncenter.SaleBundle) map[string]any {
	requests := 0
	if status == "captured" {
		requests = 1
	}
	return map[string]any{"status": status, "recorded_request_count": 1, "source_requests": requests, "indexed_record": bundle.Facts.IndexedRecord,
		"completion": bundle.Facts.Completion, "identities_retained": false,
		"scope": "provider_indexed_sale_state_only"}
}

func auctionResult(status string, bundle toncenter.AuctionBundle) map[string]any {
	requests := 0
	if status == "captured" {
		requests = 1
	}
	return map[string]any{"status": status, "recorded_request_count": 1, "source_requests": requests,
		"indexed_record": bundle.Facts.IndexedRecord, "end_state": bundle.Facts.EndState,
		"identities_retained": false, "scope": "provider_indexed_auction_state_only"}
}

func telemintResult(status string, bundle toncenter.TelemintBundle) map[string]any {
	requests := 0
	if status == "captured" {
		requests = 1
	}
	return map[string]any{"status": status, "recorded_request_count": 1, "source_requests": requests,
		"indexed_record": bundle.Facts.IndexedRecord, "name_binding": bundle.Facts.NameBinding,
		"outcome": bundle.Facts.Outcome, "identities_retained": false,
		"scope": "provider_indexed_telemint_asset_facts_only"}
}

func codeResult(status string, bundle toncenter.CodeBundle) map[string]any {
	requests := 0
	if status == "captured" {
		requests = 2
	}
	return map[string]any{"status": status, "source_requests": requests, "recorded_request_count": 2,
		"code_status": bundle.Facts.Status, "deployment_verified": false, "outcome": "unavailable",
		"identities_retained": false, "scope": "provider_block_bound_code_only"}
}

func auctionCaptureResult(status string, bundle toncenter.AuctionCaptureBundle) map[string]any {
	count := 2 + len(bundle.Snapshot.Calls)
	requests := 0
	if status == "captured" {
		requests = count
	}
	return map[string]any{"status": status, "source_requests": requests, "recorded_request_count": count,
		"code_status": bundle.Snapshot.Code.Facts.Status, "getter_status": bundle.Facts.Status,
		"reason": bundle.Facts.Reason, "deployment_verified": false, "outcome": "unavailable",
		"identities_retained": false, "scope": "provider_block_bound_auction_getter_only"}
}

func getgemsAuctionCaptureResult(status string, bundle toncenter.GetgemsAuctionCaptureBundle) map[string]any {
	count := 2 + len(bundle.Snapshot.Calls)
	requests := 0
	if status == "captured" {
		requests = count
	}
	return map[string]any{"status": status, "source_requests": requests, "recorded_request_count": count,
		"code_status": bundle.Snapshot.Code.Facts.Status, "getter_status": bundle.Facts.Status,
		"reason": bundle.Facts.Reason, "deployment_verified": false, "outcome": bundle.Facts.Outcome,
		"identities_retained": false, "scope": "provider_block_bound_getgems_auction_getter_only"}
}

func fixPriceCaptureResult(status string, bundle toncenter.FixPriceCaptureBundle) map[string]any {
	count := 2 + len(bundle.Snapshot.Calls)
	requests := 0
	if status == "captured" {
		requests = count
	}
	return map[string]any{"status": status, "source_requests": requests, "recorded_request_count": count,
		"code_status": bundle.Snapshot.Code.Facts.Status, "getter_status": bundle.Facts.Status,
		"reason": bundle.Facts.Reason, "deployment_verified": false, "outcome": bundle.Facts.Outcome,
		"identities_retained": false, "scope": "provider_block_bound_fixprice_getter_only"}
}

func runArgs(args []string) (any, error) {
	return runArgsWithClientFactory(args, toncenter.NewClient)
}

// Tests inject a client factory rather than weakening the production transport
// or relying on process-global HTTP state to prevent upstream requests.
func runArgsWithClientFactory(args []string, newClient func(string) (*toncenter.Client, error)) (any, error) {
	flags := flag.NewFlagSet("ton-sample", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	path := flags.String("credentials", credentialsPath(), "External protected development credential file")
	output := flags.String("output", "", "New public-fact sample file; existing files are refused")
	replay := flags.String("replay", "", "Replay an existing sanitized transfer bundle offline")
	replayDiscovery := flags.String("replay-discovery", "", "Replay an existing gift-discovery bundle offline")
	replayMembership := flags.String("replay-membership", "", "Replay an existing gift-membership bundle offline")
	replaySale := flags.String("replay-sale", "", "Replay a sanitized indexed-sale bundle offline")
	saleContract := flags.String("sale-contract", "", "One exact canonical fixed-price contract address")
	saleNFT := flags.String("sale-nft", "", "Independent expected NFT address for the indexed-sale read")
	replayAuction := flags.String("replay-auction", "", "Replay a sanitized indexed-auction bundle offline")
	auctionContract := flags.String("auction-contract", "", "One exact canonical Getgems auction contract address")
	auctionNFT := flags.String("auction-nft", "", "Independent expected NFT address for the indexed-auction read")
	replayTelemint := flags.String("replay-telemint", "", "Replay a sanitized indexed-telemint bundle offline")
	replayAuctionGetter := flags.String("replay-auction-getter", "", "Replay a catalog-bound numeric getter sample offline")
	replayCode := flags.String("replay-code", "", "Replay a sanitized provider block/code sample offline")
	captureCode := flags.String("capture-code", "", "One canonical raw NFT account for a bounded code sample")
	captureAuctionGetter := flags.String("capture-auction-getter", "", "One canonical raw NFT for a block-bound numeric auction getter")
	replayAuctionCapture := flags.String("replay-auction-capture", "", "Replay a sanitized block-bound auction getter bundle offline")
	captureFixPriceGetter := flags.String("capture-fixprice-getter", "", "One canonical raw sale contract for a block-bound fix-price getter")
	replayFixPriceCapture := flags.String("replay-fixprice-capture", "", "Replay a sanitized block-bound fixprice getter bundle offline")
	captureGetgemsAuction := flags.String("capture-getgems-auction-getter", "", "One canonical raw Getgems auction contract for a block-bound auction getter")
	replayGetgemsAuction := flags.String("replay-getgems-auction-capture", "", "Replay a sanitized block-bound Getgems auction getter bundle offline")
	telemintNFT := flags.String("telemint-nft", "", "Exact canonical NFT/auction address for a telemint read")
	telemintKind := flags.String("telemint-kind", "", "Independent expected asset type: username or number")
	telemintValue := flags.String("telemint-value", "", "Independent expected canonical public collectible name")
	giftReference := flags.String("gift-reference", "", "Existing closed public Telegram gift reference")
	verifyMembership := flags.String("verify-membership", "", "Verify saved gift-discovery evidence through contract getters")
	nftAddress := flags.String("nft-address", "", "Optional exact canonical raw NFT address for live transfer sampling")
	if flags.Parse(args) != nil || flags.NArg() != 0 {
		return nil, toncenter.ErrInvalid
	}
	modes := 0
	for _, value := range []string{*replay, *replayDiscovery, *replayMembership, *replaySale, *saleContract, *replayAuction, *auctionContract, *replayTelemint, *replayAuctionGetter, *replayCode, *captureCode, *captureAuctionGetter, *replayAuctionCapture, *captureFixPriceGetter, *replayFixPriceCapture, *captureGetgemsAuction, *replayGetgemsAuction, *telemintNFT, *giftReference, *verifyMembership, *nftAddress} {
		if value != "" {
			modes++
		}
	}
	if modes > 1 || *nftAddress != "" && !canonicalNFTAddress(*nftAddress) {
		return nil, toncenter.ErrInvalid
	}
	if *captureCode != "" && !canonicalNFTAddress(*captureCode) || *captureAuctionGetter != "" && !canonicalNFTAddress(*captureAuctionGetter) || *captureFixPriceGetter != "" && !canonicalNFTAddress(*captureFixPriceGetter) || *captureGetgemsAuction != "" && !canonicalNFTAddress(*captureGetgemsAuction) {
		return nil, toncenter.ErrInvalid
	}
	saleBinding := toncenter.SaleBinding{ContractAddress: *saleContract, NFTAddress: *saleNFT}
	if (*saleContract == "") != (*saleNFT == "") || *saleContract != "" && saleBinding.Validate() != nil {
		return nil, toncenter.ErrInvalid
	}
	auctionBinding := toncenter.AuctionBinding{ContractAddress: *auctionContract, NFTAddress: *auctionNFT}
	if (*auctionContract == "") != (*auctionNFT == "") || *auctionContract != "" && auctionBinding.Validate() != nil {
		return nil, toncenter.ErrInvalid
	}
	telemintBinding := toncenter.TelemintBinding{NFTAddress: *telemintNFT, AssetType: *telemintKind, Value: *telemintValue}
	if (*telemintNFT != "" || *telemintKind != "" || *telemintValue != "") && telemintBinding.Validate() != nil {
		return nil, toncenter.ErrInvalid
	}
	if *replay != "" || *replayDiscovery != "" || *replayMembership != "" || *replaySale != "" || *replayAuction != "" || *replayTelemint != "" || *replayAuctionGetter != "" || *replayCode != "" || *replayAuctionCapture != "" || *replayFixPriceCapture != "" || *replayGetgemsAuction != "" {
		input := *replay
		if *replayDiscovery != "" {
			input = *replayDiscovery
		}
		if *replayMembership != "" {
			input = *replayMembership
		}
		if *replaySale != "" {
			input = *replaySale
		}
		if *replayAuction != "" {
			input = *replayAuction
		}
		if *replayTelemint != "" {
			input = *replayTelemint
		}
		if *replayAuctionGetter != "" {
			input = *replayAuctionGetter
		}
		if *replayCode != "" {
			input = *replayCode
		}
		if *replayAuctionCapture != "" {
			input = *replayAuctionCapture
		}
		if *replayFixPriceCapture != "" {
			input = *replayFixPriceCapture
		}
		if *replayGetgemsAuction != "" {
			input = *replayGetgemsAuction
		}
		data, err := readBounded(input, sources.MaxObservationBytes)
		if err != nil {
			return nil, toncenter.ErrInvalid
		}
		if *replayAuctionCapture != "" {
			var bundle toncenter.AuctionCaptureBundle
			if json.Unmarshal(data, &bundle) != nil {
				return nil, toncenter.ErrInvalid
			}
			return auctionCaptureResult("replayed", bundle), nil
		}
		if *replayFixPriceCapture != "" {
			var bundle toncenter.FixPriceCaptureBundle
			if json.Unmarshal(data, &bundle) != nil {
				return nil, toncenter.ErrInvalid
			}
			return fixPriceCaptureResult("replayed", bundle), nil
		}
		if *replayGetgemsAuction != "" {
			var bundle toncenter.GetgemsAuctionCaptureBundle
			if json.Unmarshal(data, &bundle) != nil {
				return nil, toncenter.ErrInvalid
			}
			return getgemsAuctionCaptureResult("replayed", bundle), nil
		}
		if *replayCode != "" {
			var bundle toncenter.CodeBundle
			if json.Unmarshal(data, &bundle) != nil {
				return nil, toncenter.ErrInvalid
			}
			return codeResult("replayed", bundle), nil
		}
		if *replayAuctionGetter != "" {
			var sample toncenter.AuctionGetterSample
			if json.Unmarshal(data, &sample) != nil {
				return nil, toncenter.ErrInvalid
			}
			return map[string]any{"status": "replayed", "dataset": sample.Dataset, "source_requests": 0,
				"getter_status": sample.Facts.Status, "outcome": sample.Facts.Outcome,
				"deployment_verified": false, "identities_retained": false}, nil
		}
		if *replayTelemint != "" {
			var bundle toncenter.TelemintBundle
			if json.Unmarshal(data, &bundle) != nil {
				return nil, toncenter.ErrInvalid
			}
			return telemintResult("replayed", bundle), nil
		}
		if *replayAuction != "" {
			var bundle toncenter.AuctionBundle
			if json.Unmarshal(data, &bundle) != nil {
				return nil, toncenter.ErrInvalid
			}
			return auctionResult("replayed", bundle), nil
		}
		if *replaySale != "" {
			var bundle toncenter.SaleBundle
			if json.Unmarshal(data, &bundle) != nil {
				return nil, toncenter.ErrInvalid
			}
			return saleResult("replayed", bundle), nil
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
	client, err := newClient(key)
	if err != nil {
		return nil, err
	}
	var captured any
	var summary map[string]any
	if *captureGetgemsAuction != "" {
		bundle, err := client.CaptureGetgemsAuctionGetter(context.Background(), *captureGetgemsAuction)
		if err != nil {
			return nil, err
		}
		captured, summary = bundle, getgemsAuctionCaptureResult("captured", bundle)
	} else if *captureFixPriceGetter != "" {
		bundle, err := client.CaptureFixPriceGetter(context.Background(), *captureFixPriceGetter)
		if err != nil {
			return nil, err
		}
		captured, summary = bundle, fixPriceCaptureResult("captured", bundle)
	} else if *captureAuctionGetter != "" {
		bundle, err := client.CaptureAuctionGetter(context.Background(), *captureAuctionGetter)
		if err != nil {
			return nil, err
		}
		captured, summary = bundle, auctionCaptureResult("captured", bundle)
	} else if *captureCode != "" {
		bundle, err := client.CaptureCode(context.Background(), *captureCode)
		if err != nil {
			return nil, err
		}
		captured, summary = bundle, codeResult("captured", bundle)
	} else if *telemintNFT != "" {
		bundle, err := client.CaptureTelemint(context.Background(), telemintBinding)
		if err != nil {
			return nil, err
		}
		captured, summary = bundle, telemintResult("captured", bundle)
	} else if *auctionContract != "" {
		bundle, err := client.CaptureAuction(context.Background(), auctionBinding)
		if err != nil {
			return nil, err
		}
		captured, summary = bundle, auctionResult("captured", bundle)
	} else if *saleContract != "" {
		bundle, err := client.CaptureSale(context.Background(), saleBinding)
		if err != nil {
			return nil, err
		}
		captured, summary = bundle, saleResult("captured", bundle)
	} else if *verifyMembership != "" {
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
