package tonapi

import (
	"context"
	"encoding/base64"
	"encoding/hex"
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

func binding() Binding {
	return Binding{"0:" + strings.Repeat("a", 64), "57896044618658097711785492504343953926634992332820282019728792003956564819969", "0:" + strings.Repeat("b", 64)}
}
func parentBOC() []byte {
	// Independent bit writer for addr_std$10, no anycast, wc=0, account 0xbb*32.
	cell := make([]byte, 36)
	cell[1] = 67
	position := 0
	write := func(value uint64, width int) {
		for bit := width - 1; bit >= 0; bit-- {
			if value&(1<<bit) != 0 {
				cell[2+position/8] |= 1 << uint(7-position%8)
			}
			position++
		}
	}
	write(2, 2)
	write(0, 1)
	write(0, 8)
	for range 32 {
		write(0xbb, 8)
	}
	write(1, 1)
	return append([]byte{0xb5, 0xee, 0x9c, 0x72, 1, 1, 1, 1, 0, 36, 0}, cell...)
}
func wire(encoded bool) []byte {
	cell := hex.EncodeToString(parentBOC())
	if encoded {
		cell = base64.StdEncoding.EncodeToString(parentBOC())
	}
	data, _ := json.Marshal(map[string]any{"success": true, "exit_code": 0, "stack": []any{map[string]any{"type": "num", "num": "-0x1"}, map[string]any{"type": "num", "num": binding().ExpectedIndex}, map[string]any{"type": "cell", "cell": cell}, map[string]any{"PRIVATE_SECRET": "owner must never be decoded"}, "PRIVATE_SECRET_CONTENT"}, "decoded": map[string]any{"owner": "PRIVATE_SECRET"}})
	return data
}
func fixture(t testing.TB, name string) Bundle {
	t.Helper()
	data, err := os.ReadFile("../../tests/fixtures/tonapi-nft-getter/" + name + ".json")
	var b Bundle
	if err != nil || json.Unmarshal(data, &b) != nil {
		t.Fatal("invalid synthetic fixture", name)
	}
	return b
}

func TestNFTGetterPreservesFullIndexParentAndOmitsPrivateSlots(t *testing.T) {
	for _, encoded := range []bool{false, true} {
		s, err := DecodeNFTData(wire(encoded))
		if err != nil || !*s.Initialized || *s.Index != binding().ExpectedIndex || *s.CollectionAddress != binding().ExpectedCollection {
			t.Fatal("getter facts lost precision/binding", err)
		}
		data, _ := json.Marshal(s)
		for _, key := range []string{"PRIVATE_SECRET", "owner", "content", "stack", "decoded", "cell"} {
			if strings.Contains(string(data), key) {
				t.Fatal("private/raw fields retained")
			}
		}
	}
	for _, name := range []string{"matched", "zero", "failed", "not_initialized", "parent_none", "index_mismatch", "parent_mismatch"} {
		if fixture(t, name).Validate() != nil {
			t.Fatal("fixture rejected")
		}
	}
	failure := []byte(`{"success":false,"exit_code":32,"stack":[{"owner":"PRIVATE_SECRET"}],"decoded":"PRIVATE_SECRET"}`)
	s, err := DecodeNFTData(failure)
	if err != nil || s.Index != nil || s.Initialized != nil || s.CollectionAddress != nil {
		t.Fatal("failure fabricated facts")
	}
}
func TestMalformedGetterRejectsLossyBoundsFlagsAddressAndAmbiguity(t *testing.T) {
	for _, pair := range [][2]string{
		{`"success":true`, `"success":false`}, {`"success":true`, `"Success":true`}, {`"exit_code":0`, `"exit_code":0,"exit_code":0`},
		{binding().ExpectedIndex, "115792089237316195423570985008687907853269984665640564039457584007913129639936"},
		{binding().ExpectedIndex, "-1"}, {`"num":"-0x1"`, `"num":"1"`}, {`"type":"num"`, `"type":"cell"`},
		{hex.EncodeToString(parentBOC()), "PRIVATE_SECRET_INVALID_BOC"},
	} {
		if _, err := DecodeNFTData([]byte(strings.Replace(string(wire(false)), pair[0], pair[1], 1))); err == nil {
			t.Fatal("malformed getter accepted")
		}
	}
	for _, data := range [][]byte{[]byte(`{}`), []byte(`{"success":true,"exit_code":0,"stack":[]}`), append(wire(false), '{')} {
		if _, err := DecodeNFTData(data); err == nil {
			t.Fatal("missing/ambiguous reply accepted")
		}
	}
	for _, value := range []string{"invalid", "00:" + strings.Repeat("a", 64), "0:" + strings.Repeat("A", 64)} {
		b := binding()
		b.NFTAddress = value
		if b.Validate() == nil {
			t.Fatal("noncanonical address accepted")
		}
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type cancelReader struct {
	reader io.Reader
	cancel context.CancelFunc
}

func (r cancelReader) Read(data []byte) (int, error) {
	n, err := r.reader.Read(data)
	r.cancel()
	return n, err
}
func TestClientMakesOneFixedOriginReadAndNeverRetriesOrLeaksErrors(t *testing.T) {
	for _, scenario := range []string{"success", "rate", "redirect", "malformed", "cancel"} {
		client, _ := NewClient("synthetic_key_for_tests_only")
		client.now = func() time.Time { return time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC) }
		ctx, cancel := context.WithCancel(t.Context())
		calls := 0
		client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.URL.Scheme != "https" || r.URL.Host != "tonapi.io" || r.URL.Path != "/v2/blockchain/accounts/"+binding().NFTAddress+"/methods/get_nft_data" || r.URL.RawQuery != "" || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer synthetic_key_for_tests_only" || r.Header.Get("X-API-Key") != "" {
				t.Fatal("request escaped its exact method/account/origin")
			}
			status, data := 200, wire(false)
			if scenario == "rate" {
				status, data = 429, []byte("PRIVATE_SECRET")
			}
			if scenario == "redirect" {
				status, data = 302, []byte("PRIVATE_SECRET")
			}
			if scenario == "malformed" {
				data = []byte("PRIVATE_SECRET")
			}
			var reader io.Reader = strings.NewReader(string(data))
			if scenario == "cancel" {
				reader = cancelReader{reader, cancel}
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(reader), Header: http.Header{"Location": []string{"https://untrusted.example/"}}}, nil
		})
		b, err := client.CaptureNFTData(ctx, binding())
		cancel()
		if calls != 1 {
			t.Fatal("request retried/redirected")
		}
		if scenario == "success" {
			if err != nil || b.Facts.Status != "matched" || b.Facts.ChainVerified {
				t.Fatal("capture failed or claims proof", err)
			}
		} else if scenario == "cancel" {
			if !errors.Is(err, context.Canceled) {
				t.Fatal("cancel ignored")
			}
		} else {
			var failure *RequestError
			if !errors.As(err, &failure) || strings.Contains(err.Error(), "PRIVATE_SECRET") || b.SchemaVersion != 0 {
				t.Fatal("unsafe failure")
			}
		}
		if strings.Contains(fmt.Sprintf("%#v", client), "synthetic_key") {
			t.Fatal("client debug output leaked key")
		}
	}
	client, _ := NewClient("synthetic_key_for_tests_only")
	client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid/cancelled request reached network")
		return nil, ErrInvalid
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.CaptureNFTData(ctx, binding()); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel ignored")
	}
	b := binding()
	b.ExpectedIndex = "-1"
	if _, err := client.CaptureNFTData(t.Context(), b); err != ErrInvalid {
		t.Fatal("invalid context accepted")
	}
}
func TestRehashedSemanticPrivateAndProofTamperingFails(t *testing.T) {
	for _, scenario := range []string{"proof", "facts", "clock", "endpoint", "index", "binding", "failure", "hash"} {
		b := fixture(t, "matched")
		switch scenario {
		case "proof":
			b.Facts.ChainVerified = true
		case "facts":
			b.Facts.Status = "mismatch"
		case "clock":
			b.Snapshot.Call.ObservedAt = time.Time{}
		case "endpoint":
			b.Snapshot.Call.Endpoint = "/v2/nfts/example"
		case "index":
			v := "-1"
			b.Snapshot.State.Index = &v
		case "binding":
			b.Snapshot.Binding.ExpectedIndex = "0"
		case "failure":
			b.Snapshot.State.ExitCode = 32
		case "hash":
			b.SnapshotHash = strings.Repeat("0", 64)
		}
		if scenario != "hash" {
			b.SnapshotHash = snapshotHash(b.Snapshot)
		}
		if b.Validate() == nil {
			t.Fatal("rehashed tampering accepted", scenario)
		}
	}
	base, _ := json.Marshal(fixture(t, "matched"))
	for _, pair := range [][2]string{{`"state":{`, `"state":{"owner":"PRIVATE_SECRET",`}, {`"binding":{`, `"binding":{"decoded":"PRIVATE_SECRET",`}, {`"index":`, `"Index":`}, {`"chain_verified":false`, `"chain_verified":false,"chain_verified":false`}} {
		var b Bundle
		if json.Unmarshal([]byte(strings.Replace(string(base), pair[0], pair[1], 1)), &b) == nil {
			t.Fatal("private/aliased/duplicate input accepted")
		}
	}
}
func BenchmarkDecodeNFTData(b *testing.B) {
	data := wire(false)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := DecodeNFTData(data); err != nil {
			b.Fatal(err)
		}
	}
}
func FuzzNFTData(f *testing.F) {
	f.Add(wire(false))
	f.Add(wire(true))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 65536 {
			t.Skip()
		}
		s, err := DecodeNFTData(data)
		if err == nil && s.Validate() != nil {
			t.Fatal("invalid state accepted")
		}
	})
}
