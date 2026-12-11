package toncenter

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func codeHead() Head { return Head{-1, 100, strings.Repeat("f", 64)} }
func codeWire(t testing.TB) string {
	t.Helper()
	var encoded string
	for _, v := range codeVectors(t) {
		if v.Name == "library_reference_idx0_crc0" {
			encoded = v.BOC
		}
	}
	data, _ := json.Marshal(map[string]any{"ok": true, "result": map[string]any{"state": "active", "suspended": false, "code": encoded, "data": map[string]any{"bidder": "PRIVATE_SECRET", "owner": "PRIVATE_SECRET"}, "balance": "PRIVATE_SECRET", "last_transaction_id": "PRIVATE_SECRET", "block_id": map[string]any{"workchain": -1, "shard": "-9223372036854775808", "seqno": 100, "root_hash": strings.Repeat("f", 64), "file_hash": nil}}})
	return string(data)
}
func codeFixture(t testing.TB, name string) CodeBundle {
	t.Helper()
	data, err := os.ReadFile("../../tests/fixtures/toncenter-code/" + name + ".json")
	var b CodeBundle
	if err != nil || json.Unmarshal(data, &b) != nil {
		t.Fatal("invalid synthetic code fixture", name)
	}
	return b
}

func TestAccountCodeDropsStorageAndDistinguishesReferenceFromLibraryHash(t *testing.T) {
	a, err := DecodeAccountCode([]byte(codeWire(t)), codeHead())
	if err != nil || a.Code == nil || a.Reference == nil || a.Reference.Contract != "TelegramGiftNftItem" || a.Code.CodeHash != "8b711e6809672c0335dc61d1da1dcc4059c973248af707bd586245085ea70b32" || a.Code.RootLibraryHash == nil || a.Code.CodeHash == *a.Code.RootLibraryHash {
		t.Fatal("public code hash/reference selection failed", err)
	}
	data, _ := json.Marshal(a)
	for _, key := range []string{"PRIVATE_SECRET", "owner", "bidder", "balance", "last_transaction", "\"data\"", "\"boc\"", "\"bytes\""} {
		if strings.Contains(string(data), key) {
			t.Fatal("account storage or raw code was retained")
		}
	}
	for _, name := range []string{"matched_library", "unrecognized", "inactive", "suspended", "missing_code", "missing_suspension"} {
		b := codeFixture(t, name)
		wire, _ := json.Marshal(b)
		var replay CodeBundle
		if json.Unmarshal(wire, &replay) != nil || b.Facts.DeploymentVerified || b.Facts.Outcome != "unavailable" {
			t.Fatal("replay fabricated deployment/lifecycle proof")
		}
	}
}

func TestAccountCodeRequiresExactRequestedMasterchainBlock(t *testing.T) {
	for _, pair := range [][2]string{
		{`"seqno":100`, `"seqno":99`}, {`"workchain":-1`, `"workchain":0`},
		{`"shard":"-9223372036854775808"`, `"shard":"1"`},
		{strings.Repeat("f", 64), strings.Repeat("a", 64)},
		{`"suspended":false`, `"Suspended":false`}, {`"suspended":false`, `"suspended":false,"suspended":false`},
		{`"state":"active"`, `"state":"unsupported"`}, {`"ok":true`, `"ok":false`},
	} {
		if _, err := DecodeAccountCode([]byte(strings.Replace(codeWire(t), pair[0], pair[1], 1)), codeHead()); err == nil {
			t.Fatal("unbound/malformed account code accepted")
		}
	}
	for _, replacement := range []string{`"suspended":null`, `"suspended":true`} {
		var root map[string]any
		_ = json.Unmarshal([]byte(codeWire(t)), &root)
		state := root["result"].(map[string]any)
		state["code"] = "PRIVATE_SECRET_INVALID_CODE"
		wire, _ := json.Marshal(root)
		wire = []byte(strings.Replace(string(wire), `"suspended":false`, replacement, 1))
		a, err := DecodeAccountCode(wire, codeHead())
		if err != nil || a.Code != nil || a.Reference != nil {
			t.Fatal("missing/suspended state was promoted to decoded code")
		}
	}
}

func TestFriendlyAddressVectors(t *testing.T) {
	// First vector is the catalog known FixpriceSaleV3R3 address in both forms.
	for raw, want := range map[string]string{
		"0:949fe5fd5217b5124351847193f89c74cb9457e678fb301f568078bb734e3060": "EQCUn-X9Uhe1EkNRhHGT-Jx0y5RX5nj7MB9WgHi7c04wYNZw",
		"0:" + strings.Repeat("a", 64):                                       "EQCqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqseb",
		"-1:" + strings.Repeat("a", 64):                                      "Ef-qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqjjT",
	} {
		got, err := friendlyAddress(raw)
		if err != nil || got != want {
			t.Errorf("friendlyAddress(%q) = %q err=%v, want %q", raw, got, err, want)
		}
	}
	if _, err := friendlyAddress("EQCUn-X9Uhe1EkNRhHGT-Jx0y5RX5nj7MB9WgHi7c04wYNZw"); err == nil {
		t.Fatal("friendly input accepted as canonical raw")
	}
}

func TestCaptureCodeHasExactlyTwoBoundedReadsAndNoFallback(t *testing.T) {
	client, _ := NewClient("synthetic_key_for_tests_only")
	client.now = func() time.Time { return time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC) }
	for _, scenario := range []string{"success", "mismatch", "head_missing", "http", "cancel_read"} {
		calls := 0
		ctx, cancel := context.WithCancel(t.Context())
		client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Scheme != "https" || r.URL.Host != "toncenter.com" || r.Header.Get("X-API-Key") != "synthetic_key_for_tests_only" {
				t.Fatal("code sample escaped fixed provider")
			}
			status, wire := 200, `{"last":{"workchain":-1,"seqno":100,"root_hash":"`+strings.Repeat("f", 64)+`"}}`
			if calls == 1 {
				if r.Method != "GET" || r.URL.Path != membershipHeadEndpoint || r.URL.RawQuery != "" {
					t.Fatal("unexpected head request")
				}
				if scenario == "head_missing" {
					wire = `{"last":null}`
				}
			} else {
				if r.Method != "POST" || r.URL.Path != accountCodeEndpoint || r.URL.RawQuery != "" {
					t.Fatal("unexpected code request")
				}
				var request map[string]any
				body, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(body, &request)
				if len(request) != 2 || request["address"] != "EQCqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqseb" || request["seqno"] != float64(100) {
					t.Fatal("missing exact account/height request context")
				}
				wire = codeWire(t)
				if scenario == "mismatch" {
					wire = strings.Replace(wire, `"seqno":100`, `"seqno":101`, 1)
				}
				if scenario == "http" {
					status = 429
					wire = "PRIVATE_SECRET"
				}
			}
			var reader io.Reader = strings.NewReader(wire)
			if scenario == "cancel_read" && calls == 2 {
				reader = auctionCancelReader{reader, cancel}
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(reader), Header: make(http.Header)}, nil
		})
		b, err := client.CaptureCode(ctx, nftAddress())
		cancel()
		if calls != 2 && !(scenario == "head_missing" && calls == 1) {
			t.Fatal("code sample retried or added enrichment calls")
		}
		if scenario == "success" {
			if err != nil || b.Facts.Status != "catalog_matched" || b.Facts.DeploymentVerified || b.Dataset != "recorded-toncenter-code-v1" {
				t.Fatal("code capture failed or invented proof", err)
			}
		} else if scenario == "cancel_read" {
			if !errors.Is(err, context.Canceled) || b.SchemaVersion != 0 {
				t.Fatal("cancelled read published a sample")
			}
		} else {
			var failure *APIError
			if !errors.As(err, &failure) || b.SchemaVersion != 0 || strings.Contains(err.Error(), "PRIVATE_SECRET") {
				t.Fatal("source failure leaked raw data or a sample")
			}
		}
	}
	client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid/cancelled code request reached source")
		return nil, ErrInvalid
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.CaptureCode(ctx, nftAddress()); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel ignored")
	}
	if _, err := client.CaptureCode(t.Context(), "invalid"); err != ErrInvalid {
		t.Fatal("invalid account accepted")
	}
}

func TestCodeReplayRejectsPrivateFieldsAndRehashedBlockTampering(t *testing.T) {
	base, _ := json.Marshal(codeFixture(t, "matched_library"))
	for _, scenario := range []string{"private", "storage", "missing", "hash", "block", "account", "calls", "proof", "outcome", "reference", "library"} {
		var wire map[string]any
		_ = json.Unmarshal(base, &wire)
		s := wire["snapshot"].(map[string]any)
		a := s["account_code"].(map[string]any)
		switch scenario {
		case "private":
			wire["bidder"] = "PRIVATE_SECRET"
		case "storage":
			a["data"] = "PRIVATE_SECRET"
		case "missing":
			delete(a, "suspended")
		case "hash":
			wire["snapshot_sha256"] = strings.Repeat("0", 64)
		case "block":
			a["block"].(map[string]any)["seqno"] = 101
		case "account":
			s["account"] = "invalid"
		case "calls":
			s["calls"].([]any)[1].(map[string]any)["endpoint"] = "/other"
		case "proof":
			wire["facts"].(map[string]any)["deployment_verified"] = true
		case "outcome":
			wire["facts"].(map[string]any)["outcome"] = "sold"
		case "reference":
			a["reference"].(map[string]any)["code_hash"] = telemintCatalogHash
		case "library":
			a["code"].(map[string]any)["cell_count"] = 2
		}
		if scenario == "block" || scenario == "account" || scenario == "calls" {
			part, _ := json.Marshal(s)
			var changed CodeSnapshot
			if json.Unmarshal(part, &changed) != nil {
				t.Fatal("semantic test setup failed")
			}
			wire["snapshot_sha256"] = codeSnapshotHash(changed)
		}
		data, _ := json.Marshal(wire)
		var b CodeBundle
		if json.Unmarshal(data, &b) == nil {
			t.Fatal("tampered/private code sample accepted", scenario)
		}
	}
}
