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
)

func saleBinding() SaleBinding { return SaleBinding{"0:" + strings.Repeat("b", 64), nftAddress()} }

func saleWire() string {
	return `{"nft_sales":[{"address":"` + saleBinding().ContractAddress + `","type":"getgems_sale","nft_address":"` + nftAddress() + `","code_hash":"` + strings.Repeat("C", 64) + `","data_hash":null,"created_at":0,"last_transaction_lt":"18446744073709551615","nft_owner_address":{"PRIVATE_SECRET":1},"marketplace_address":"PRIVATE_SECRET","nft_item":{"owner_address":"PRIVATE_SECRET","content":{"uri":"PRIVATE_SECRET_URL"}},"details":{"is_complete":false,"full_price":"9007199254740993","marketplace_fee_address":"PRIVATE_SECRET","royalty_address":"PRIVATE_SECRET","bidder_address":"PRIVATE_SECRET","royalty_amount":"not_selected"}}],"address_book":{"PRIVATE_SECRET":{}},"metadata":{"PRIVATE_SECRET":{}}}`
}

func saleFixture(t testing.TB, name string) SaleBundle {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../tests/fixtures/toncenter-sales", name+".json"))
	var bundle SaleBundle
	if err != nil || json.Unmarshal(data, &bundle) != nil {
		t.Fatal("invalid synthetic indexed-sale fixture", name)
	}
	return bundle
}

func TestIndexedSaleSelectionRetainsExactFactsAndNoIdentities(t *testing.T) {
	sale, err := DecodeIndexedSale([]byte(saleWire()), saleBinding())
	if err != nil || sale == nil || sale.Validate() != nil || sale.CodeHash == nil || *sale.CodeHash != strings.Repeat("c", 64) || sale.FullPrice == nil || *sale.FullPrice != "9007199254740993" || sale.LastTransactionLT == nil || *sale.LastTransactionLT != "18446744073709551615" || sale.CreatedAtUnix == nil || *sale.CreatedAtUnix != 0 {
		t.Fatal("indexed sale lost exact observed fields", err)
	}
	data, _ := json.Marshal(sale)
	for _, secret := range []string{"PRIVATE_SECRET", "owner", "bidder", "uri", "marketplace_fee", "royalty", "GRAM", "USD", "finality"} {
		if strings.Contains(string(data), secret) {
			t.Fatal("unverified/private fields entered the projection")
		}
	}
}

func TestIndexedSaleMissingZeroFalseAndEmptyRemainDistinct(t *testing.T) {
	for _, detail := range []string{`null`, `{}`, `{"is_complete":null,"full_price":null}`, `{"is_complete":false,"full_price":"0"}`} {
		wire := []byte(`{"nft_sales":[{"address":"` + saleBinding().ContractAddress + `","nft_address":"` + nftAddress() + `","type":"getgems_sale","details":` + detail + `}]}`)
		sale, err := DecodeIndexedSale(wire, saleBinding())
		if err != nil || sale == nil {
			t.Fatal("nullable facts rejected")
		}
		if strings.Contains(detail, `"0"`) {
			if sale.FullPrice == nil || *sale.FullPrice != "0" || sale.IsComplete == nil || *sale.IsComplete {
				t.Fatal("observed zero/false lost")
			}
		} else if sale.FullPrice != nil || sale.IsComplete != nil {
			t.Fatal("missing price/completion fabricated")
		}
	}
	if value, err := DecodeIndexedSale([]byte(`{"nft_sales":[]}`), saleBinding()); err != nil || value != nil {
		t.Fatal("empty indexed lookup must remain unavailable")
	}
}

func TestIndexedSaleBadBindingsTypesPrecisionAndAmbiguityFailClosed(t *testing.T) {
	for _, pair := range [][2]string{
		{saleBinding().ContractAddress, "0:" + strings.Repeat("d", 64)},
		{`"nft_address":"` + nftAddress() + `"`, `"nft_address":"0:` + strings.Repeat("d", 64) + `"`},
		{`"type":"getgems_sale"`, `"type":"getgems_auction"`},
		{`"full_price":"9007199254740993"`, `"full_price":9007199254740993`},
		{`"full_price":"9007199254740993"`, `"full_price":"01"`},
		{`"full_price":"9007199254740993"`, `"full_price":"-1"`},
		{`"full_price":"9007199254740993"`, `"full_price":"1.0"`},
		{`"full_price":"9007199254740993"`, `"full_price":"` + strings.Repeat("9", 39) + `"`},
		{`"last_transaction_lt":"18446744073709551615"`, `"last_transaction_lt":"18446744073709551616"`},
		{`"is_complete":false`, `"is_complete":0`},
		{`"is_complete":false`, `"Is_Complete":false`},
		{`"is_complete":false`, `"is_complete":false,"is_complete":true`},
		{`"created_at":0`, `"created_at":-1`},
		{`"created_at":0`, `"created_at":4294967296`},
		{`"details":`, `"Details":`},
		{`"code_hash":"` + strings.Repeat("C", 64) + `"`, `"code_hash":"invalid"`},
	} {
		data := strings.Replace(saleWire(), pair[0], pair[1], 1)
		if _, err := DecodeIndexedSale([]byte(data), saleBinding()); err != ErrInvalid {
			t.Fatalf("bad source fact accepted: %s", pair[0])
		}
	}
	for _, data := range []string{`{}`, `{"nft_sales":null}`, `{"nft_sales":[null]}`, `{"nft_sales":[{},{}]}`, saleWire() + ` {}`} {
		if _, err := DecodeIndexedSale([]byte(data), saleBinding()); err != ErrInvalid {
			t.Fatal("missing/ambiguous response accepted")
		}
	}
}

func TestSaleFixturesReplayAndCompleteDoesNotMeanSold(t *testing.T) {
	for _, name := range []string{"not_complete", "complete", "unknown", "empty"} {
		bundle := saleFixture(t, name)
		data, err := json.Marshal(bundle)
		var replay SaleBundle
		if err != nil || json.Unmarshal(data, &replay) != nil || replay.Validate() != nil {
			t.Fatal("sale bundle cannot round trip")
		}
		if name == "complete" && bundle.Facts.Completion != "complete_outcome_unavailable" || name == "empty" && (bundle.Facts.IndexedRecord || bundle.Facts.Completion != "unavailable") {
			t.Fatal("unsupported sale/delisting conclusion")
		}
		for _, forbidden := range []string{"sale.completed", "pending", "final", "freshness", "currency", "decimal"} {
			if strings.Contains(string(data), forbidden) {
				t.Fatal("bundle published an unverified canonical fact")
			}
		}
	}
}

func TestSaleCaptureHasOneBoundReadAndSafeFailures(t *testing.T) {
	client, _ := NewClient("synthetic_key_for_tests_only")
	client.now = func() time.Time { return time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC) }
	requests := 0
	client.http.Transport = transportFunc(func(request *http.Request) (*http.Response, error) {
		requests++
		if request.URL.Scheme != "https" || request.URL.Host != "toncenter.com" || request.URL.Path != saleEndpoint || request.Method != "GET" || request.URL.Query().Encode() != "address="+"0%3A"+strings.Repeat("b", 64) || request.Header.Get("X-API-Key") != "synthetic_key_for_tests_only" {
			t.Fatal("sale request lost provider/contract bound")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(saleWire())), Header: make(http.Header)}, nil
	})
	bundle, err := client.CaptureSale(t.Context(), saleBinding())
	if err != nil || requests != 1 || bundle.Call.Endpoint != saleEndpoint || bundle.Facts.Completion != "not_complete" {
		t.Fatal("bounded indexed-sale capture failed", err)
	}
	for _, status := range []int{302, 401, 429, 503} {
		requests = 0
		client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
			requests++
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("PRIVATE_SECRET")), Header: http.Header{"Retry-After": {"12"}}}, nil
		})
		_, err := client.CaptureSale(t.Context(), saleBinding())
		var failure *APIError
		if !errors.As(err, &failure) || failure.HTTPStatus != status || requests != 1 || strings.Contains(err.Error(), "PRIVATE_SECRET") {
			t.Fatal("source failure retried or leaked details")
		}
	}
	requests = 0
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.CaptureSale(ctx, saleBinding()); !errors.Is(err, context.Canceled) || requests != 0 {
		t.Fatal("cancelled capture reached provider")
	}
	if _, err := client.CaptureSale(t.Context(), SaleBinding{nftAddress(), nftAddress()}); err != ErrInvalid || requests != 0 {
		t.Fatal("unbound contract reached provider")
	}
}

func TestSaleBundleRejectsPrivateFieldsAndTamperedEvidence(t *testing.T) {
	base, _ := json.Marshal(saleFixture(t, "not_complete"))
	for _, scenario := range []string{"private", "nested_private", "case", "missing_nullable", "hash", "binding", "facts", "time", "future", "endpoint", "dataset", "duplicate", "numeric_lt"} {
		var wire map[string]any
		_ = json.Unmarshal(base, &wire)
		snapshot := wire["snapshot"].(map[string]any)
		sale := snapshot["sale"].(map[string]any)
		switch scenario {
		case "private":
			wire["bidder"] = "PRIVATE_SECRET"
		case "nested_private":
			sale["seller"] = "PRIVATE_SECRET"
		case "case":
			sale["Full_Price"] = sale["full_price"]
			delete(sale, "full_price")
		case "missing_nullable":
			delete(sale, "code_hash")
		case "hash":
			wire["snapshot_sha256"] = strings.Repeat("0", 64)
		case "binding":
			sale["binding"].(map[string]any)["nft_address"] = "0:" + strings.Repeat("d", 64)
		case "facts":
			wire["facts"].(map[string]any)["completion"] = "complete_outcome_unavailable"
		case "time":
			wire["call"].(map[string]any)["elapsed_ms"] = -1
		case "future":
			sale["created_at_unix"] = uint32(4294967295)
		case "endpoint":
			wire["call"].(map[string]any)["endpoint"] = "/api/v3/nft/items"
		case "dataset":
			wire["dataset"] = "unknown"
		case "numeric_lt":
			sale["last_transaction_lt"] = 1
		}
		data, _ := json.Marshal(wire)
		if scenario == "future" || scenario == "binding" {
			// Recompute the digest to ensure semantic checks also fail closed.
			var plain struct {
				Requested SaleBinding  `json:"requested"`
				Sale      *IndexedSale `json:"sale"`
			}
			part, _ := json.Marshal(snapshot)
			if json.Unmarshal(part, &plain) != nil {
				t.Fatal("semantic test setup failed")
			}
			wire["snapshot_sha256"] = saleSnapshotHash(SaleSnapshot{plain.Requested, plain.Sale})
			data, _ = json.Marshal(wire)
		}
		if scenario == "duplicate" {
			data = []byte(strings.Replace(string(data), `"schema_version":1`, `"schema_version":1,"schema_version":1`, 1))
		}
		var value SaleBundle
		if json.Unmarshal(data, &value) == nil {
			t.Fatalf("accepted tampered/private bundle: %s", scenario)
		}
	}
	bundle := saleFixture(t, "not_complete")
	bundle.Call.ElapsedMS = math.NaN()
	if bundle.Validate() == nil {
		t.Fatal("nonfinite timing accepted")
	}
}

func TestSaleCaptureDecodeFailureAndEmptyResponse(t *testing.T) {
	client, _ := NewClient("synthetic_key_for_tests_only")
	for _, wire := range []string{`{"nft_sales":[]}`, `{"nft_sales":[{"nft_owner_address":"PRIVATE_SECRET"}]}`} {
		requests := 0
		client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
			requests++
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(wire)), Header: make(http.Header)}, nil
		})
		bundle, err := client.CaptureSale(t.Context(), saleBinding())
		if requests != 1 {
			t.Fatal("empty/invalid capture retried")
		}
		if strings.Contains(wire, "PRIVATE_SECRET") {
			var failure *APIError
			if !errors.As(err, &failure) || failure.Code != "SALE_DECODE_UNAVAILABLE" || strings.Contains(err.Error(), "PRIVATE_SECRET") || bundle.SchemaVersion != 0 {
				t.Fatal("decode failure exposed raw facts or returned a bundle")
			}
		} else if err != nil || bundle.Snapshot.Sale != nil || bundle.Facts.IndexedRecord || bundle.Facts.Reason != "indexed_record_unavailable" {
			t.Fatal("empty response invented a listing removal or record")
		}
	}
}

func BenchmarkDecodeIndexedSale(b *testing.B) {
	wire := []byte(saleWire())
	binding := saleBinding()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if _, err := DecodeIndexedSale(wire, binding); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzIndexedSaleBundleJSON(f *testing.F) {
	data, _ := json.Marshal(saleFixture(f, "not_complete"))
	f.Add(data)
	f.Fuzz(func(t *testing.T, data []byte) {
		var value SaleBundle
		if json.Unmarshal(data, &value) == nil {
			encoded, err := json.Marshal(value)
			var replay SaleBundle
			if err != nil || value.Validate() != nil || json.Unmarshal(encoded, &replay) != nil {
				t.Fatal("accepted indexed sale cannot replay")
			}
		}
	})
}
