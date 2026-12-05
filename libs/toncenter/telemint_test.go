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

func telemintBinding(kind string) TelemintBinding {
	value := "fixture_user"
	if kind == "number" {
		value = "88812345678"
	}
	return TelemintBinding{"0:" + strings.Repeat("d", 64), kind, value}
}

func telemintWire(kind string) string {
	b := telemintBinding(kind)
	name := "@Fixture_User"
	if kind == "number" {
		name = "+88812345678"
	}
	return `{"nft_sales":[{"address":"` + b.NFTAddress + `","nft_address":"` + b.NFTAddress + `","type":"telemint","code_hash":"` + strings.Repeat("C", 64) + `","data_hash":null,"created_at":0,"last_transaction_lt":"18446744073709551615","nft_owner_address":"PRIVATE_SECRET","nft_item":{"owner_address":"PRIVATE_SECRET","content":{"uri":"PRIVATE_SECRET_URL"}},"details":{"token_name":"` + name + `","bid":"9007199254740993","min_bid":"0","max_bid":"99999999999999999999999999999999999999","initial_min_bid":"0","bid_ts":"0","end_time":1900000000,"bidder_address":{"PRIVATE_SECRET":true},"beneficiary_address":"PRIVATE_SECRET","royalty_destination":"PRIVATE_SECRET","min_bid_step":"not_selected","duration":"not_selected"}}],"address_book":{"PRIVATE_SECRET":{}},"metadata":{"PRIVATE_SECRET":{}}}`
}

func telemintFixture(t testing.TB, name string) TelemintBundle {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("../../tests/fixtures/toncenter-telemint", name+".json"))
	var b TelemintBundle
	if err != nil || json.Unmarshal(data, &b) != nil {
		t.Fatal("invalid synthetic telemint fixture", name)
	}
	return b
}

func TestTelemintSelectsPublicAssetNamesAndExactAmountsWithoutIdentities(t *testing.T) {
	for _, kind := range []string{"username", "number"} {
		b := telemintBinding(kind)
		item, err := DecodeIndexedTelemint([]byte(telemintWire(kind)), b)
		if err != nil || item == nil || item.TokenName == nil || *item.TokenName != b.Value || item.Bid == nil || *item.Bid != "9007199254740993" || item.MaxBid == nil || *item.MaxBid != strings.Repeat("9", 38) || item.BidTS == nil || *item.BidTS != "0" || item.CodeHash == nil || *item.CodeHash != strings.Repeat("c", 64) {
			t.Fatal("source normalization lost public names or exact numeric facts", err)
		}
		data, _ := json.Marshal(item)
		for _, forbidden := range []string{"PRIVATE_SECRET", "bidder", "beneficiary", "owner", "royalty", "min_bid_step", "duration", "metadata", "uri", "profile", "currency", "winner", "finality", "@Fixture", "+888"} {
			if strings.Contains(string(data), forbidden) {
				t.Fatal("private, raw or unverified fields entered the projection")
			}
		}
	}
	// Numeric username shape cannot be used to infer a number collection/type.
	b := telemintBinding("number")
	b.AssetType = "username"
	wire := strings.Replace(telemintWire("number"), "+88812345678", "88812345678", 1)
	item, err := DecodeIndexedTelemint([]byte(wire), b)
	if err != nil || item.Binding.AssetType != "username" {
		t.Fatal("asset type was guessed from numeric token text")
	}
}

func TestTelemintFixturesNeverInferLifecycleOwnershipOrAssignment(t *testing.T) {
	for _, name := range []string{"username", "number", "missing_name", "zero_bid", "past_deadline", "empty"} {
		b := telemintFixture(t, name)
		data, _ := json.Marshal(b)
		var replay TelemintBundle
		if json.Unmarshal(data, &replay) != nil || b.Facts.Outcome != "unavailable" {
			t.Fatal("fixture cannot replay or inferred an outcome")
		}
		for _, forbidden := range []string{"sale.completed", "auction.finished", "assigned", "owner", "bidder", "beneficiary", "freshness", "finality", "event_id", "bid_count"} {
			if strings.Contains(string(data), forbidden) {
				t.Fatal("an unsupported lifecycle or private fact was inferred")
			}
		}
		if name == "missing_name" && b.Facts.NameBinding != "unavailable" || name == "empty" && b.Facts.IndexedRecord {
			t.Fatal("missing or empty source facts became matched/available")
		}
	}
	for _, details := range []string{`null`, `{}`, `{"token_name":null,"bid":null}`} {
		b := telemintBinding("username")
		wire := `{"nft_sales":[{"address":"` + b.NFTAddress + `","nft_address":"` + b.NFTAddress + `","type":"telemint","details":` + details + `}]}`
		item, err := DecodeIndexedTelemint([]byte(wire), b)
		if err != nil || item == nil || item.TokenName != nil || item.Bid != nil || item.BidTS != nil {
			t.Fatal("missing fields defaulted to the expected name or zero")
		}
	}
}

func TestTelemintRejectsMismatchedNamesContractsTypesAndLossyFacts(t *testing.T) {
	for _, pair := range [][2]string{
		{`"address":"` + telemintBinding("username").NFTAddress + `"`, `"address":"0:` + strings.Repeat("b", 64) + `"`},
		{`"nft_address":"` + telemintBinding("username").NFTAddress + `"`, `"nft_address":"0:` + strings.Repeat("b", 64) + `"`},
		{`"type":"telemint"`, `"type":"getgems_auction"`},
		{`"token_name":"@Fixture_User"`, `"token_name":"other_name"`},
		{`"token_name":"@Fixture_User"`, `"token_name":"https://PRIVATE_SECRET"`},
		{`"token_name":"@Fixture_User"`, `"token_name":88812345678`},
		{`"bid":"9007199254740993"`, `"bid":9007199254740993`},
		{`"min_bid":"0"`, `"min_bid":"01"`},
		{`"initial_min_bid":"0"`, `"initial_min_bid":"-1"`},
		{`"max_bid":"` + strings.Repeat("9", 38) + `"`, `"max_bid":"` + strings.Repeat("9", 39) + `"`},
		{`"bid_ts":"0"`, `"bid_ts":0`},
		{`"bid_ts":"0"`, `"bid_ts":"4294967296"`},
		{`"bid_ts":"0"`, `"bid_ts":"00"`},
		{`"end_time":1900000000`, `"end_time":2147483648`},
		{`"end_time":1900000000`, `"end_time":-1`},
		{`"token_name":"@Fixture_User"`, `"Token_Name":"@Fixture_User"`},
		{`"bid_ts":"0"`, `"bid_ts":"0","bid_ts":"0"`},
		{`"last_transaction_lt":"18446744073709551615"`, `"last_transaction_lt":"18446744073709551616"`},
		{`"code_hash":"` + strings.Repeat("C", 64) + `"`, `"code_hash":"bad"`},
		{`"data_hash":null`, `"data_hash":"bad"`},
	} {
		if _, err := DecodeIndexedTelemint([]byte(strings.Replace(telemintWire("username"), pair[0], pair[1], 1)), telemintBinding("username")); err != ErrInvalid {
			t.Fatalf("unbound/lossy source accepted: %s", pair[0])
		}
	}
	for _, wire := range []string{`{}`, `{"nft_sales":null}`, `{"nft_sales":[null]}`, `{"nft_sales":[{},{}]}`, telemintWire("username") + `{}`} {
		if _, err := DecodeIndexedTelemint([]byte(wire), telemintBinding("username")); err != ErrInvalid {
			t.Fatal("ambiguous or missing response accepted")
		}
	}
	for _, binding := range []TelemintBinding{{"invalid", "username", "fixture_user"}, {telemintBinding("username").NFTAddress, "gift", "fixture_user"}, {telemintBinding("username").NFTAddress, "number", "+88812345678"}, {telemintBinding("username").NFTAddress, "username", "@Fixture_User"}} {
		if binding.Validate() == nil {
			t.Fatal("noncanonical request binding accepted")
		}
	}
}

func TestTelemintCaptureHasOneBoundReadAndSafeFailureCancellation(t *testing.T) {
	client, _ := NewClient("synthetic_key_for_tests_only")
	client.now = func() time.Time { return time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC) }
	for _, scenario := range []string{"success", "empty", "decode", "302", "429", "503", "cancel_read"} {
		requests := 0
		ctx, cancel := context.WithCancel(t.Context())
		client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
			requests++
			if r.URL.Scheme != "https" || r.URL.Host != "toncenter.com" || r.URL.Path != saleEndpoint || r.URL.Query().Encode() != "address=0%3A"+strings.Repeat("d", 64) || r.Method != "GET" || r.Header.Get("X-API-Key") != "synthetic_key_for_tests_only" {
				t.Fatal("telemint request lost fixed-origin/NFT constraints")
			}
			wire, status := telemintWire("username"), 200
			switch scenario {
			case "empty":
				wire = `{"nft_sales":[]}`
			case "decode":
				wire = `{"nft_sales":[{"bidder_address":"PRIVATE_SECRET"}]}`
			case "302":
				status = 302
			case "429":
				status = 429
			case "503":
				status = 503
			}
			var reader io.Reader = strings.NewReader(wire)
			if scenario == "cancel_read" {
				reader = auctionCancelReader{reader, cancel}
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(reader), Header: http.Header{"Retry-After": {"12"}}}, nil
		})
		b, err := client.CaptureTelemint(ctx, telemintBinding("username"))
		cancel()
		if requests != 1 {
			t.Fatal("telemint capture retried")
		}
		switch scenario {
		case "success":
			if err != nil || b.Facts.NameBinding != "matched" || b.Facts.Outcome != "unavailable" || b.Dataset != "recorded-toncenter-telemint-v1" {
				t.Fatal("capture failed or inferred a settlement", err)
			}
		case "empty":
			if err != nil || b.Snapshot.Telemint != nil || b.Facts.IndexedRecord {
				t.Fatal("empty lookup fabricated a record")
			}
		case "cancel_read":
			if !errors.Is(err, context.Canceled) || b.SchemaVersion != 0 {
				t.Fatal("cancelled read returned a successful bundle")
			}
		default:
			var failure *APIError
			if !errors.As(err, &failure) || strings.Contains(err.Error(), "PRIVATE_SECRET") || b.SchemaVersion != 0 {
				t.Fatal("source failure leaked facts or a bundle")
			}
			if scenario == "decode" && failure.Code != "TELEMINT_DECODE_UNAVAILABLE" || scenario == "429" && (failure.HTTPStatus != 429 || failure.RetryAfterSeconds == nil || *failure.RetryAfterSeconds != 12) {
				t.Fatal("source failure misclassified")
			}
		}
	}
	client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid/cancelled telemint request reached provider")
		return nil, ErrInvalid
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.CaptureTelemint(ctx, telemintBinding("username")); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled context ignored")
	}
	if _, err := client.CaptureTelemint(t.Context(), TelemintBinding{}); err != ErrInvalid {
		t.Fatal("unbound request accepted")
	}
}

func TestTelemintBundleRejectsPrivateAndRehashedSemanticTampering(t *testing.T) {
	base, _ := json.Marshal(telemintFixture(t, "username"))
	for _, scenario := range []string{"private", "nested", "missing", "alias", "hash", "binding", "bid_future", "created_future", "name_missing", "outcome", "endpoint", "dataset", "duplicate", "time"} {
		var wire map[string]any
		_ = json.Unmarshal(base, &wire)
		snapshot := wire["snapshot"].(map[string]any)
		item := snapshot["telemint"].(map[string]any)
		switch scenario {
		case "private":
			wire["bidder_address"] = "PRIVATE_SECRET"
		case "nested":
			item["beneficiary_address"] = "PRIVATE_SECRET"
		case "missing":
			delete(item, "bid_ts")
		case "alias":
			item["Token_Name"] = item["token_name"]
			delete(item, "token_name")
		case "hash":
			wire["snapshot_sha256"] = strings.Repeat("0", 64)
		case "binding":
			snapshot["requested"].(map[string]any)["value"] = "other_name"
		case "bid_future":
			item["bid_ts"] = "4294967295"
		case "created_future":
			item["created_at_unix"] = uint32(4294967295)
		case "name_missing":
			item["token_name"] = nil
		case "outcome":
			wire["facts"].(map[string]any)["outcome"] = "sold"
		case "endpoint":
			wire["call"].(map[string]any)["endpoint"] = "/api/v3/nft/items"
		case "dataset":
			wire["dataset"] = "synthetic-toncenter-auction-v1"
		case "time":
			wire["call"].(map[string]any)["elapsed_ms"] = -1
		}
		if scenario == "binding" || scenario == "name_missing" || strings.HasSuffix(scenario, "future") {
			part, _ := json.Marshal(snapshot)
			var changed TelemintSnapshot
			if json.Unmarshal(part, &changed) != nil {
				t.Fatal("tampering test setup failed")
			}
			wire["snapshot_sha256"] = telemintSnapshotHash(changed)
		}
		data, _ := json.Marshal(wire)
		if scenario == "duplicate" {
			data = []byte(strings.Replace(string(data), `"schema_version":1`, `"schema_version":1,"schema_version":1`, 1))
		}
		var b TelemintBundle
		if json.Unmarshal(data, &b) == nil {
			t.Fatalf("accepted private/tampered telemint bundle: %s", scenario)
		}
	}
	b := telemintFixture(t, "username")
	b.Call.ElapsedMS = math.NaN()
	if b.Validate() == nil {
		t.Fatal("nonfinite timing accepted")
	}
}

func BenchmarkDecodeIndexedTelemint(b *testing.B) {
	wire, binding := []byte(telemintWire("username")), telemintBinding("username")
	b.ReportAllocs()
	for b.Loop() {
		if _, err := DecodeIndexedTelemint(wire, binding); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzIndexedTelemintSource(f *testing.F) {
	f.Add([]byte(telemintWire("username")))
	f.Add([]byte(`{"nft_sales":[]}`))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if item, err := DecodeIndexedTelemint(data, telemintBinding("username")); err == nil && item != nil {
			encoded, err := json.Marshal(item)
			var replay IndexedTelemint
			if err != nil || json.Unmarshal(encoded, &replay) != nil || replay.Validate() != nil {
				t.Fatal("accepted telemint cannot replay")
			}
		}
	})
}
