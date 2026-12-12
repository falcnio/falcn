package tonapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Synthetic wire shapes below follow the official TonAPI v2 OpenAPI
// document (https://tonapi.io/v2/openapi.json, fetched 2026-12-12):
// GET /v2/nfts/{account_id} -> NftItem with optional sale{address,
// market: AccountAddress, owner: AccountAddress, price: Price};
// Price{currency_type, value (string), decimals, token_name,
// verification, image}. They are labeled synthetic-from-docs; no live
// payload is claimed. Poison values stand in for owner/market/sale
// addresses, metadata, previews and other fields that must be ignored
// by omission (several are deliberately not valid addresses, so any
// decode attempt would fail the test).

func saleItemAddress() string { return "0:" + strings.Repeat("c", 64) }

// syntheticSaleBody builds one documented-shape NftItem body. value
// and decimals are raw JSON fragments so negatives can inject floats.
func syntheticSaleBody(value, decimals, tokenName string) string {
	return fmt.Sprintf(`{"address":%q,"index":-3824455680331982542,
"collection":{"address":%q,"name":"PRIVATE_SECRET","description":"PRIVATE_SECRET"},
"owner":{"address":"PRIVATE_SECRET","name":"PRIVATE_SECRET","is_scam":false,"is_wallet":true},
"previews":[{"resolution":"100x100","url":"PRIVATE_SECRET"}],
"metadata":{"name":"PRIVATE_SECRET","sender":"PRIVATE_SECRET","recipient":"PRIVATE_SECRET","message":"PRIVATE_SECRET"},
"verified":true,"trust":"whitelist","approved_by":[],
"sale":{"address":"PRIVATE_SECRET",
"market":{"address":"PRIVATE_SECRET","name":"Getgems","is_scam":false,"is_wallet":false,"icon":"PRIVATE_SECRET"},
"owner":{"address":"PRIVATE_SECRET","name":"PRIVATE_SECRET","is_scam":false,"is_wallet":true},
"price":{"currency_type":"native","value":%s,"decimals":%s,"token_name":%q,"verification":"whitelist","image":"PRIVATE_SECRET","jetton":"PRIVATE_SECRET"}}}`,
		saleItemAddress(), collectionAddress(), value, decimals, tokenName)
}

func TestNFTSaleDecodesDocumentedShapeAndOmitsOwnerFields(t *testing.T) {
	body := syntheticSaleBody(`"2500000000"`, "9", "Gram")
	sale, err := DecodeNFTSaleForAddress([]byte(body), saleItemAddress())
	if err != nil {
		t.Fatal("documented-shape sale rejected", err)
	}
	if sale.Address != saleItemAddress() || sale.Sale == nil {
		t.Fatal("sale binding wrong", sale)
	}
	info := sale.Sale
	if info.MarketName == nil || *info.MarketName != "Getgems" ||
		info.CurrencyType != "native" || info.TokenName != "Gram" ||
		info.Value != "2500000000" || info.Decimals != 9 {
		t.Fatal("sale facts wrong", info)
	}
	data, _ := json.Marshal(sale)
	for _, poison := range []string{"PRIVATE_SECRET", "\"owner\"", "\"metadata\"", "\"previews\"", "\"collection\"", "sender", "recipient"} {
		if strings.Contains(string(data), poison) {
			t.Fatal("unselected provider field retained:", poison, string(data))
		}
	}
	// Friendly bounceable form of 0:aa*32 (same reference vector as
	// the collection reader tests) normalizes to the raw request.
	friendlyBody := `{"address":"EQCqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqseb","sale":null}`
	friendlySale, err := DecodeNFTSaleForAddress([]byte(friendlyBody), "0:"+strings.Repeat("a", 64))
	if err != nil || friendlySale.Address != "0:"+strings.Repeat("a", 64) || friendlySale.Sale != nil {
		t.Fatal("friendly address did not normalize to requested raw item", friendlySale, err)
	}
}

func TestNFTSaleAbsentOrNullMeansNoActiveSale(t *testing.T) {
	bodies := map[string]string{
		"absent": fmt.Sprintf(`{"address":%q,"index":1,"owner":{"address":"PRIVATE_SECRET"}}`, saleItemAddress()),
		"null":   fmt.Sprintf(`{"address":%q,"index":1,"sale":null}`, saleItemAddress()),
	}
	for name, body := range bodies {
		sale, err := DecodeNFTSaleForAddress([]byte(body), saleItemAddress())
		if err != nil || sale.Sale != nil || sale.Address != saleItemAddress() {
			t.Fatal("no-sale variant wrong:", name, sale, err)
		}
	}
	// A market without a display name decodes with a nil name; the
	// scheduler (not this decoder) decides that is unmappable.
	noName := strings.Replace(syntheticSaleBody(`"7"`, "9", "Gram"), `"name":"Getgems",`, `"name":null,`, 1)
	sale, err := DecodeNFTSaleForAddress([]byte(noName), saleItemAddress())
	if err != nil || sale.Sale == nil || sale.Sale.MarketName != nil {
		t.Fatal("null market name handling wrong", sale, err)
	}
}

func TestNFTSaleDecodeNegatives(t *testing.T) {
	good := syntheticSaleBody(`"2500000000"`, "9", "Gram")
	reject := func(name, body string) {
		t.Helper()
		if _, err := DecodeNFTSaleForAddress([]byte(body), saleItemAddress()); err == nil {
			t.Fatal("malformed sale accepted:", name)
		}
	}
	reject("float value", syntheticSaleBody(`25.5`, "9", "Gram"))
	reject("integer-number value", syntheticSaleBody(`2500000000`, "9", "Gram"))
	reject("missing token name", strings.Replace(good, `"token_name":"Gram",`, ``, 1))
	reject("empty token name", syntheticSaleBody(`"1"`, "9", ""))
	reject("float decimals", syntheticSaleBody(`"1"`, "9.0", "Gram"))
	reject("string decimals", syntheticSaleBody(`"1"`, `"9"`, "Gram"))
	reject("negative decimals", syntheticSaleBody(`"1"`, "-1", "Gram"))
	reject("leading-zero value", syntheticSaleBody(`"007"`, "9", "Gram"))
	reject("negative value", syntheticSaleBody(`"-5"`, "9", "Gram"))
	reject("missing price", strings.Replace(good, `"price":{`, `"prices":{`, 1))
	reject("missing market", strings.Replace(good, `"market":{`, `"markets":{`, 1))
	reject("null price", strings.Replace(good, `"price":{`, `"price":null,"ignored":{`, 1))
	reject("unknown currency type", strings.Replace(good, `"currency_type":"native"`, `"currency_type":"barter"`, 1))
	reject("wrong item address", fmt.Sprintf(`{"address":%q,"sale":null}`, syntheticItemAddress(0)))
	reject("non-string market name", strings.Replace(good, `"name":"Getgems"`, `"name":7`, 1))
	reject("non-object sale", fmt.Sprintf(`{"address":%q,"sale":"PRIVATE_SECRET"}`, saleItemAddress()))
	if _, err := DecodeNFTSaleForAddress([]byte(good), "not-an-address"); err == nil {
		t.Fatal("non-canonical requested address accepted")
	}
	// Case-folded duplicate keys fail closed via select-before-decode.
	reject("case-duplicate value", strings.Replace(good, `"value":"2500000000"`, `"Value":"2500000000"`, 1))
}

func TestNFTSaleClosedJSONBoundary(t *testing.T) {
	sale, err := DecodeNFTSaleForAddress([]byte(syntheticSaleBody(`"2500000000"`, "9", "Gram")), saleItemAddress())
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(sale)
	var round NFTSale
	if json.Unmarshal(data, &round) != nil || round.Validate() != nil {
		t.Fatal("normalized sale does not round-trip closed")
	}
	for _, pair := range [][2]string{
		{`"value":"2500000000"`, `"value":"2500000000","owner":"PRIVATE_SECRET"`},
		{`"token_name":"Gram"`, `"Token_Name":"Gram"`},
	} {
		var tampered NFTSale
		if json.Unmarshal([]byte(strings.Replace(string(data), pair[0], pair[1], 1)), &tampered) == nil {
			t.Fatal("closed JSON accepted tampering:", pair[1])
		}
	}
}

func TestNFTSaleClientLoopbackCapture(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodGet ||
			r.URL.Path != "/v2/nfts/"+saleItemAddress() ||
			r.URL.RawQuery != "" ||
			r.Header.Get("Authorization") != "Bearer synthetic_key_for_tests_only" {
			t.Errorf("request escaped exact loopback sale shape: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(syntheticSaleBody(`"2500000000"`, "9", "Gram")))
	}))
	defer server.Close()

	client, err := NewClientWithLoopbackBaseURL("synthetic_key_for_tests_only", server.URL)
	if err != nil {
		t.Fatal(err)
	}
	sale, call, err := client.CaptureNFTSale(context.Background(), saleItemAddress())
	if err != nil {
		t.Fatal("loopback sale capture failed", err)
	}
	if calls != 1 || sale.Sale == nil || sale.Sale.Value != "2500000000" ||
		call.Endpoint != NFTItemEndpoint || call.ObservedAt.IsZero() {
		t.Fatal("loopback sale shape wrong", calls, sale, call)
	}
	if strings.Contains(fmt.Sprintf("%#v", sale), "PRIVATE_SECRET") {
		t.Fatal("owner/provider fields retained from loopback sale")
	}
}

func TestNFTSaleClientSingleAttemptAndErrorKinds(t *testing.T) {
	body := []byte(syntheticSaleBody(`"2500000000"`, "9", "Gram"))
	for _, scenario := range []string{"success", "rate", "server", "redirect", "malformed", "oversize", "transport", "cancel"} {
		client, _ := NewClient("synthetic_key_for_tests_only")
		client.now = func() time.Time { return time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC) }
		ctx, cancel := context.WithCancel(t.Context())
		calls := 0
		client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Scheme != "https" || r.URL.Host != "tonapi.io" ||
				r.URL.Path != "/v2/nfts/"+saleItemAddress() ||
				r.Method != http.MethodGet ||
				r.Header.Get("Authorization") != "Bearer synthetic_key_for_tests_only" ||
				r.Header.Get("X-API-Key") != "" {
				t.Fatal("request escaped exact sale origin/path", scenario, r.URL.String())
			}
			status, data := 200, body
			switch scenario {
			case "rate":
				status, data = 429, []byte("PRIVATE_SECRET")
			case "server":
				status, data = 503, []byte("PRIVATE_SECRET")
			case "redirect":
				status, data = 302, []byte("PRIVATE_SECRET")
			case "malformed":
				data = []byte("PRIVATE_SECRET")
			case "oversize":
				data = []byte(strings.Repeat("x", (1<<20)+1))
			case "transport":
				return nil, errors.New("dial timeout")
			}
			var reader io.Reader = strings.NewReader(string(data))
			if scenario == "cancel" {
				reader = cancelReader{reader, cancel}
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(reader), Header: http.Header{"Location": []string{"https://untrusted.example/"}}}, nil
		})
		sale, call, err := client.CaptureNFTSale(ctx, saleItemAddress())
		cancel()
		if calls != 1 {
			t.Fatal("request retried/redirected:", scenario, calls)
		}
		if call.Endpoint != NFTItemEndpoint || call.ObservedAt.IsZero() {
			t.Fatal("call metadata missing:", scenario)
		}
		switch scenario {
		case "success":
			if err != nil || sale.Sale == nil || sale.Sale.Value != "2500000000" {
				t.Fatal("capture failed", err, sale)
			}
		case "cancel":
			if !errors.Is(err, context.Canceled) {
				t.Fatal("cancel ignored", err)
			}
		case "rate", "server", "redirect":
			var failure *RequestError
			if !errors.As(err, &failure) || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("unsafe failure", scenario, err)
			}
			wantCode, wantStatus := "HTTP_UNAVAILABLE", map[string]int{"rate": 429, "server": 503, "redirect": 302}[scenario]
			if scenario == "rate" {
				wantCode = "RATE_LIMITED"
			}
			if failure.Code != wantCode || failure.HTTPStatus != wantStatus {
				t.Fatal("error kind wrong", scenario, failure)
			}
		case "transport":
			var failure *RequestError
			if !errors.As(err, &failure) || failure.Code != "TRANSPORT_UNAVAILABLE" {
				t.Fatal("transport/timeout kind wrong", err)
			}
		default:
			var failure *RequestError
			if !errors.As(err, &failure) || failure.Code != "NFT_SALE_DECODE_UNAVAILABLE" {
				t.Fatal("decode kind wrong", scenario, err)
			}
		}
		if strings.Contains(fmt.Sprintf("%#v", client), "synthetic_key") {
			t.Fatal("client debug output leaked key")
		}
	}
}

func TestNFTSaleClientRejectsInvalidAddressWithoutNetwork(t *testing.T) {
	client, _ := NewClient("synthetic_key_for_tests_only")
	client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid/cancelled request reached network")
		return nil, ErrInvalid
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := client.CaptureNFTSale(ctx, saleItemAddress()); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel ignored", err)
	}
	if _, _, err := client.CaptureNFTSale(t.Context(), "bad-address"); err != ErrInvalid {
		t.Fatal("invalid address accepted", err)
	}
}

func FuzzNFTSale(f *testing.F) {
	f.Add([]byte(syntheticSaleBody(`"2500000000"`, "9", "Gram")))
	f.Add([]byte(fmt.Sprintf(`{"address":%q,"sale":null}`, saleItemAddress())))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"address":"PRIVATE_SECRET"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 65536 {
			t.Skip()
		}
		sale, err := DecodeNFTSaleForAddress(data, saleItemAddress())
		if err == nil && sale.Validate() != nil {
			t.Fatal("invalid sale accepted")
		}
		if err == nil {
			encoded, _ := json.Marshal(sale)
			if strings.Contains(string(encoded), "PRIVATE_SECRET") {
				t.Fatal("private field retained")
			}
			var round NFTSale
			if json.Unmarshal(encoded, &round) != nil {
				t.Fatal("accepted sale does not round-trip closed")
			}
		}
	})
}
