package toncenter

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const membershipTestKey = "synthetic_membership_key_for_tests_only"

// Reuse the independent address-decoder test's BOC encoder; no live bytes.
func membershipAddressBOC(t *testing.T, raw string) string {
	t.Helper()
	parts := strings.Split(raw, ":")
	if len(parts) != 2 {
		t.Fatal("invalid synthetic address")
	}
	wc, err := strconv.ParseInt(parts[0], 10, 8)
	if err != nil {
		t.Fatal("invalid synthetic workchain")
	}
	decoded, err := hex.DecodeString(parts[1])
	if err != nil || len(decoded) != 32 {
		t.Fatal("invalid synthetic account bits")
	}
	var account [32]byte
	copy(account[:], decoded)
	cell := membershipAddressCellForTest(int8(wc), account)
	return base64.StdEncoding.EncodeToString(membershipBOCForTest(cell, false, false, 1, 1))
}

func membershipGetterEnvelope(code int32, stack any) string {
	data, _ := json.Marshal(map[string]any{
		"ok": true,
		"result": map[string]any{"exit_code": code, "gas_used": 17, "stack": stack,
			"block_id":            map[string]any{"workchain": 0, "seqno": 999, "PRIVATE_SECRET": true},
			"last_transaction_id": map[string]any{"lt": "PRIVATE_SECRET", "hash": "PRIVATE_SECRET"}},
	})
	return string(data)
}

func membershipItemResponse(t *testing.T, initialized, index, parent, tag string) string {
	t.Helper()
	return membershipGetterEnvelope(0, []any{
		[]any{"num", initialized}, []any{"num", index},
		[]any{tag, map[string]any{"bytes": membershipAddressBOC(t, parent), "object": map[string]any{"PRIVATE_SECRET": true}}},
		[]any{"cell", map[string]any{"bytes": "PRIVATE_SECRET_OWNER_CELL", "object": map[string]any{"owner": "PRIVATE_SECRET"}}},
		[]any{"cell", map[string]any{"bytes": "PRIVATE_SECRET_CONTENT_CELL", "object": map[string]any{"message": "PRIVATE_SECRET"}}},
	})
}

func membershipCollectionResponse(t *testing.T, nft, tag string) string {
	t.Helper()
	return membershipGetterEnvelope(0, []any{
		[]any{tag, map[string]any{"bytes": membershipAddressBOC(t, nft), "object": map[string]any{"PRIVATE_SECRET": true}}},
	})
}

func membershipTestClient(t *testing.T) *Client {
	t.Helper()
	client, err := NewClient(membershipTestKey)
	if err != nil {
		t.Fatal("synthetic client unavailable")
	}
	client.now = func() time.Time { return time.Unix(observedUnix+200, 0).UTC() }
	return client
}

func membershipHTTPResponse(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}

func sampleMembershipBundle(t *testing.T) MembershipBundle {
	t.Helper()
	head, err := DecodeHead([]byte(rawHead()))
	if err != nil {
		t.Fatal("synthetic head unavailable")
	}
	when := time.Unix(observedUnix+200, 0).UTC()
	value, err := newMembershipBundle(MembershipSnapshot{
		Discovery: sampleDiscoveryBundle(t), Head: head,
		Item:       &GetterItem{0, pointer(true), pointer(maximumNFTIndex), pointer(discoveryCollectionAddress())},
		Collection: &GetterCollection{0, pointer(nftAddress())},
		Calls:      []Call{{membershipHeadEndpoint, when, 0}, {getterEndpoint, when, 0}, {getterEndpoint, when, 0}},
	})
	if err != nil {
		t.Fatalf("synthetic membership unavailable: %v", err)
	}
	return value
}

func TestMembershipFixedReadRoutesPinBothGettersAndPreserveExactUint256(t *testing.T) {
	for _, tag := range []string{"cell", "slice"} {
		t.Run(tag, func(t *testing.T) {
			client := membershipTestClient(t)
			requests := 0
			client.http.Transport = transportFunc(func(request *http.Request) (*http.Response, error) {
				requests++
				if request.URL.Scheme != "https" || request.URL.Host != "toncenter.com" || request.URL.User != nil || request.URL.RawQuery != "" ||
					request.Header.Get("X-API-Key") != membershipTestKey || request.Header.Get("Accept") != "application/json" {
					t.Fatal("credential or target routing changed")
				}
				if requests == 1 {
					if request.Method != http.MethodGet || request.URL.Path != membershipHeadEndpoint || request.Body != nil {
						t.Fatal("head request was not the fixed read route")
					}
					return membershipHTTPResponse(200, rawHead()), nil
				}
				if requests > 3 || request.Method != http.MethodPost || request.URL.Path != getterEndpoint || request.Header.Get("Content-Type") != "application/json" {
					t.Fatal("unexpected or non-getter POST")
				}
				data, err := io.ReadAll(request.Body)
				if err != nil || strings.Contains(string(data), membershipTestKey) {
					t.Fatal("invalid getter body or credential in payload")
				}
				var payload struct {
					Address string      `json:"address"`
					Method  string      `json:"method"`
					Stack   [][2]string `json:"stack"`
					Seqno   uint32      `json:"seqno"`
				}
				var fields map[string]json.RawMessage
				if json.Unmarshal(data, &payload) != nil || json.Unmarshal(data, &fields) != nil || len(fields) != 4 || payload.Seqno != 51 || payload.Stack == nil {
					t.Fatal("getter payload lost exact types or shared masterchain height")
				}
				if requests == 2 {
					if payload.Address != nftAddress() || payload.Method != itemGetter || len(payload.Stack) != 0 {
						t.Fatal("item getter target or arguments changed")
					}
					return membershipHTTPResponse(200, membershipItemResponse(t, "-0x1", "0x"+strings.Repeat("f", 64), discoveryCollectionAddress(), tag)), nil
				}
				if payload.Address != discoveryCollectionAddress() || payload.Method != collectionGetter || len(payload.Stack) != 1 || payload.Stack[0] != [2]string{"num", maximumNFTIndex} {
					t.Fatal("collection getter index was rounded, guessed or coerced to a number")
				}
				return membershipHTTPResponse(200, membershipCollectionResponse(t, nftAddress(), tag)), nil
			})
			bundle, err := client.VerifyMembership(t.Context(), sampleDiscoveryBundle(t))
			if err != nil || requests != 3 || bundle.Facts != (MembershipFacts{"matched", "provider_getters_agree"}) || bundle.Snapshot.Item.Index == nil || *bundle.Snapshot.Item.Index != maximumNFTIndex {
				t.Fatalf("exact getter membership unavailable: %v, calls=%d", err, requests)
			}
			data, err := json.Marshal(bundle)
			if err != nil {
				t.Fatal("public membership serialization failed")
			}
			for _, private := range []string{"PRIVATE_SECRET", membershipTestKey, "owner", "content", "block_id", "last_transaction_id", "stack", "bytes"} {
				if strings.Contains(string(data), private) {
					t.Fatalf("discarded getter field escaped: %s", private)
				}
			}
		})
	}
}

func TestMembershipUnavailableIndexedAnchorMakesNoRequests(t *testing.T) {
	for _, variant := range []string{"no Telegram address", "no indexed index"} {
		t.Run(variant, func(t *testing.T) {
			discovery := sampleDiscoveryBundle(t)
			if variant == "no Telegram address" {
				discovery.Snapshot.Reference.NFTAddress = nil
				discovery.Snapshot.Item, discovery.Snapshot.Collection = nil, nil
				discovery.Calls = []Call{}
			} else {
				discovery.Snapshot.Item.Index = nil
			}
			var err error
			discovery, err = NewDiscoveryBundle(discovery.Snapshot, discovery.Calls, discovery.Dataset)
			if err != nil {
				t.Fatal("synthetic missing anchor invalid")
			}
			client := membershipTestClient(t)
			client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("missing indexed evidence initiated provider access")
				return nil, errors.New("unexpected request")
			})
			bundle, err := client.VerifyMembership(t.Context(), discovery)
			if err != nil || bundle.Facts != (MembershipFacts{"unavailable", "indexed_anchor_unavailable"}) || len(bundle.Snapshot.Calls) != 0 || bundle.Snapshot.Head != nil || bundle.Snapshot.Item != nil || bundle.Snapshot.Collection != nil {
				t.Fatal("missing indexed anchor became getter verification")
			}
		})
	}
}

func TestMembershipItemFailureAndMismatchStopBeforeCollectionGetter(t *testing.T) {
	for _, test := range []struct {
		name, body, status, reason string
	}{
		{"VM failure", membershipGetterEnvelope(11, []any{"PRIVATE_SECRET"}), "unavailable", "item_getter_failed"},
		{"not initialized", membershipItemResponse(t, "0x0", maximumNFTIndex, discoveryCollectionAddress(), "cell"), "unavailable", "item_not_initialized"},
		{"index mismatch", membershipItemResponse(t, "-1", "9007199254740993", discoveryCollectionAddress(), "slice"), "mismatch", "item_index_mismatch"},
		{"parent mismatch", membershipItemResponse(t, "-1", maximumNFTIndex, "0:"+strings.Repeat("c", 64), "cell"), "mismatch", "item_parent_mismatch"},
	} {
		t.Run(test.name, func(t *testing.T) {
			client := membershipTestClient(t)
			requests := 0
			client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
				requests++
				if requests == 1 {
					return membershipHTTPResponse(200, rawHead()), nil
				}
				if requests != 2 {
					t.Fatal("item mismatch/failure continued to collection getter")
				}
				return membershipHTTPResponse(200, test.body), nil
			})
			bundle, err := client.VerifyMembership(t.Context(), sampleDiscoveryBundle(t))
			if err != nil || requests != 2 || bundle.Facts != (MembershipFacts{test.status, test.reason}) || bundle.Snapshot.Collection != nil {
				t.Fatalf("wrong item gate result: %v, calls=%d", err, requests)
			}
			if test.name == "VM failure" && (bundle.Snapshot.Item.Initialized != nil || bundle.Snapshot.Item.Index != nil || bundle.Snapshot.Item.CollectionAddress != nil) {
				t.Fatal("failed VM result retained invalid stack facts")
			}
		})
	}
}

func TestMembershipCollectionMismatchAndVMFailureRemainExplicit(t *testing.T) {
	for _, test := range []struct{ body, status, reason string }{
		{membershipCollectionResponse(t, "0:"+strings.Repeat("c", 64), "cell"), "mismatch", "collection_address_mismatch"},
		{membershipGetterEnvelope(13, []any{"PRIVATE_SECRET"}), "unavailable", "collection_getter_failed"},
	} {
		t.Run(test.reason, func(t *testing.T) {
			client := membershipTestClient(t)
			requests := 0
			client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
				requests++
				switch requests {
				case 1:
					return membershipHTTPResponse(200, rawHead()), nil
				case 2:
					return membershipHTTPResponse(200, membershipItemResponse(t, "-1", maximumNFTIndex, discoveryCollectionAddress(), "slice")), nil
				case 3:
					return membershipHTTPResponse(200, test.body), nil
				default:
					t.Fatal("unexpected retry")
					return nil, errors.New("unexpected request")
				}
			})
			bundle, err := client.VerifyMembership(t.Context(), sampleDiscoveryBundle(t))
			if err != nil || requests != 3 || bundle.Facts != (MembershipFacts{test.status, test.reason}) {
				t.Fatalf("wrong collection gate result: %v", err)
			}
		})
	}
}

func TestMembershipMalformedAndAmbiguousGetterStacksFailClosed(t *testing.T) {
	goodItem := membershipItemResponse(t, "-1", maximumNFTIndex, discoveryCollectionAddress(), "cell")
	for name, body := range map[string]string{
		"duplicate envelope": strings.Replace(goodItem, `"ok":true`, `"ok":true,"ok":true`, 1),
		"case alias":         strings.Replace(goodItem, `"exit_code":0`, `"EXIT_CODE":0`, 1),
		"failed envelope":    strings.Replace(goodItem, `"ok":true`, `"ok":false`, 1),
		"missing exit code":  strings.Replace(goodItem, `"exit_code":0,`, "", 1),
		"empty stack":        membershipGetterEnvelope(0, []any{}),
		"null stack":         membershipGetterEnvelope(0, nil),
		"negative index":     membershipItemResponse(t, "-1", "-1", discoveryCollectionAddress(), "cell"),
		"index overflow":     membershipItemResponse(t, "-1", "0x1"+strings.Repeat("0", 64), discoveryCollectionAddress(), "cell"),
		"leading zero":       membershipItemResponse(t, "-1", "0x01", discoveryCollectionAddress(), "cell"),
		"numeric coercion":   strings.Replace(goodItem, `"num","`+maximumNFTIndex+`"`, `"num",123`, 1),
		"unsupported tag":    membershipItemResponse(t, "-1", maximumNFTIndex, discoveryCollectionAddress(), "builder"),
	} {
		t.Run("item "+name, func(t *testing.T) {
			if _, err := decodeItemGetter([]byte(body)); err == nil || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("malformed getter accepted or private parser data echoed")
			}
		})
	}
	for name, body := range map[string]string{
		"missing address": membershipGetterEnvelope(0, []any{}),
		"extra address": membershipGetterEnvelope(0, []any{
			[]any{"cell", map[string]any{"bytes": membershipAddressBOC(t, nftAddress())}},
			[]any{"cell", map[string]any{"bytes": membershipAddressBOC(t, nftAddress())}},
		}),
		"invalid BOC": membershipGetterEnvelope(0, []any{[]any{"cell", map[string]any{"bytes": "PRIVATE_SECRET"}}}),
		"numeric tag": membershipGetterEnvelope(0, []any{[]any{"num", "0x1"}}),
	} {
		t.Run("collection "+name, func(t *testing.T) {
			if _, err := decodeCollectionGetter([]byte(body)); err == nil || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("malformed collection getter accepted or echoed")
			}
		})
	}
}

func TestMembershipRateLimitsAndCancellationDoNotRetryOrContinue(t *testing.T) {
	for stage := 1; stage <= 3; stage++ {
		t.Run(fmt.Sprintf("429 at %d", stage), func(t *testing.T) {
			client := membershipTestClient(t)
			requests := 0
			client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
				requests++
				if requests == stage {
					response := membershipHTTPResponse(429, "PRIVATE_SECRET_ERROR_BODY")
					response.Header.Set("Retry-After", "17")
					return response, nil
				}
				if requests == 1 {
					return membershipHTTPResponse(200, rawHead()), nil
				}
				return membershipHTTPResponse(200, membershipItemResponse(t, "-1", maximumNFTIndex, discoveryCollectionAddress(), "cell")), nil
			})
			_, err := client.VerifyMembership(t.Context(), sampleDiscoveryBundle(t))
			var failure *APIError
			if !errors.As(err, &failure) || requests != stage || failure.Code != "RATE_LIMITED" || failure.RetryAfterSeconds == nil || *failure.RetryAfterSeconds != 17 || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("rate limit lost cooldown, retried or leaked response")
			}
		})
		t.Run(fmt.Sprintf("cancel at %d", stage), func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			client := membershipTestClient(t)
			requests := 0
			client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
				requests++
				body := rawHead()
				if requests > 1 {
					body = membershipItemResponse(t, "-1", maximumNFTIndex, discoveryCollectionAddress(), "slice")
				}
				if requests == stage {
					cancel()
				}
				return membershipHTTPResponse(200, body), nil
			})
			_, err := client.VerifyMembership(ctx, sampleDiscoveryBundle(t))
			if !errors.Is(err, context.Canceled) || requests != stage {
				t.Fatal("canceled membership continued provider reads")
			}
		})
	}
	client := membershipTestClient(t)
	client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("pre-canceled context made a request")
		return nil, context.Canceled
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.VerifyMembership(ctx, sampleDiscoveryBundle(t)); !errors.Is(err, context.Canceled) {
		t.Fatal("pre-canceled context did not retain cancellation")
	}
}

func TestMembershipReplayEnforcesClosedFactsDigestAndDatasetProvenance(t *testing.T) {
	bundle := sampleMembershipBundle(t)
	data, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal("membership serialization unavailable")
	}
	var replay MembershipBundle
	if err := json.Unmarshal(data, &replay); err != nil || replay.Facts != bundle.Facts || replay.SnapshotHash != bundle.SnapshotHash {
		t.Fatalf("membership replay unavailable: %v", err)
	}
	for name, mutate := range map[string]func(map[string]any){
		"root private":     func(v map[string]any) { v["owner_address"] = "PRIVATE_SECRET" },
		"version":          func(v map[string]any) { v["schema_version"] = 2 },
		"dataset upgrade":  func(v map[string]any) { v["dataset"] = "recorded-toncenter-gift-membership-v1" },
		"privacy":          func(v map[string]any) { v["privacy"] = "raw-stack-v1" },
		"digest":           func(v map[string]any) { v["snapshot_sha256"] = strings.Repeat("0", 64) },
		"fabricated proof": func(v map[string]any) { v["facts"].(map[string]any)["status"] = "proof_verified" },
		"item owner": func(v map[string]any) {
			v["snapshot"].(map[string]any)["item"].(map[string]any)["owner_address"] = "PRIVATE_SECRET"
		},
		"raw stack": func(v map[string]any) {
			v["snapshot"].(map[string]any)["collection"].(map[string]any)["stack"] = "PRIVATE_SECRET"
		},
		"missing nullable": func(v map[string]any) {
			delete(v["snapshot"].(map[string]any)["item"].(map[string]any), "initialized")
		},
		"changed index": func(v map[string]any) {
			v["snapshot"].(map[string]any)["item"].(map[string]any)["index"] = "1"
		},
	} {
		t.Run(name, func(t *testing.T) {
			var value map[string]any
			if json.Unmarshal(data, &value) != nil {
				t.Fatal("test membership invalid")
			}
			mutate(value)
			bad, _ := json.Marshal(value)
			if err := json.Unmarshal(bad, &replay); err == nil || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("tampered/private membership accepted or echoed")
			}
		})
	}
	for _, bad := range []string{
		strings.Replace(string(data), `"facts":`, `"facts":{"status":"matched","reason":"provider_getters_agree"},"facts":`, 1),
		strings.Replace(string(data), `"initialized":`, `"INITIALIZED":`, 1),
	} {
		if json.Unmarshal([]byte(bad), &replay) == nil {
			t.Fatal("duplicate or case-aliased membership fields accepted")
		}
	}
}

func TestMembershipGetterNumbersRemainExactAndRejectNoncanonicalInput(t *testing.T) {
	for _, text := range []string{"0", "0x0", "9007199254740993", maximumNFTIndex, "0x" + strings.Repeat("f", 64), "-1", "-0x1"} {
		raw, _ := json.Marshal([]any{"num", text})
		number, err := getterNumber(raw)
		if err != nil || number == nil {
			t.Fatalf("exact getter number rejected: %s", text)
		}
		if text == maximumNFTIndex && number.Cmp(new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))) != 0 {
			t.Fatal("uint256 maximum was rounded")
		}
	}
	for _, invalid := range []any{123, true, "", "+1", "01", "0x01", "-0", "-0x0", "1e3", "0X1", "0x1" + strings.Repeat("0", 64)} {
		raw, _ := json.Marshal([]any{"num", invalid})
		if _, err := getterNumber(raw); err == nil {
			t.Fatalf("noncanonical getter integer accepted: %v", invalid)
		}
	}
}

func TestMembershipRecordedChillFlameGetterEvidenceReplaysOffline(t *testing.T) {
	path := filepath.Join("..", "..", "tests", "recorded", "gift-membership", "2026-12-04-ChillFlame-337.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal("recorded membership fixture unavailable")
	}
	var bundle MembershipBundle
	if err := json.Unmarshal(data, &bundle); err != nil {
		t.Fatalf("recorded membership does not replay: %v", err)
	}
	if bundle.Dataset != "recorded-toncenter-gift-membership-v1" || bundle.Facts != (MembershipFacts{"matched", "provider_getters_agree"}) ||
		bundle.Snapshot.Discovery.Snapshot.Reference.Slug != "ChillFlame-337" || bundle.Snapshot.Head == nil || bundle.Snapshot.Head.Seqno != 109537395 || len(bundle.Snapshot.Calls) != 3 ||
		bundle.Snapshot.Item.ExitCode != 0 || bundle.Snapshot.Collection.ExitCode != 0 {
		t.Fatal("recorded fixture lost its observed gift, requested height or getter agreement")
	}
	if bundle.Snapshot.Item.CollectionAddress == nil || *bundle.Snapshot.Item.CollectionAddress != bundle.Snapshot.Discovery.Snapshot.Collection.Address ||
		bundle.Snapshot.Collection.NFTAddress == nil || *bundle.Snapshot.Collection.NFTAddress != *bundle.Snapshot.Discovery.Snapshot.Reference.NFTAddress {
		t.Fatal("recorded item/collection getters no longer bind the observed asset")
	}
	changed := strings.Replace(string(data), `"recorded-toncenter-gift-membership-v1"`, `"synthetic-toncenter-gift-membership-v1"`, 1)
	if changed == string(data) || json.Unmarshal([]byte(changed), &bundle) == nil {
		t.Fatal("recorded evidence accepted a root-only synthetic label")
	}
}
