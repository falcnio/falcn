package toncenter

import (
	"context"
	"encoding/base64"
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

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/sources"
)

const observedUnix int64 = 1796083200

func pointer[T any](value T) *T { return &value }
func nftAddress() string        { return "0:" + strings.Repeat("a", 64) }
func hash64() string            { return strings.Repeat("1", 64) }

func rawTransfers() string {
	return fmt.Sprintf(`{"nft_transfers":[{"transaction_hash":%q,"transaction_lt":"18446744073709551615","nft_address":%q,"nft_collection":null,"transaction_now":%d,"transaction_aborted":false,"old_owner":"PRIVATE_SECRET","new_owner":"PRIVATE_SECRET","custom_payload":{"message":"PRIVATE_SECRET"}}],"address_book":{"PRIVATE_SECRET":{}},"metadata":{"PRIVATE_SECRET":{}}}`, base64.StdEncoding.EncodeToString(bytes32(0x11)), "0:"+strings.Repeat("A", 64), observedUnix)
}
func bytes32(value byte) []byte { return []byte(strings.Repeat(string([]byte{value}), 32)) }
func rawTransactions() string {
	return fmt.Sprintf(`{"transactions":[{"hash":%q,"lt":"18446744073709551615","account":%q,"now":%d,"mc_block_seqno":50,"emulated":false,"description":{"aborted":false,"private":"PRIVATE_SECRET"},"in_msg":{"hash":%q,"destination":%q,"source":"PRIVATE_SECRET","opcode":"0x5fcc3d14","bounced":false,"message_content":{"body":"PRIVATE_SECRET"}},"out_msgs":[{"destination":"PRIVATE_SECRET"}],"account_state_before":{"PRIVATE_SECRET":1}}]}`, hash64(), nftAddress(), observedUnix, strings.Repeat("2", 64), nftAddress())
}
func rawHead() string {
	return `{"last":{"workchain":-1,"seqno":51,"root_hash":"` + strings.Repeat("3", 64) + `","created_by":"PRIVATE_SECRET"},"first":{}}`
}

func sampleSnapshot(t *testing.T) Snapshot {
	t.Helper()
	transfers, err := DecodeTransfers([]byte(rawTransfers()))
	if err != nil || len(transfers) != 1 {
		t.Fatal(err)
	}
	tx, err := DecodeTransaction([]byte(rawTransactions()), transfers[0])
	if err != nil {
		t.Fatal(err)
	}
	head, err := DecodeHead([]byte(rawHead()))
	if err != nil {
		t.Fatal(err)
	}
	return Snapshot{transfers[0], tx, head}
}

func sampleBundle(t *testing.T) Bundle {
	t.Helper()
	when := time.Unix(observedUnix+100, 0).UTC()
	calls := []Call{{"/api/v3/nft/transfers", when, 0}, {"/api/v3/transactions", when.Add(time.Second), 0}, {"/api/v3/masterchainInfo", when.Add(2 * time.Second), 0}}
	bundle, err := NewBundle(sampleSnapshot(t), calls, "synthetic-toncenter-v1")
	if err != nil {
		t.Fatal(err)
	}
	return bundle
}

func TestPublicProjectionPreservesExactCoordinatesAndDropsPrivateData(t *testing.T) {
	withLargeOptional := strings.Replace(rawTransfers(), `{"nft_transfers":`, `{"unused_number":1e1000,"nft_transfers":`, 1)
	if _, err := DecodeTransfers([]byte(withLargeOptional)); err != nil {
		t.Fatal("unknown optional number was rounded or rejected")
	}
	snapshot := sampleSnapshot(t)
	if snapshot.Transfer.TxHash != hash64() || snapshot.Transfer.LT != "18446744073709551615" || snapshot.Transfer.NFTAddress != nftAddress() || snapshot.Transfer.CollectionAddress != nil {
		t.Fatal("lossy or fabricated source values")
	}
	data, err := json.Marshal(snapshot)
	if err != nil || strings.Contains(string(data), "PRIVATE_SECRET") || strings.Contains(string(data), "owner") || strings.Contains(string(data), "message_content") {
		t.Fatal("private fields escaped the projection")
	}
	facts, err := Enrich(snapshot)
	if err != nil || facts.MsgIndex == nil || *facts.MsgIndex != 0 || facts.Finality == nil || *facts.Finality != events.Final || facts.ObservationID == nil {
		t.Fatal("verified coordinate/finality unavailable")
	}
	transfer := sources.Transfer{Meta: sources.Meta{SchemaVersion: 1, Source: "ton", Provider: "tonapi", ObservedAt: time.Unix(observedUnix+100, 0).UTC()}, TxHash: hash64(), LT: snapshot.Transfer.LT, MsgIndex: 0, Finality: events.Final, EventTime: time.Unix(observedUnix, 0).UTC(), NFTAddress: nftAddress(), CollectionAddress: nftAddress(), FromWallet: pointer(nftAddress())}
	id, err := transfer.ObservationID()
	if err != nil || id != *facts.ObservationID {
		t.Fatal("provider failover changed native identity")
	}
	pending, err := sources.TONObservationID(hash64(), snapshot.Transfer.LT, 0, events.Pending)
	if err != nil || pending == id {
		t.Fatal("final confirmation reused pending identity")
	}
}

func TestMissingEnrichmentNeverBecomesZeroOrPending(t *testing.T) {
	for _, mutation := range []string{"transaction", "incoming", "destination", "opcode", "bounced", "aborted", "hash", "head", "inclusion", "stale_head", "emulated", "unknown_emulation"} {
		t.Run(mutation, func(t *testing.T) {
			snapshot := sampleSnapshot(t)
			switch mutation {
			case "transaction":
				snapshot.Transaction = nil
			case "incoming":
				snapshot.Transaction.Incoming = nil
			case "destination":
				snapshot.Transaction.Incoming.DestinationMatchesAccount = pointer(false)
			case "opcode":
				snapshot.Transaction.Incoming.Opcode = pointer(uint32(0))
			case "bounced":
				snapshot.Transaction.Incoming.Bounced = pointer(true)
			case "emulated":
				snapshot.Transaction.Emulated = pointer(true)
			case "unknown_emulation":
				snapshot.Transaction.Emulated = nil
			case "aborted":
				snapshot.Transfer.Aborted = nil
			case "hash":
				snapshot.Transaction.Incoming.Hash = nil
			case "head":
				snapshot.Head = nil
			case "inclusion":
				snapshot.Transaction.MCSeqno = nil
			case "stale_head":
				snapshot.Head.Seqno = 49
			}
			facts, err := Enrich(snapshot)
			if err != nil || facts.Finality != nil || facts.ObservationID != nil {
				t.Fatal("missing enrichment fabricated finality/event identity")
			}
			if mutation != "head" && mutation != "inclusion" && mutation != "stale_head" && facts.MsgIndex != nil {
				t.Fatal("unverified inbound coordinate defaulted to zero")
			}
		})
	}
}

func TestRejectAmbiguousMalformedAndMismatchedResponses(t *testing.T) {
	for name, bad := range map[string]string{
		"duplicate":    strings.Replace(rawTransfers(), `"transaction_lt":`, `"transaction_lt":"1","transaction_lt":`, 1),
		"case alias":   strings.Replace(rawTransfers(), `"transaction_hash":`, `"TRANSACTION_HASH":`, 1),
		"numeric lt":   strings.Replace(rawTransfers(), `"18446744073709551615"`, `18446744073709551615`, 1),
		"overflow":     strings.Replace(rawTransfers(), `18446744073709551615`, `18446744073709551616`, 1),
		"missing time": strings.Replace(rawTransfers(), fmt.Sprintf(`"transaction_now":%d,`, observedUnix), "", 1),
		"bad flag":     strings.Replace(rawTransfers(), `"transaction_aborted":false`, `"transaction_aborted":0`, 1),
		"invalid utf8": string([]byte{0xff}),
		"oversized":    strings.Repeat("x", sources.MaxObservationBytes+1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeTransfers([]byte(bad)); err == nil || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("invalid input accepted or echoed")
			}
		})
	}
	transfer := sampleSnapshot(t).Transfer
	for _, bad := range []string{strings.Replace(rawTransactions(), nftAddress(), "0:"+strings.Repeat("b", 64), 1), strings.Replace(rawTransactions(), `"hash":`, `"HASH":`, 1), `{"transactions":[{},{}]}`} {
		if _, err := DecodeTransaction([]byte(bad), transfer); err == nil {
			t.Fatal("mismatched transaction accepted")
		}
	}
}

func TestBundleIntegrityAndClosedReplay(t *testing.T) {
	bundle := sampleBundle(t)
	data, _ := json.Marshal(bundle)
	var restored Bundle
	if json.Unmarshal(data, &restored) != nil {
		t.Fatal("valid bundle did not replay")
	}
	for _, bad := range []string{
		strings.Replace(string(data), `"privacy":"asset-facts-only-v1"`, `"privacy":"asset-facts-only-v1","owner":"PRIVATE_SECRET"`, 1),
		strings.Replace(string(data), `"destination_matches_account":true`, `"destination_matches_account":true,"body":"PRIVATE_SECRET"`, 1),
		strings.Replace(string(data), `"finality":"final"`, `"finality":"pending"`, 1),
		strings.Replace(string(data), `"msg_index":0`, `"msg_index":null`, 1),
	} {
		if json.Unmarshal([]byte(bad), &restored) == nil {
			t.Fatal("tampered or private bundle accepted")
		}
	}
	bundle.Calls[0].ElapsedMS = math.NaN()
	if bundle.Validate() == nil {
		t.Fatal("nonfinite observation accepted")
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestClientUsesOneProviderThreeBoundedCallsAndNoPrivateOutput(t *testing.T) {
	client, _ := NewClient("synthetic_key_for_tests_only")
	requests := 0
	client.http.Transport = transportFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		if request.URL.Scheme != "https" || request.URL.Host != "toncenter.com" || request.Method != "GET" || request.Header.Get("X-API-Key") != "synthetic_key_for_tests_only" {
			t.Fatal("credential routed incorrectly")
		}
		body := ""
		switch request.URL.Path {
		case "/api/v3/nft/transfers":
			body = rawTransfers()
			if request.URL.Query().Get("limit") != "1" {
				t.Fatal("unbounded sample")
			}
		case "/api/v3/transactions":
			body = rawTransactions()
			if request.URL.Query().Get("hash") != hash64() || request.URL.Query().Get("account") != nftAddress() {
				t.Fatal("unbound transaction lookup")
			}
		case "/api/v3/masterchainInfo":
			body = rawHead()
		default:
			t.Fatal("unexpected endpoint")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})
	bundle, err := client.Capture(t.Context())
	data, _ := json.Marshal(bundle)
	if err != nil || requests != 3 || strings.Contains(string(data), "PRIVATE_SECRET") || strings.Contains(fmt.Sprint(client), "synthetic_key") {
		t.Fatal("capture failed or leaked private values")
	}
}

func TestHTTPFailuresRedirectsAndCancellationDoNotRetry(t *testing.T) {
	for _, status := range []int{302, 401, 429, 503} {
		t.Run(strconvStatus(status), func(t *testing.T) {
			client, _ := NewClient("synthetic_key_for_tests_only")
			requests := 0
			client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
				requests++
				return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("PRIVATE_SECRET")), Header: http.Header{"Location": {"https://wrong-provider.example"}, "Retry-After": {"17"}}}, nil
			})
			_, err := client.Capture(t.Context())
			var failure *APIError
			if !errors.As(err, &failure) || failure.HTTPStatus != status || requests != 1 || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("error body leaked or request retried")
			}
			if status == 429 && (failure.RetryAfterSeconds == nil || *failure.RetryAfterSeconds != 17) {
				t.Fatal("valid retry hint lost")
			}
		})
	}
	client, _ := NewClient("synthetic_key_for_tests_only")
	client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) { return nil, r.Context().Err() })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Capture(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost")
	}
}
func strconvStatus(status int) string { return fmt.Sprint(status) }

func TestCommittedBundlesReplay(t *testing.T) {
	paths, _ := filepath.Glob("../../tests/fixtures/toncenter/*.json")
	if len(paths) == 0 {
		t.Fatal("synthetic fixture required")
	}
	recorded, _ := filepath.Glob("../../tests/recorded/toncenter/*.json")
	for _, path := range append(paths, recorded...) {
		data, err := os.ReadFile(path)
		var bundle Bundle
		if err != nil || json.Unmarshal(data, &bundle) != nil {
			t.Fatalf("fixture replay failed: %s", filepath.Base(path))
		}
	}
}
