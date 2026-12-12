package tonapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// Synthetic provider wire shapes below are derived only from in-repo
// evidence (ops/measure_onchain_share.py envelope nft_items/total and
// ops/compare_ton_nft.py tonapi_nft selected fields address,
// collection.address, signed int64 index). They are labeled synthetic;
// no live payload is claimed. Poison fields stand in for owner/preview/
// metadata payloads that must be ignored by omission.

func collectionAddress() string { return "0:" + strings.Repeat("b", 64) }

func syntheticItemAddress(n int) string { return fmt.Sprintf("0:%064x", n+1) }

func syntheticWirePage(rows []string, total string) []byte {
	return []byte(fmt.Sprintf(`{"nft_items":[%s],"total":%s,"address_book":{"PRIVATE_SECRET":{}},"extra":"PRIVATE_SECRET"}`,
		strings.Join(rows, ","), total))
}

func syntheticRow(n int, index string) string {
	return fmt.Sprintf(`{"address":%q,"index":%s,"collection":{"address":%q,"owner":"PRIVATE_SECRET"},"owner":{"address":"PRIVATE_SECRET"},"preview":{"description":"PRIVATE_SECRET"},"metadata":{"sender":"PRIVATE_SECRET","recipient":"PRIVATE_SECRET","message":"PRIVATE_SECRET"}}`,
		syntheticItemAddress(n), index, collectionAddress())
}

func TestCollectionItemsDecodesSelectedFactsAndOmitsPrivateFields(t *testing.T) {
	// Friendly bounceable form of 0:aa*32, computed with the reference
	// CRC16-XMODEM encoder (tag 0x11).
	rows := []string{
		syntheticRow(0, "-3824455680331982542"),
		`{"address":"EQCqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqseb","collection_address":"` + collectionAddress() + `","owner_address":"PRIVATE_SECRET"}`,
	}
	page, err := DecodeCollectionItemsPage(syntheticWirePage(rows, "null"), collectionAddress(), 0, 5)
	if err != nil {
		t.Fatal("synthetic page rejected", err)
	}
	if len(page.Items) != 2 || page.Total != nil || page.HasMore || page.NextOffset != nil {
		t.Fatal("page shape/termination wrong", page)
	}
	if page.Items[0].Address != syntheticItemAddress(0) || page.Items[0].Index == nil || *page.Items[0].Index != "-3824455680331982542" ||
		page.Items[0].CollectionAddress == nil || *page.Items[0].CollectionAddress != collectionAddress() {
		t.Fatal("first item facts wrong", page.Items[0])
	}
	// Friendly form normalizes to raw; absent index stays null, never 0.
	if page.Items[1].Address != "0:"+strings.Repeat("a", 64) || page.Items[1].Index != nil {
		t.Fatal("friendly normalization or missing-index null wrong", page.Items[1])
	}
	// Non-bounceable tag 0x51 denotes the same account and must
	// normalize identically (positive single-row proof).
	nonBounce, err := DecodeCollectionItemsPage(syntheticWirePage([]string{
		`{"address":"UQCqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqppe","index":null,"collection":null}`,
	}, "null"), collectionAddress(), 0, 5)
	if err != nil || len(nonBounce.Items) != 1 || nonBounce.Items[0].Address != "0:"+strings.Repeat("a", 64) ||
		nonBounce.Items[0].Index != nil || nonBounce.Items[0].CollectionAddress != nil {
		t.Fatal("non-bounceable/null handling wrong", nonBounce, err)
	}
	data, _ := json.Marshal(page)
	for _, poison := range []string{"PRIVATE_SECRET", "preview", "metadata", "sender", "recipient", "\"message\"", "\"owner\""} {
		if strings.Contains(string(data), poison) {
			t.Fatal("private/provider field retained:", poison)
		}
	}
	if !strings.Contains(string(data), `"index":null`) {
		t.Fatal("missing index not serialized as null")
	}
}

func TestCollectionItemsPaginationTermination(t *testing.T) {
	empty, err := DecodeCollectionItemsPage(syntheticWirePage(nil, "null"), collectionAddress(), 40, 5)
	if err != nil || empty.Items == nil || len(empty.Items) != 0 || empty.HasMore || empty.NextOffset != nil {
		t.Fatal("empty page must terminate without fabricated cursor", empty, err)
	}
	short, err := DecodeCollectionItemsPage(syntheticWirePage([]string{syntheticRow(0, "0"), syntheticRow(1, "1")}, "7"), collectionAddress(), 0, 5)
	if err != nil || short.HasMore || short.NextOffset != nil || short.Total == nil || *short.Total != 7 {
		t.Fatal("short page must terminate; provider total recorded only", short, err)
	}
	rows := make([]string, 5)
	for i := range rows {
		rows[i] = syntheticRow(i, fmt.Sprintf("%d", i))
	}
	full, err := DecodeCollectionItemsPage(syntheticWirePage(rows, "null"), collectionAddress(), 10, 5)
	if err != nil || !full.HasMore || full.NextOffset == nil || *full.NextOffset != 15 {
		t.Fatal("full page must continue at offset+len", full, err)
	}
}

func TestCollectionItemsRejectsDuplicatesForeignAndMalformed(t *testing.T) {
	cases := map[string][]byte{
		"duplicate index":   syntheticWirePage([]string{syntheticRow(0, "3"), syntheticRow(1, "3")}, "null"),
		"duplicate address": syntheticWirePage([]string{syntheticRow(0, "3"), syntheticRow(0, "4")}, "null"),
		"foreign nested collection": syntheticWirePage([]string{
			fmt.Sprintf(`{"address":%q,"index":1,"collection":{"address":%q}}`, syntheticItemAddress(0), syntheticItemAddress(9)),
		}, "null"),
		"foreign flat collection": syntheticWirePage([]string{
			fmt.Sprintf(`{"address":%q,"index":1,"collection_address":%q}`, syntheticItemAddress(0), syntheticItemAddress(9)),
		}, "null"),
		"nested flat disagree": syntheticWirePage([]string{
			fmt.Sprintf(`{"address":%q,"index":1,"collection":{"address":%q},"collection_address":%q}`, syntheticItemAddress(0), collectionAddress(), syntheticItemAddress(9)),
		}, "null"),
		"missing nft_items": []byte(`{"total":3}`),
		"null nft_items":    []byte(`{"nft_items":null,"total":null}`),
		"string index": syntheticWirePage([]string{
			fmt.Sprintf(`{"address":%q,"index":"5"}`, syntheticItemAddress(0)),
		}, "null"),
		"float index": syntheticWirePage([]string{
			fmt.Sprintf(`{"address":%q,"index":1.5}`, syntheticItemAddress(0)),
		}, "null"),
		"negative zero index": syntheticWirePage([]string{
			fmt.Sprintf(`{"address":%q,"index":-0}`, syntheticItemAddress(0)),
		}, "null"),
		"leading zero index": syntheticWirePage([]string{
			fmt.Sprintf(`{"address":%q,"index":007}`, syntheticItemAddress(0)),
		}, "null"),
		"int64 overflow index": syntheticWirePage([]string{
			fmt.Sprintf(`{"address":%q,"index":9223372036854775808}`, syntheticItemAddress(0)),
		}, "null"),
		"bad address": syntheticWirePage([]string{
			`{"address":"PRIVATE_SECRET","index":1}`,
		}, "null"),
		"uppercase raw address": syntheticWirePage([]string{
			fmt.Sprintf(`{"address":%q,"index":1}`, "0:"+strings.Repeat("A", 64)),
		}, "null"),
		"friendly bad crc": syntheticWirePage([]string{
			`{"address":"EQCqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqseX","index":1}`,
		}, "null"),
		"negative total": syntheticWirePage([]string{syntheticRow(0, "0")}, "-1"),
		"float total":    syntheticWirePage([]string{syntheticRow(0, "0")}, "1.5"),
	}
	order := []string{"duplicate index", "duplicate address", "foreign nested collection", "foreign flat collection",
		"nested flat disagree", "missing nft_items", "null nft_items", "string index", "float index", "negative zero index",
		"leading zero index", "int64 overflow index", "bad address", "uppercase raw address", "friendly bad crc",
		"negative total", "float total"}
	for _, name := range order {
		if _, err := DecodeCollectionItemsPage(cases[name], collectionAddress(), 0, 5); err == nil {
			t.Fatal("malformed page accepted:", name)
		}
	}
	// Over-delivery beyond the requested limit and invalid parameters.
	rows := []string{syntheticRow(0, "0"), syntheticRow(1, "1"), syntheticRow(2, "2")}
	if _, err := DecodeCollectionItemsPage(syntheticWirePage(rows, "null"), collectionAddress(), 0, 2); err == nil {
		t.Fatal("over-limit page accepted")
	}
	for _, params := range [][3]any{{"bad", 0, 5}, {collectionAddress(), -1, 5}, {collectionAddress(), 0, 0}, {collectionAddress(), 0, MaxCollectionItemsLimit + 1}} {
		if _, err := DecodeCollectionItemsPage(syntheticWirePage(nil, "null"), params[0].(string), params[1].(int), params[2].(int)); err == nil {
			t.Fatal("invalid page params accepted", params)
		}
	}
	// Int64 domain edges are preserved exactly, including the minimum.
	edge, err := DecodeCollectionItemsPage(syntheticWirePage([]string{syntheticRow(0, "-9223372036854775808")}, "null"), collectionAddress(), 0, 5)
	if err != nil || edge.Items[0].Index == nil || *edge.Items[0].Index != "-9223372036854775808" {
		t.Fatal("int64 minimum lost", edge, err)
	}
}

func TestCollectionPageClosedJSONBoundary(t *testing.T) {
	page, err := DecodeCollectionItemsPage(syntheticWirePage([]string{syntheticRow(0, "0")}, "null"), collectionAddress(), 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(page)
	var round CollectionPage
	if json.Unmarshal(data, &round) != nil || round.Validate() != nil {
		t.Fatal("normalized page does not round-trip closed")
	}
	for _, pair := range [][2]string{
		{`"items":[{`, `"items":[{"owner":"PRIVATE_SECRET",`},
		{`"index":"0"`, `"Index":"0"`},
		{`"has_more":false`, `"has_more":false,"has_more":false`},
	} {
		var tampered CollectionPage
		if json.Unmarshal([]byte(strings.Replace(string(data), pair[0], pair[1], 1)), &tampered) == nil {
			t.Fatal("closed JSON accepted tampering:", pair[1])
		}
	}
}

func TestCollectionItemsRecordedShareBundleTerminationEvidence(t *testing.T) {
	// Derivation from the existing recorded bundle only: no item payload
	// exists there (counts only), so this asserts the offset/count
	// progression that the local termination rule mirrors.
	data, err := os.ReadFile("../../tests/recorded/tonapi-onchain-share/2026-12-11-chillflame.json")
	if err != nil {
		t.Skip("recorded share bundle unavailable", err)
	}
	var bundle struct {
		Snapshot struct {
			Collection string `json:"collection"`
			PageSize   int    `json:"page_size"`
			Pages      []struct {
				Offset int     `json:"offset"`
				Count  *int    `json:"count"`
				Error  *string `json:"error"`
			} `json:"pages"`
		} `json:"snapshot"`
	}
	if json.Unmarshal(data, &bundle) != nil {
		t.Fatal("recorded bundle unreadable")
	}
	snap := bundle.Snapshot
	if !canonicalAddress(snap.Collection) || snap.PageSize != 1000 || len(snap.Pages) != 59 {
		t.Fatal("recorded evidence shape changed", snap.Collection, snap.PageSize, len(snap.Pages))
	}
	for i, p := range snap.Pages {
		if p.Offset != i*snap.PageSize || p.Error != nil || p.Count == nil {
			t.Fatal("recorded page progression broken at", i)
		}
		if i < len(snap.Pages)-1 && *p.Count != snap.PageSize {
			t.Fatal("non-final recorded page not full at", i)
		}
		if i == len(snap.Pages)-1 && *p.Count != 188 {
			t.Fatal("final recorded short page changed", *p.Count)
		}
	}
}

// The third synthetic row in the first test (non-bounceable tag of the
// same account as the second row) must be rejected as a duplicate
// within-page address. It is asserted here by decoding a two-row page.
func TestCollectionItemsRejectsDuplicateAcrossFriendlyTags(t *testing.T) {
	rows := []string{
		`{"address":"EQCqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqseb","index":1}`,
		`{"address":"UQCqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqppe","index":2}`,
	}
	if _, err := DecodeCollectionItemsPage(syntheticWirePage(rows, "null"), collectionAddress(), 0, 5); err == nil {
		t.Fatal("same account under both friendly tags accepted twice")
	}
}

func TestCollectionItemsClientSingleAttemptAndErrorKinds(t *testing.T) {
	body := syntheticWirePage([]string{syntheticRow(0, "0")}, "null")
	for _, scenario := range []string{"success", "rate", "server", "redirect", "malformed", "oversize", "transport", "cancel"} {
		client, _ := NewClient("synthetic_key_for_tests_only")
		client.now = func() time.Time { return time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC) }
		ctx, cancel := context.WithCancel(t.Context())
		calls := 0
		client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			wantQuery := "limit=5&offset=10"
			if r.URL.Scheme != "https" || r.URL.Host != "tonapi.io" ||
				r.URL.Path != "/v2/nfts/collections/"+collectionAddress()+"/items" ||
				r.URL.RawQuery != wantQuery || r.Method != http.MethodGet ||
				r.Header.Get("Authorization") != "Bearer synthetic_key_for_tests_only" ||
				r.Header.Get("X-API-Key") != "" {
				t.Fatal("request escaped exact collection-items origin/query", scenario, r.URL.String())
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
		page, call, err := client.CaptureCollectionItemsPage(ctx, collectionAddress(), 10, 5)
		cancel()
		if calls != 1 {
			t.Fatal("request retried/redirected:", scenario, calls)
		}
		if call.Endpoint != CollectionItemsEndpoint || call.ObservedAt.IsZero() {
			t.Fatal("call metadata missing:", scenario)
		}
		switch scenario {
		case "success":
			if err != nil || len(page.Items) != 1 || page.HasMore {
				t.Fatal("capture failed", err, page)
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
			if !errors.As(err, &failure) || failure.Code != "COLLECTION_ITEMS_DECODE_UNAVAILABLE" {
				t.Fatal("decode kind wrong", scenario, err)
			}
		}
		if strings.Contains(fmt.Sprintf("%#v", client), "synthetic_key") {
			t.Fatal("client debug output leaked key")
		}
	}
}

func FuzzCollectionItemsPage(f *testing.F) {
	f.Add(syntheticWirePage([]string{syntheticRow(0, "0")}, "null"))
	f.Add(syntheticWirePage(nil, "3"))
	f.Add([]byte(`{}`))
	f.Add([]byte(`{"nft_items":[{"address":"PRIVATE_SECRET","index":1}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 65536 {
			t.Skip()
		}
		page, err := DecodeCollectionItemsPage(data, collectionAddress(), 0, 5)
		if err == nil && page.Validate() != nil {
			t.Fatal("invalid page accepted")
		}
		if err == nil {
			encoded, _ := json.Marshal(page)
			if strings.Contains(string(encoded), "PRIVATE_SECRET") {
				t.Fatal("private field retained")
			}
			var round CollectionPage
			if json.Unmarshal(encoded, &round) != nil {
				t.Fatal("accepted page does not round-trip closed")
			}
		}
	})
}

func TestCollectionItemsClientRejectsInvalidParamsWithoutNetwork(t *testing.T) {
	client, _ := NewClient("synthetic_key_for_tests_only")
	client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid/cancelled request reached network")
		return nil, ErrInvalid
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := client.CaptureCollectionItemsPage(ctx, collectionAddress(), 0, 5); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel ignored", err)
	}
	for _, params := range []struct {
		collection string
		offset     int
		limit      int
	}{{"bad", 0, 5}, {collectionAddress(), -1, 5}, {collectionAddress(), 0, 0}, {collectionAddress(), 0, MaxCollectionItemsLimit + 1}} {
		if _, _, err := client.CaptureCollectionItemsPage(t.Context(), params.collection, params.offset, params.limit); err != ErrInvalid {
			t.Fatal("invalid params accepted", params, err)
		}
	}
}
