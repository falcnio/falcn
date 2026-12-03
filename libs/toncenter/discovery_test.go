package toncenter

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const maximumNFTIndex = "115792089237316195423570985008687907853269984665640564039457584007913129639935"

func discoveryCollectionAddress() string { return "0:" + strings.Repeat("b", 64) }

func sampleDiscoveryReference(t *testing.T) GiftReference {
	t.Helper()
	ref := GiftReference{
		SchemaVersion: 1, Dataset: "synthetic-telegram-gift-reference-v1",
		SourceBundleSHA256: hash64(), SourceRecordsSHA256: strings.Repeat("2", 64),
		SchemaSelectionSHA256: strings.Repeat("3", 64), ClientLayer: 233,
		ObservedAt: time.Unix(observedUnix, 0).UTC(), GiftID: "999001",
		Title: "Imaginary Gift", Slug: "ImaginaryGift-337", Num: 337, NFTAddress: pointer(nftAddress()),
	}
	if err := ref.Validate(); err != nil {
		t.Fatal(err)
	}
	return ref
}

func rawDiscoveryItem() string {
	return fmt.Sprintf(`{"nft_items":[{"address":%q,"init":true,"index":%q,"collection_address":%q,"code_hash":%q,"data_hash":%q,"last_transaction_lt":"18446744073709551615","content":{"name":"Imaginary Gift #337","uri":"https://metadata.invalid/PRIVATE_SECRET","image":"http://127.0.0.1/PRIVATE_SECRET","description":"PRIVATE_SECRET","attributes":[{"sender":"PRIVATE_SECRET"}]},"owner_address":"PRIVATE_SECRET","original_sender":"PRIVATE_SECRET","recipient":"PRIVATE_SECRET","message":"PRIVATE_SECRET"}],"address_book":{"PRIVATE_SECRET":{}},"metadata":{"PRIVATE_SECRET":{"uri":"https://metadata.invalid/PRIVATE_SECRET"}}}`, "0:"+strings.Repeat("A", 64), maximumNFTIndex, discoveryCollectionAddress(), base64.StdEncoding.EncodeToString(bytes32(0x33)), base64.StdEncoding.EncodeToString(bytes32(0x44)))
}

func rawDiscoveryCollection() string {
	return fmt.Sprintf(`{"nft_collections":[{"address":%q,"code_hash":%q,"data_hash":%q,"next_item_index":%q,"last_transaction_lt":"18446744073709551615","owner_address":"PRIVATE_SECRET","collection_content":{"name":"PRIVATE_SECRET","uri":"https://metadata.invalid/PRIVATE_SECRET"}}],"address_book":{"PRIVATE_SECRET":{}}}`, discoveryCollectionAddress(), base64.RawURLEncoding.EncodeToString(bytes32(0x55)), strings.Repeat("6", 64), maximumNFTIndex)
}

func sampleDiscoverySnapshot(t *testing.T) DiscoverySnapshot {
	t.Helper()
	ref := sampleDiscoveryReference(t)
	item, err := DecodeNFTItem([]byte(rawDiscoveryItem()), ref)
	if err != nil || item == nil {
		t.Fatalf("item unavailable: %v", err)
	}
	collection, err := DecodeNFTCollection([]byte(rawDiscoveryCollection()), discoveryCollectionAddress())
	if err != nil || collection == nil {
		t.Fatalf("collection unavailable: %v", err)
	}
	return DiscoverySnapshot{Reference: ref, Item: item, Collection: collection}
}

func sampleDiscoveryBundle(t *testing.T) DiscoveryBundle {
	t.Helper()
	when := time.Unix(observedUnix+100, 0).UTC()
	calls := []Call{{Endpoint: "/api/v3/nft/items", ObservedAt: when, ElapsedMS: 0}, {Endpoint: "/api/v3/nft/collections", ObservedAt: when.Add(time.Second), ElapsedMS: 0}}
	bundle, err := NewDiscoveryBundle(sampleDiscoverySnapshot(t), calls, "synthetic-toncenter-gift-discovery-v1")
	if err != nil {
		t.Fatal(err)
	}
	return bundle
}

func TestGiftReferenceHasClosedValidatedPublicContract(t *testing.T) {
	ref := sampleDiscoveryReference(t)
	data, err := json.Marshal(ref)
	if err != nil {
		t.Fatal(err)
	}
	var replay GiftReference
	if err := json.Unmarshal(data, &replay); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*GiftReference){
		"version":                   func(r *GiftReference) { r.SchemaVersion = 2 },
		"dataset":                   func(r *GiftReference) { r.Dataset = "unverified" },
		"bundle digest":             func(r *GiftReference) { r.SourceBundleSHA256 = "" },
		"record digest":             func(r *GiftReference) { r.SourceRecordsSHA256 = "PRIVATE_SECRET" },
		"selection digest":          func(r *GiftReference) { r.SchemaSelectionSHA256 = strings.Repeat("A", 64) },
		"layer":                     func(r *GiftReference) { r.ClientLayer = 0 },
		"time":                      func(r *GiftReference) { r.ObservedAt = time.Time{} },
		"non UTC":                   func(r *GiftReference) { r.ObservedAt = r.ObservedAt.In(time.FixedZone("test", 3600)) },
		"numeric identity spelling": func(r *GiftReference) { r.GiftID = "0999001" },
		"numeric identity overflow": func(r *GiftReference) { r.GiftID = "9223372036854775808" },
		"number mismatch":           func(r *GiftReference) { r.Num = 338 },
		"zero serial":               func(r *GiftReference) { r.Num = 0; r.Slug = "ImaginaryGift-0" },
		"empty title":               func(r *GiftReference) { r.Title = "" },
		"control title":             func(r *GiftReference) { r.Title = "PRIVATE_SECRET\n" },
		"long title":                func(r *GiftReference) { r.Title = strings.Repeat("x", 257) },
		"uncanonical address":       func(r *GiftReference) { r.NFTAddress = pointer("0:" + strings.Repeat("A", 64)) },
	} {
		t.Run(name, func(t *testing.T) {
			bad := ref
			mutate(&bad)
			if err := bad.Validate(); err == nil || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("invalid reference accepted or echoed")
			}
		})
	}
	for name, bad := range map[string]string{
		"private field":    strings.Replace(string(data), `{"schema_version":`, `{"owner":"PRIVATE_SECRET","schema_version":`, 1),
		"case alias":       strings.Replace(string(data), `"slug":`, `"SLUG":`, 1),
		"duplicate":        strings.Replace(string(data), `"num":337`, `"num":337,"num":338`, 1),
		"missing nullable": strings.Replace(string(data), `,"nft_address":"`+nftAddress()+`"`, "", 1),
		"null required":    strings.Replace(string(data), `"gift_id":"999001"`, `"gift_id":null`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := json.Unmarshal([]byte(bad), &replay); err == nil || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("open or malformed reference replayed")
			}
		})
	}
	ref.Slug = "iMAGinaryGift-337"
	ref.NFTAddress = nil
	data, _ = json.Marshal(ref)
	if err := json.Unmarshal(data, &replay); err != nil || replay.Slug != ref.Slug || replay.NFTAddress != nil {
		t.Fatal("observed prefix case or unavailable NFT was changed")
	}
}

func TestDiscoveryPreservesUint256IndexIndependentlyOfTelegramSerial(t *testing.T) {
	snapshot := sampleDiscoverySnapshot(t)
	item := snapshot.Item
	if item.Index == nil || *item.Index != maximumNFTIndex || snapshot.Reference.Num != 337 || snapshot.Reference.Slug != "ImaginaryGift-337" {
		t.Fatal("NFT index was rounded or confused with Telegram serial")
	}
	if item.Address != nftAddress() || item.CollectionAddress == nil || *item.CollectionAddress != discoveryCollectionAddress() || item.CodeHash == nil || *item.CodeHash != strings.Repeat("3", 64) || item.DataHash == nil || *item.DataHash != strings.Repeat("4", 64) || item.LastTransactionLT == nil || *item.LastTransactionLT != "18446744073709551615" {
		t.Fatal("source coordinates or base64 hashes were lost")
	}
	collection := snapshot.Collection
	if collection.CodeHash == nil || *collection.CodeHash != strings.Repeat("5", 64) || collection.NextItemIndex == nil || *collection.NextItemIndex != maximumNFTIndex {
		t.Fatal("collection uint256 or normalized hash lost")
	}
	zero := strings.Replace(rawDiscoveryItem(), `"index":"`+maximumNFTIndex+`"`, `"index":"0"`, 1)
	decoded, err := DecodeNFTItem([]byte(zero), snapshot.Reference)
	if err != nil || decoded.Index == nil || *decoded.Index != "0" {
		t.Fatal("zero NFT index rejected")
	}
	withUnknownNumber := strings.Replace(rawDiscoveryItem(), `{"nft_items":`, `{"unused_number":1e1000,"nft_items":`, 1)
	if _, err := DecodeNFTItem([]byte(withUnknownNumber), snapshot.Reference); err != nil {
		t.Fatal("unconsumed source number was rounded or rejected")
	}
	facts, err := DiscoverFacts(snapshot)
	if err != nil || facts.NFTBinding != "provider_reported" || facts.CollectionBinding != "provider_reported" || facts.NameMatches == nil || !*facts.NameMatches {
		t.Fatal("verified source relationship unavailable")
	}
}

func TestDiscoveryPreservesNonSequentialCollectionSentinelThroughReplay(t *testing.T) {
	raw := strings.Replace(rawDiscoveryCollection(), `"next_item_index":"`+maximumNFTIndex+`"`, `"next_item_index":"-1"`, 1)
	collection, err := DecodeNFTCollection([]byte(raw), discoveryCollectionAddress())
	if err != nil || collection == nil || collection.NextItemIndex == nil || *collection.NextItemIndex != "-1" {
		t.Fatalf("non-sequential collection sentinel lost: %v", err)
	}
	data, err := json.Marshal(collection)
	if err != nil || !strings.Contains(string(data), `"next_item_index":"-1"`) {
		t.Fatal("collection sentinel was omitted or converted to a number")
	}
	var restoredCollection NFTCollection
	if err := json.Unmarshal(data, &restoredCollection); err != nil || restoredCollection.NextItemIndex == nil || *restoredCollection.NextItemIndex != "-1" {
		t.Fatal("closed collection replay changed the sentinel")
	}
	sequential := sampleDiscoveryBundle(t)
	snapshot := sampleDiscoverySnapshot(t)
	snapshot.Collection = collection
	bundle, err := NewDiscoveryBundle(snapshot, sequential.Calls, sequential.Dataset)
	if err != nil || bundle.SnapshotHash == sequential.SnapshotHash {
		t.Fatal("bundle failed to bind the exact collection sentinel")
	}
	data, err = json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	var replay DiscoveryBundle
	if err := json.Unmarshal(data, &replay); err != nil || replay.Snapshot.Collection == nil || replay.Snapshot.Collection.NextItemIndex == nil || *replay.Snapshot.Collection.NextItemIndex != "-1" || replay.SnapshotHash != bundle.SnapshotHash {
		t.Fatal("bundle replay lost the exact non-sequential sentinel")
	}
	if replay.Snapshot.Item.Index == nil || *replay.Snapshot.Item.Index != maximumNFTIndex || replay.Snapshot.Reference.Num != 337 || replay.Facts.CollectionBinding != "provider_reported" {
		t.Fatal("collection sentinel changed independent item facts")
	}
}

func TestDiscoveryRejectsAmbiguousMalformedAndMismatchedProviderFields(t *testing.T) {
	ref := sampleDiscoveryReference(t)
	for name, bad := range map[string]string{
		"duplicate root":              strings.Replace(rawDiscoveryItem(), `{"nft_items":`, `{"nft_items":[],"nft_items":`, 1),
		"root alias":                  strings.Replace(rawDiscoveryItem(), `"nft_items":`, `"NFT_ITEMS":`, 1),
		"duplicate consumed":          strings.Replace(rawDiscoveryItem(), `"init":true`, `"init":true,"init":false`, 1),
		"row alias":                   strings.Replace(rawDiscoveryItem(), `"collection_address":`, `"COLLECTION_ADDRESS":`, 1),
		"name alias":                  strings.Replace(rawDiscoveryItem(), `"name":`, `"NAME":`, 1),
		"numeric name":                strings.Replace(rawDiscoveryItem(), `"name":"Imaginary Gift #337"`, `"name":337`, 1),
		"conflicting embedded parent": strings.Replace(rawDiscoveryItem(), `"init":true`, `"init":true,"collection":{"address":"0:`+strings.Repeat("c", 64)+`"}`, 1),
		"embedded parent alias":       strings.Replace(rawDiscoveryItem(), `"init":true`, `"init":true,"collection":{"ADDRESS":"`+discoveryCollectionAddress()+`"}`, 1),
		"numeric index":               strings.Replace(rawDiscoveryItem(), `"index":"`+maximumNFTIndex+`"`, `"index":`+maximumNFTIndex, 1),
		"uint256 overflow":            strings.Replace(rawDiscoveryItem(), maximumNFTIndex, "115792089237316195423570985008687907853269984665640564039457584007913129639936", 1),
		"noncanonical index":          strings.Replace(rawDiscoveryItem(), maximumNFTIndex, "0337", 1),
		"negative index":              strings.Replace(rawDiscoveryItem(), maximumNFTIndex, "-1", 1),
		"other negative item index":   strings.Replace(rawDiscoveryItem(), maximumNFTIndex, "-2", 1),
		"uint64 overflow":             strings.Replace(rawDiscoveryItem(), "18446744073709551615", "18446744073709551616", 1),
		"malformed flag":              strings.Replace(rawDiscoveryItem(), `"init":true`, `"init":"true"`, 1),
		"malformed hash":              strings.Replace(rawDiscoveryItem(), base64.StdEncoding.EncodeToString(bytes32(0x33)), "PRIVATE_SECRET", 1),
		"missing address":             strings.Replace(rawDiscoveryItem(), `"address":"0:`+strings.Repeat("A", 64)+`",`, "", 1),
		"different NFT":               strings.Replace(rawDiscoveryItem(), "0:"+strings.Repeat("A", 64), "0:"+strings.Repeat("c", 64), 1),
		"multiple rows":               `{"nft_items":[{},{}]}`,
		"null rows":                   `{"nft_items":null}`,
		"invalid UTF8":                string([]byte{0xff}),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeNFTItem([]byte(bad), ref); err == nil || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("ambiguous provider item accepted or echoed")
			}
		})
	}
	for name, bad := range map[string]string{
		"root alias":            strings.Replace(rawDiscoveryCollection(), `"nft_collections":`, `"NFT_COLLECTIONS":`, 1),
		"hash alias":            strings.Replace(rawDiscoveryCollection(), `"code_hash":`, `"CODE_HASH":`, 1),
		"duplicate index":       strings.Replace(rawDiscoveryCollection(), `"next_item_index":`, `"next_item_index":"1","next_item_index":`, 1),
		"numeric index":         strings.Replace(rawDiscoveryCollection(), `"next_item_index":"`+maximumNFTIndex+`"`, `"next_item_index":337`, 1),
		"numeric sentinel":      strings.Replace(rawDiscoveryCollection(), `"next_item_index":"`+maximumNFTIndex+`"`, `"next_item_index":-1`, 1),
		"negative index":        strings.Replace(rawDiscoveryCollection(), maximumNFTIndex, "-2", 1),
		"noncanonical sentinel": strings.Replace(rawDiscoveryCollection(), maximumNFTIndex, "-01", 1),
		"negative zero":         strings.Replace(rawDiscoveryCollection(), maximumNFTIndex, "-0", 1),
		"negative lt":           strings.Replace(rawDiscoveryCollection(), "18446744073709551615", "-1", 1),
		"overflow index":        strings.Replace(rawDiscoveryCollection(), maximumNFTIndex, "115792089237316195423570985008687907853269984665640564039457584007913129639936", 1),
		"different collection":  strings.Replace(rawDiscoveryCollection(), discoveryCollectionAddress(), "0:"+strings.Repeat("c", 64), 1),
		"multiple rows":         `{"nft_collections":[{},{}]}`,
	} {
		t.Run("collection "+name, func(t *testing.T) {
			if _, err := DecodeNFTCollection([]byte(bad), discoveryCollectionAddress()); err == nil || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("ambiguous provider collection accepted or echoed")
			}
		})
	}
}

func TestDiscoveryMissingEvidenceRemainsUnavailable(t *testing.T) {
	ref := sampleDiscoveryReference(t)
	item, err := DecodeNFTItem([]byte(`{"nft_items":[]}`), ref)
	if err != nil || item != nil {
		t.Fatal("absent item became a record")
	}
	collection, err := DecodeNFTCollection([]byte(`{"nft_collections":[]}`), discoveryCollectionAddress())
	if err != nil || collection != nil {
		t.Fatal("absent collection became a record")
	}
	for name, raw := range map[string]string{
		"missing": fmt.Sprintf(`{"nft_items":[{"address":%q}]}`, nftAddress()),
		"null":    fmt.Sprintf(`{"nft_items":[{"address":%q,"init":null,"index":null,"collection_address":null,"code_hash":null,"data_hash":null,"last_transaction_lt":null,"content":null}]}`, nftAddress()),
	} {
		t.Run(name, func(t *testing.T) {
			item, err := DecodeNFTItem([]byte(raw), ref)
			if err != nil || item == nil || item.Initialized != nil || item.Index != nil || item.CollectionAddress != nil || item.CodeHash != nil || item.DataHash != nil || item.LastTransactionLT != nil || item.NameMatches != nil {
				t.Fatal("missing optional facts became defaults")
			}
		})
	}
	for name, mutate := range map[string]func(*DiscoverySnapshot){
		"Telegram NFT missing":   func(s *DiscoverySnapshot) { s.Reference.NFTAddress = nil; s.Item = nil; s.Collection = nil },
		"provider item missing":  func(s *DiscoverySnapshot) { s.Item = nil; s.Collection = nil },
		"initialization missing": func(s *DiscoverySnapshot) { s.Item.Initialized = nil; s.Collection = nil },
		"uninitialized":          func(s *DiscoverySnapshot) { s.Item.Initialized = pointer(false); s.Collection = nil },
		"parent missing":         func(s *DiscoverySnapshot) { s.Item.CollectionAddress = nil; s.Collection = nil },
		"collection missing":     func(s *DiscoverySnapshot) { s.Collection = nil },
	} {
		t.Run(name, func(t *testing.T) {
			snapshot := sampleDiscoverySnapshot(t)
			mutate(&snapshot)
			facts, err := DiscoverFacts(snapshot)
			if err != nil || facts.CollectionBinding != "unavailable" {
				t.Fatal("missing parent evidence fabricated binding")
			}
			if (snapshot.Item == nil || snapshot.Item.Initialized == nil || !*snapshot.Item.Initialized) && facts.NFTBinding != "unavailable" {
				t.Fatal("missing initialization fabricated NFT binding")
			}
		})
	}
	for name, mutate := range map[string]func(*DiscoverySnapshot){
		"wrong NFT":            func(s *DiscoverySnapshot) { s.Item.Address = "0:" + strings.Repeat("c", 64) },
		"wrong parent":         func(s *DiscoverySnapshot) { s.Collection.Address = "0:" + strings.Repeat("c", 64) },
		"orphan collection":    func(s *DiscoverySnapshot) { s.Item = nil },
		"unreferenced NFT":     func(s *DiscoverySnapshot) { s.Reference.NFTAddress = nil },
		"uninitialized parent": func(s *DiscoverySnapshot) { s.Item.Initialized = pointer(false) },
	} {
		t.Run(name, func(t *testing.T) {
			snapshot := sampleDiscoverySnapshot(t)
			mutate(&snapshot)
			if _, err := DiscoverFacts(snapshot); err == nil {
				t.Fatal("mismatched relationship accepted")
			}
		})
	}
}

func TestDiscoveryNamesAreOptionalCaseSensitiveComparisonsAndPrivateDataIsDropped(t *testing.T) {
	ref := sampleDiscoveryReference(t)
	for name, replacement := range map[string]string{"match": `"name":"Imaginary Gift #337"`, "case mismatch": `"name":"imaginary Gift #337"`, "private name": `"name":"PRIVATE_SECRET"`, "missing name": `"ignored":"PRIVATE_SECRET"`, "null name": `"name":null`} {
		t.Run(name, func(t *testing.T) {
			raw := strings.Replace(rawDiscoveryItem(), `"name":"Imaginary Gift #337"`, replacement, 1)
			item, err := DecodeNFTItem([]byte(raw), ref)
			if err != nil {
				t.Fatal(err)
			}
			if name == "missing name" || name == "null name" {
				if item.NameMatches != nil {
					t.Fatal("missing name became mismatch")
				}
			} else if item.NameMatches == nil || *item.NameMatches != (name == "match") {
				t.Fatal("name comparison was normalized or guessed")
			}
			data, _ := json.Marshal(item)
			if strings.Contains(string(data), "PRIVATE_SECRET") || strings.Contains(string(data), "metadata.invalid") || strings.Contains(string(data), "owner") || strings.Contains(string(data), "content") {
				t.Fatal("private identity or metadata escaped projection")
			}
		})
	}
	data, _ := json.Marshal(sampleDiscoveryBundle(t))
	for _, secret := range []string{"PRIVATE_SECRET", "metadata.invalid", "owner_address", "original_sender", "recipient", "\"message\"", "\"content\"", "\"collection_content\""} {
		if strings.Contains(string(data), secret) {
			t.Fatalf("private field persisted: %s", secret)
		}
	}
}

func TestDiscoveryClientMakesOnlyTwoBoundFixedHostRequests(t *testing.T) {
	ref := sampleDiscoveryReference(t)
	client, _ := NewClient("synthetic_discovery_key_for_tests_only")
	requests := 0
	client.http.Transport = transportFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		if request.Method != http.MethodGet || request.URL.Scheme != "https" || request.URL.Host != "toncenter.com" || request.Header.Get("X-API-Key") != "synthetic_discovery_key_for_tests_only" || request.URL.User != nil || request.URL.Fragment != "" || strings.Contains(request.URL.RawQuery, "synthetic_discovery_key") {
			t.Fatal("provider credential or request routed incorrectly")
		}
		query := request.URL.Query()
		body := ""
		switch request.URL.Path {
		case "/api/v3/nft/items":
			if requests != 1 || query.Get("address") != nftAddress() || query.Get("limit") != "1" || query.Get("offset") != "0" || len(query) != 3 {
				t.Fatal("item request not bound and bounded")
			}
			body = rawDiscoveryItem()
		case "/api/v3/nft/collections":
			if requests != 2 || query.Get("collection_address") != discoveryCollectionAddress() || query.Get("limit") != "1" || query.Get("offset") != "0" || len(query) != 3 {
				t.Fatal("collection request not bound and bounded")
			}
			body = rawDiscoveryCollection()
		default:
			t.Fatal("unexpected request, including metadata URL fetch")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	bundle, err := client.DiscoverGift(t.Context(), ref)
	if err != nil || requests != 2 {
		t.Fatalf("bounded discovery failed: %v, calls=%d", err, requests)
	}
	data, _ := json.Marshal(bundle)
	if err := bundle.Validate(); err != nil || bundle.Dataset != "synthetic-toncenter-gift-discovery-v1" || strings.Contains(string(data), "PRIVATE_SECRET") || strings.Contains(string(data), "synthetic_discovery_key") || strings.Contains(fmt.Sprintf("%#v", client), "synthetic_discovery_key") {
		t.Fatal("invalid discovery bundle or private output")
	}
}

func TestDiscoveryClientSkipsCallsWhenEvidenceUnavailable(t *testing.T) {
	for name, body := range map[string]string{
		"no Telegram NFT":        "",
		"no indexed item":        `{"nft_items":[]}`,
		"missing initialization": fmt.Sprintf(`{"nft_items":[{"address":%q,"collection_address":%q}]}`, nftAddress(), discoveryCollectionAddress()),
		"uninitialized":          strings.Replace(rawDiscoveryItem(), `"init":true`, `"init":false`, 1),
		"no parent":              strings.Replace(rawDiscoveryItem(), `"collection_address":"`+discoveryCollectionAddress()+`"`, `"collection_address":null`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			ref := sampleDiscoveryReference(t)
			if name == "no Telegram NFT" {
				ref.NFTAddress = nil
			}
			client, _ := NewClient("synthetic_discovery_key_for_tests_only")
			requests := 0
			client.http.Transport = transportFunc(func(request *http.Request) (*http.Response, error) {
				requests++
				if request.URL.Path != "/api/v3/nft/items" {
					t.Fatal("unavailable evidence triggered another lookup")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
			})
			bundle, err := client.DiscoverGift(t.Context(), ref)
			wantCalls := 1
			if name == "no Telegram NFT" {
				wantCalls = 0
			}
			if err != nil || requests != wantCalls || len(bundle.Calls) != wantCalls || bundle.Facts.CollectionBinding != "unavailable" {
				t.Fatalf("unavailable evidence fabricated or overfetched: %v, calls=%d", err, requests)
			}
		})
	}
}

func TestDiscoveryClientStopsOnFailureAndCancellation(t *testing.T) {
	for _, stage := range []int{1, 2} {
		for _, status := range []int{302, 401, 429, 503} {
			t.Run(fmt.Sprintf("stage%d/status%d", stage, status), func(t *testing.T) {
				client, _ := NewClient("synthetic_discovery_key_for_tests_only")
				requests := 0
				client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
					requests++
					if requests < stage {
						return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(rawDiscoveryItem())), Header: make(http.Header)}, nil
					}
					return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("PRIVATE_SECRET")), Header: http.Header{"Location": {"https://metadata.invalid/PRIVATE_SECRET"}, "Retry-After": {"17"}}}, nil
				})
				_, err := client.DiscoverGift(t.Context(), sampleDiscoveryReference(t))
				var failure *APIError
				if !errors.As(err, &failure) || requests != stage || failure.HTTPStatus != status || strings.Contains(err.Error(), "PRIVATE_SECRET") {
					t.Fatal("failure retried, redirected or echoed")
				}
				if status == 429 && (failure.RetryAfterSeconds == nil || *failure.RetryAfterSeconds != 17) {
					t.Fatal("bounded Retry-After hint lost")
				}
			})
		}
	}
	for _, stage := range []int{0, 1} {
		t.Run(fmt.Sprintf("cancel after %d calls", stage), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			client, _ := NewClient("synthetic_discovery_key_for_tests_only")
			requests := 0
			client.http.Transport = transportFunc(func(request *http.Request) (*http.Response, error) {
				requests++
				cancel()
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(rawDiscoveryItem())), Header: make(http.Header)}, nil
			})
			if stage == 0 {
				cancel()
			}
			_, err := client.DiscoverGift(ctx, sampleDiscoveryReference(t))
			if !errors.Is(err, context.Canceled) || requests != stage {
				t.Fatalf("canceled discovery continued: %v, calls=%d", err, requests)
			}
		})
	}
	client, _ := NewClient("synthetic_discovery_key_for_tests_only")
	requests := 0
	client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"nft_items":[{},{}]}`)), Header: make(http.Header)}, nil
	})
	if _, err := client.DiscoverGift(t.Context(), sampleDiscoveryReference(t)); err == nil || requests != 1 {
		t.Fatal("malformed item response did not stop discovery")
	}
}

func TestDiscoveryBundleDigestAndClosedReplay(t *testing.T) {
	bundle := sampleDiscoveryBundle(t)
	snapshotData, _ := json.Marshal(bundle.Snapshot)
	digest := sha256.Sum256(snapshotData)
	if bundle.SnapshotHash != hex.EncodeToString(digest[:]) {
		t.Fatal("snapshot digest does not bind its typed projection")
	}
	data, _ := json.Marshal(bundle)
	var replay DiscoveryBundle
	if err := json.Unmarshal(data, &replay); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"private bundle field":     strings.Replace(string(data), `{"schema_version":`, `{"owner":"PRIVATE_SECRET","schema_version":`, 1),
		"private item field":       strings.Replace(string(data), `"initialized":true`, `"initialized":true,"owner_address":"PRIVATE_SECRET"`, 1),
		"private collection field": strings.Replace(string(data), `"next_item_index":`, `"content":{"message":"PRIVATE_SECRET"},"next_item_index":`, 1),
		"private facts field":      strings.Replace(string(data), `"nft_binding":`, `"bidder":"PRIVATE_SECRET","nft_binding":`, 1),
		"case alias":               strings.Replace(string(data), `"name_matches":`, `"NAME_MATCHES":`, 1),
		"duplicate":                strings.Replace(string(data), `"initialized":true`, `"initialized":true,"initialized":true`, 1),
		"changed index":            strings.Replace(string(data), maximumNFTIndex, "0", 1),
		"changed derivation":       strings.Replace(string(data), `"nft_binding":"provider_reported"`, `"nft_binding":"unavailable"`, 1),
		"changed digest":           strings.Replace(string(data), bundle.SnapshotHash, strings.Repeat("0", 64), 1),
		"missing nullable":         strings.Replace(string(data), `"name_matches":true,`, "", 1),
		"null calls":               strings.Replace(string(data), `"calls":[`, `"calls":null,"ignored":[`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if err := json.Unmarshal([]byte(bad), &replay); err == nil || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("tampered, ambiguous or private replay accepted")
			}
		})
	}
	for name, mutate := range map[string]func(*DiscoveryBundle){
		"missing call":                   func(b *DiscoveryBundle) { b.Calls = b.Calls[:1] },
		"null calls":                     func(b *DiscoveryBundle) { b.Calls = nil },
		"wrong endpoint":                 func(b *DiscoveryBundle) { b.Calls[0].Endpoint = "https://metadata.invalid/PRIVATE_SECRET" },
		"nonfinite duration":             func(b *DiscoveryBundle) { b.Calls[0].ElapsedMS = math.NaN() },
		"infinite duration":              func(b *DiscoveryBundle) { b.Calls[0].ElapsedMS = math.Inf(1) },
		"negative duration":              func(b *DiscoveryBundle) { b.Calls[0].ElapsedMS = -1 },
		"oversized duration":             func(b *DiscoveryBundle) { b.Calls[0].ElapsedMS = 30001 },
		"observation predates reference": func(b *DiscoveryBundle) { b.Calls[0].ObservedAt = b.Snapshot.Reference.ObservedAt.Add(-time.Second) },
		"reverse calls":                  func(b *DiscoveryBundle) { b.Calls[1].ObservedAt = b.Calls[0].ObservedAt.Add(-time.Second) },
	} {
		t.Run(name, func(t *testing.T) {
			bad := sampleDiscoveryBundle(t)
			mutate(&bad)
			if err := bad.Validate(); err == nil {
				t.Fatal("invalid evidence accepted")
			}
		})
	}
}

func TestDiscoveryBundleRejectsDatasetRelabelingInBothDirections(t *testing.T) {
	for _, fixture := range []struct {
		name             string
		referenceDataset string
		validDataset     string
		wrongDataset     string
	}{
		{
			name:             "synthetic reference cannot become recorded evidence",
			referenceDataset: "synthetic-telegram-gift-reference-v1",
			validDataset:     "synthetic-toncenter-gift-discovery-v1",
			wrongDataset:     "recorded-toncenter-gift-discovery-v1",
		},
		{
			name:             "recorded reference cannot become synthetic evidence",
			referenceDataset: "recorded-telegram-gift-reference-v1",
			validDataset:     "recorded-toncenter-gift-discovery-v1",
			wrongDataset:     "synthetic-toncenter-gift-discovery-v1",
		},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			base := sampleDiscoveryBundle(t)
			snapshot := base.Snapshot
			snapshot.Reference.Dataset = fixture.referenceDataset
			bundle, err := NewDiscoveryBundle(snapshot, base.Calls, fixture.validDataset)
			if err != nil {
				t.Fatal("valid dataset pair rejected:", err)
			}
			digest := bundle.SnapshotHash
			bundle.Dataset = fixture.wrongDataset
			if bundle.SnapshotHash != digest || bundle.SnapshotHash != discoveryHash(bundle.Snapshot) {
				t.Fatal("test changed snapshot evidence when mutating only the root label")
			}
			if err := bundle.Validate(); err == nil {
				t.Fatal("mismatched root/reference dataset labels accepted")
			}
			data, err := json.Marshal(bundle)
			if err != nil {
				t.Fatal(err)
			}
			var replay DiscoveryBundle
			if err := json.Unmarshal(data, &replay); err == nil {
				t.Fatal("root-only dataset mutation replayed with an unchanged snapshot digest")
			}
			if _, err := NewDiscoveryBundle(snapshot, base.Calls, fixture.wrongDataset); err == nil {
				t.Fatal("constructor accepted a mismatched root/reference dataset pair")
			}
		})
	}
}

func TestCommittedDiscoveryBundlesReplay(t *testing.T) {
	paths, _ := filepath.Glob("../../tests/fixtures/gift-discovery/*.json")
	if len(paths) == 0 {
		t.Fatal("synthetic discovery fixture required")
	}
	recorded, _ := filepath.Glob("../../tests/recorded/gift-discovery/*.json")
	for _, path := range append(paths, recorded...) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("discovery replay failed: %s", filepath.Base(path))
		}
		if strings.HasSuffix(path, "-telegram-reference.json") {
			var ref GiftReference
			if err := json.Unmarshal(data, &ref); err != nil {
				t.Fatalf("gift reference replay failed: %s", filepath.Base(path))
			}
		} else {
			var bundle DiscoveryBundle
			if err := json.Unmarshal(data, &bundle); err != nil {
				t.Fatalf("discovery replay failed: %s", filepath.Base(path))
			}
		}
	}
}

func TestCaptureNFTUsesKnownItemFilterAndPreservesEnrichment(t *testing.T) {
	const testKey = "synthetic_capture_nft_key_for_tests_only"
	client, err := NewClient(testKey)
	if err != nil {
		t.Fatal(err)
	}
	requests := 0
	client.http.Transport = transportFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		if request.Method != http.MethodGet || request.URL.Scheme != "https" || request.URL.Host != "toncenter.com" || request.Header.Get("X-API-Key") != testKey || strings.Contains(request.URL.RawQuery, testKey) {
			t.Fatal("NFT capture sent its credential or request to the wrong location")
		}
		query := request.URL.Query()
		body := ""
		switch request.URL.Path {
		case "/api/v3/nft/transfers":
			if requests != 1 || query.Get("item_address") != nftAddress() || query.Has("nft_address") || query.Get("limit") != "1" || query.Get("sort") != "desc" || len(query) != 3 {
				t.Fatal("transfer request is not bound to the known NFT and one newest row")
			}
			body = rawTransfers()
		case "/api/v3/transactions":
			if requests != 2 || query.Get("hash") != hash64() || query.Get("account") != nftAddress() || query.Get("limit") != "1" || len(query) != 3 {
				t.Fatal("transaction request is not bound to the returned NFT transfer")
			}
			body = rawTransactions()
		case "/api/v3/masterchainInfo":
			if requests != 3 || len(query) != 0 {
				t.Fatal("unexpected masterchain request")
			}
			body = rawHead()
		default:
			t.Fatal("unexpected NFT capture endpoint")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	bundle, err := client.CaptureNFT(t.Context(), nftAddress())
	if err != nil || requests != 3 {
		t.Fatalf("known NFT capture failed: %v, calls=%d", err, requests)
	}
	if err := bundle.Validate(); err != nil || bundle.Snapshot.Transfer.NFTAddress != nftAddress() || bundle.Snapshot.Transfer.LT != "18446744073709551615" || bundle.Snapshot.Transaction == nil || bundle.Snapshot.Head == nil {
		t.Fatal("known NFT capture lost exact transfer or enrichment evidence")
	}
	want := sampleBundle(t).Facts
	if bundle.Facts.MsgIndex == nil || *bundle.Facts.MsgIndex != 0 || bundle.Facts.Finality == nil || *bundle.Facts.Finality != "final" || bundle.Facts.ObservationID == nil || want.ObservationID == nil || *bundle.Facts.ObservationID != *want.ObservationID {
		t.Fatal("filtering a known NFT changed final event identity or enrichment")
	}
	data, err := json.Marshal(bundle)
	if err != nil || strings.Contains(string(data), "PRIVATE_SECRET") || strings.Contains(string(data), testKey) {
		t.Fatal("NFT capture persisted private source data or credentials")
	}
}

func TestCaptureNFTRejectsMismatchBeforeEnrichment(t *testing.T) {
	client, _ := NewClient("synthetic_capture_nft_key_for_tests_only")
	requests := 0
	client.http.Transport = transportFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		if requests != 1 || request.URL.Path != "/api/v3/nft/transfers" || request.URL.Query().Get("item_address") != nftAddress() {
			t.Fatal("mismatched provider NFT triggered enrichment")
		}
		body := strings.Replace(rawTransfers(), "0:"+strings.Repeat("A", 64), "0:"+strings.Repeat("c", 64), 1)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	if _, err := client.CaptureNFT(t.Context(), nftAddress()); err == nil || requests != 1 || strings.Contains(err.Error(), "PRIVATE_SECRET") {
		t.Fatal("mismatched provider NFT accepted or source data echoed")
	}
}

func TestCaptureNFTRejectsInvalidAddressWithoutRequests(t *testing.T) {
	for _, value := range []string{"", "PRIVATE_SECRET", "https://wrong-provider.invalid/PRIVATE_SECRET", "0:" + strings.Repeat("a", 63), "-129:" + strings.Repeat("a", 64), "00:" + strings.Repeat("a", 64)} {
		t.Run(fmt.Sprintf("address length %d", len(value)), func(t *testing.T) {
			client, _ := NewClient("synthetic_capture_nft_key_for_tests_only")
			requests := 0
			client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
				requests++
				t.Fatal("invalid NFT address triggered a provider request")
				return nil, ErrInvalid
			})
			if _, err := client.CaptureNFT(t.Context(), value); err == nil || requests != 0 || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("invalid NFT address accepted or echoed")
			}
		})
	}
}
