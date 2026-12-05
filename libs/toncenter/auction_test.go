package toncenter

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

func auctionBinding() AuctionBinding {
	return AuctionBinding{"0:" + strings.Repeat("e", 64), nftAddress()}
}

func auctionWire() string {
	return `{"nft_sales":[{"address":"` + auctionBinding().ContractAddress + `","nft_address":"` + nftAddress() + `","type":"getgems_auction","code_hash":"` + strings.Repeat("C", 64) + `","data_hash":null,"created_at":0,"last_transaction_lt":"18446744073709551615","nft_owner_address":"PRIVATE_SECRET","nft_item":{"real_owner":"PRIVATE_SECRET","content":{"uri":"PRIVATE_SECRET_URL"}},"details":{"end_flag":false,"end_time":1,"last_bid":"9007199254740993","min_bid":"0","max_bid":"99999999999999999999999999999999999999","last_bid_at":0,"is_canceled":false,"last_member":{"PRIVATE_SECRET":true},"bidder_address":"PRIVATE_SECRET","mp_fee_address":"PRIVATE_SECRET","royalty_fee_address":"PRIVATE_SECRET","mp_fee_factor":"not_selected","min_step":"not_selected"}}],"address_book":{"PRIVATE_SECRET":{}},"metadata":{"PRIVATE_SECRET":{}}}`
}

func auctionFixture(t testing.TB, name string) AuctionBundle {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../tests/fixtures/toncenter-auctions", name+".json"))
	var bundle AuctionBundle
	if err != nil || json.Unmarshal(data, &bundle) != nil {
		t.Fatal("invalid synthetic indexed-auction fixture", name)
	}
	return bundle
}

func TestIndexedAuctionDropsIdentitiesAndPreservesSourcePrecision(t *testing.T) {
	a, err := DecodeIndexedAuction([]byte(auctionWire()), auctionBinding())
	if err != nil || a == nil || a.CodeHash == nil || *a.CodeHash != strings.Repeat("c", 64) || a.LastBid == nil || *a.LastBid != "9007199254740993" || a.MaxBid == nil || *a.MaxBid != strings.Repeat("9", 38) || a.LastTransactionLT == nil || *a.LastTransactionLT != "18446744073709551615" {
		t.Fatal("exact public contract facts were lost", err)
	}
	data, _ := json.Marshal(a)
	for _, forbidden := range []string{"PRIVATE_SECRET", "last_member", "owner", "bidder", "fee", "min_step", "metadata", "uri", "currency", "winner", "finality"} {
		if strings.Contains(string(data), forbidden) {
			t.Fatal("private or unverified auction detail was retained")
		}
	}
	if a.CreatedAtUnix == nil || *a.CreatedAtUnix != 0 || a.LastBidAtUnix == nil || *a.LastBidAtUnix != 0 || a.EndFlag == nil || *a.EndFlag || a.IsCanceled == nil || *a.IsCanceled {
		t.Fatal("observed zero/false became unknown")
	}
}

func TestAuctionNullableEmptyAndDeadlineFactsDoNotInferOutcomes(t *testing.T) {
	for _, name := range []string{"not_ended", "ended", "canceled", "zero_bid", "unknown", "empty"} {
		b := auctionFixture(t, name)
		data, _ := json.Marshal(b)
		var replay AuctionBundle
		if json.Unmarshal(data, &replay) != nil {
			t.Fatal("synthetic auction cannot replay")
		}
		for _, forbidden := range []string{"sale.completed", "auction.finished", "winner", "bid_count", "freshness", "finality", "event_id"} {
			if strings.Contains(string(data), forbidden) {
				t.Fatal("unverified lifecycle facts were inferred")
			}
		}
		if name == "not_ended" && b.Facts.EndState != "not_ended" || name == "unknown" && b.Facts.EndState != "unavailable" || name == "canceled" && b.Facts.EndState != "ended_outcome_unavailable" || name == "empty" && b.Facts.IndexedRecord {
			t.Fatal("deadline, missing data or cancel flag became a lifecycle event")
		}
	}
	for _, details := range []string{`null`, `{}`, `{"end_flag":null,"last_bid":null}`} {
		wire := `{"nft_sales":[{"address":"` + auctionBinding().ContractAddress + `","nft_address":"` + nftAddress() + `","type":"getgems_auction","details":` + details + `}]}`
		a, err := DecodeIndexedAuction([]byte(wire), auctionBinding())
		if err != nil || a == nil || a.EndFlag != nil || a.LastBid != nil || a.IsCanceled != nil {
			t.Fatal("missing source facts were fabricated")
		}
	}
	// Future deadlines are retained; neither a past deadline nor raw cancel flag
	// overrides end_flag. Contradictory flags remain provider facts, not events.
	b := auctionFixture(t, "not_ended")
	future, canceled := uint32(4294967295), true
	b.Snapshot.Auction.EndTimeUnix, b.Snapshot.Auction.IsCanceled = &future, &canceled
	b.SnapshotHash = auctionSnapshotHash(b.Snapshot)
	if b.Validate() != nil || b.Facts.EndState != "not_ended" {
		t.Fatal("provider flags or deadline were promoted into a derived outcome")
	}
}

func TestIndexedAuctionRejectsBadBindingsKindsAndSourceTypes(t *testing.T) {
	for _, pair := range [][2]string{
		{auctionBinding().ContractAddress, "0:" + strings.Repeat("b", 64)},
		{`"nft_address":"` + nftAddress() + `"`, `"nft_address":"0:` + strings.Repeat("b", 64) + `"`},
		{`"type":"getgems_auction"`, `"type":"getgems_sale"`},
		{`"type":"getgems_auction"`, `"type":"telemint"`},
		{`"last_bid":"9007199254740993"`, `"last_bid":9007199254740993`},
		{`"min_bid":"0"`, `"min_bid":"-1"`},
		{`"min_bid":"0"`, `"min_bid":"01"`},
		{`"max_bid":"` + strings.Repeat("9", 38) + `"`, `"max_bid":"` + strings.Repeat("9", 39) + `"`},
		{`"last_bid":"9007199254740993"`, `"last_bid":"1.1"`},
		{`"last_transaction_lt":"18446744073709551615"`, `"last_transaction_lt":"18446744073709551616"`},
		{`"end_flag":false`, `"End_Flag":false`},
		{`"end_flag":false`, `"end_flag":false,"end_flag":true`},
		{`"is_canceled":false`, `"is_canceled":0`},
		{`"end_time":1`, `"end_time":-1`},
		{`"last_bid_at":0`, `"last_bid_at":4294967296`},
		{`"details":`, `"Details":`},
		{`"code_hash":"` + strings.Repeat("C", 64) + `"`, `"code_hash":"bad"`},
		{`"data_hash":null`, `"data_hash":"bad"`},
	} {
		if _, err := DecodeIndexedAuction([]byte(strings.Replace(auctionWire(), pair[0], pair[1], 1)), auctionBinding()); err != ErrInvalid {
			t.Fatalf("invalid auction source fact accepted: %s", pair[0])
		}
	}
	for _, wire := range []string{`{}`, `{"nft_sales":null}`, `{"nft_sales":[null]}`, `{"nft_sales":[{},{}]}`, auctionWire() + `{}`, strings.Repeat(" ", sources.MaxObservationBytes+1)} {
		if _, err := DecodeIndexedAuction([]byte(wire), auctionBinding()); err != ErrInvalid {
			t.Fatal("unbounded or ambiguous response accepted")
		}
	}
}

type auctionCancelReader struct {
	reader io.Reader
	cancel context.CancelFunc
}

func (r auctionCancelReader) Read(p []byte) (int, error) {
	r.cancel()
	return r.reader.Read(p)
}

func TestAuctionCaptureIsOneBoundReadWithSafeFailures(t *testing.T) {
	client, _ := NewClient("synthetic_key_for_tests_only")
	client.now = func() time.Time { return time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC) }
	for _, scenario := range []string{"success", "empty", "decode", "redirect", "rate", "unauthorized", "provider", "cancel_read"} {
		requests := 0
		ctx, cancel := context.WithCancel(t.Context())
		client.http.Transport = transportFunc(func(request *http.Request) (*http.Response, error) {
			requests++
			if request.Method != "GET" || request.URL.Scheme != "https" || request.URL.Host != "toncenter.com" || request.URL.Path != saleEndpoint || request.URL.Query().Encode() != "address=0%3A"+strings.Repeat("e", 64) || request.Header.Get("X-API-Key") != "synthetic_key_for_tests_only" {
				t.Fatal("auction request lost fixed-provider or binding constraints")
			}
			wire, status := auctionWire(), 200
			switch scenario {
			case "empty":
				wire = `{"nft_sales":[]}`
			case "decode":
				wire = `{"nft_sales":[{"last_member":"PRIVATE_SECRET"}]}`
			case "redirect":
				status = 302
			case "rate":
				status = 429
			case "unauthorized":
				status = 401
			case "provider":
				status = 503
			}
			var reader io.Reader = strings.NewReader(wire)
			if scenario == "cancel_read" {
				reader = auctionCancelReader{reader, cancel}
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(reader), Header: http.Header{"Retry-After": {"12"}}}, nil
		})
		bundle, err := client.CaptureAuction(ctx, auctionBinding())
		cancel()
		if requests != 1 {
			t.Fatal("auction request retried")
		}
		switch scenario {
		case "success":
			if err != nil || bundle.Facts.EndState != "not_ended" || bundle.Dataset != "recorded-toncenter-auction-v1" {
				t.Fatal("bounded source read failed", err)
			}
		case "empty":
			if err != nil || bundle.Snapshot.Auction != nil || bundle.Facts.IndexedRecord {
				t.Fatal("empty response fabricated an auction")
			}
		case "cancel_read":
			if !errors.Is(err, context.Canceled) || bundle.SchemaVersion != 0 {
				t.Fatal("cancelled read produced a bundle")
			}
		default:
			var failure *APIError
			if !errors.As(err, &failure) || strings.Contains(err.Error(), "PRIVATE_SECRET") || bundle.SchemaVersion != 0 {
				t.Fatal("source failure exposed data or a successful bundle")
			}
			if scenario == "decode" && failure.Code != "AUCTION_DECODE_UNAVAILABLE" || scenario == "rate" && (failure.HTTPStatus != 429 || failure.RetryAfterSeconds == nil || *failure.RetryAfterSeconds != 12) {
				t.Fatal("source failure misclassified")
			}
		}
	}
	client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid/cancelled auction reached provider")
		return nil, ErrInvalid
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.CaptureAuction(ctx, auctionBinding()); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled context ignored")
	}
	if _, err := client.CaptureAuction(t.Context(), AuctionBinding{nftAddress(), nftAddress()}); err != ErrInvalid {
		t.Fatal("unbound auction accepted")
	}
}

func TestAuctionBundleRejectsPrivateFieldsAndRehashedTampering(t *testing.T) {
	base, _ := json.Marshal(auctionFixture(t, "not_ended"))
	for _, scenario := range []string{"private", "nested", "missing", "alias", "hash", "binding", "last_bid_future", "created_future", "facts", "deadline_outcome", "numeric", "dataset", "endpoint", "duplicate", "time"} {
		var wire map[string]any
		_ = json.Unmarshal(base, &wire)
		snapshot := wire["snapshot"].(map[string]any)
		a := snapshot["auction"].(map[string]any)
		switch scenario {
		case "private":
			wire["last_member"] = "PRIVATE_SECRET"
		case "nested":
			a["bidder_address"] = "PRIVATE_SECRET"
		case "missing":
			delete(a, "is_canceled")
		case "alias":
			a["End_Flag"] = a["end_flag"]
			delete(a, "end_flag")
		case "hash":
			wire["snapshot_sha256"] = strings.Repeat("0", 64)
		case "binding":
			a["binding"].(map[string]any)["nft_address"] = "0:" + strings.Repeat("b", 64)
		case "last_bid_future":
			a["last_bid_at_unix"] = uint32(4294967295)
		case "created_future":
			a["created_at_unix"] = uint32(4294967295)
		case "facts":
			wire["facts"].(map[string]any)["end_state"] = "sold"
		case "deadline_outcome":
			wire["facts"].(map[string]any)["end_state"] = "ended_outcome_unavailable"
		case "numeric":
			a["last_bid"] = 9007199254740993
		case "dataset":
			wire["dataset"] = "synthetic-toncenter-sale-v1"
		case "endpoint":
			wire["call"].(map[string]any)["endpoint"] = "/api/v3/nft/items"
		case "time":
			wire["call"].(map[string]any)["elapsed_ms"] = -1
		}
		if scenario == "binding" || strings.HasSuffix(scenario, "future") {
			part, _ := json.Marshal(snapshot)
			var changed AuctionSnapshot
			if json.Unmarshal(part, &changed) != nil {
				t.Fatal("semantic tampering setup failed")
			}
			wire["snapshot_sha256"] = auctionSnapshotHash(changed)
		}
		data, _ := json.Marshal(wire)
		if scenario == "duplicate" {
			data = []byte(strings.Replace(string(data), `"schema_version":1`, `"schema_version":1,"schema_version":1`, 1))
		}
		var b AuctionBundle
		if json.Unmarshal(data, &b) == nil {
			t.Fatalf("accepted private or tampered bundle: %s", scenario)
		}
	}
	b := auctionFixture(t, "not_ended")
	b.Call.ElapsedMS = math.NaN()
	if b.Validate() == nil {
		t.Fatal("nonfinite timing accepted")
	}
}

func BenchmarkDecodeIndexedAuction(b *testing.B) {
	wire, binding := []byte(auctionWire()), auctionBinding()
	b.ReportAllocs()
	for b.Loop() {
		if _, err := DecodeIndexedAuction(wire, binding); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzIndexedAuctionSource(f *testing.F) {
	f.Add([]byte(auctionWire()))
	f.Add([]byte(`{"nft_sales":[]}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if a, err := DecodeIndexedAuction(data, auctionBinding()); err == nil && a != nil {
			encoded, err := json.Marshal(a)
			var replay IndexedAuction
			if err != nil || json.Unmarshal(encoded, &replay) != nil || replay.Validate() != nil {
				t.Fatal("accepted indexed auction cannot replay")
			}
		}
	})
}
