package toncenter

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func boundAuctionWire(t testing.TB, exit int32) []byte {
	t.Helper()
	var wire map[string]any
	_ = json.Unmarshal(auctionGetterWire(), &wire)
	result := wire["result"].(map[string]any)
	result["block_id"] = codeFixture(t, "matched_library").Snapshot.AccountCode.Block
	result["exit_code"] = exit
	result["last_transaction_id"] = "PRIVATE_SECRET"
	if !getterSucceeded(exit) {
		result["stack"] = []any{"PRIVATE_SECRET"}
	}
	data, _ := json.Marshal(wire)
	return data
}

func auctionCaptureFixture(t testing.TB, name string) AuctionCaptureBundle {
	t.Helper()
	data, err := os.ReadFile("../../tests/fixtures/ton-auction-capture/" + name + ".json")
	var b AuctionCaptureBundle
	if err != nil || json.Unmarshal(data, &b) != nil {
		t.Fatal("invalid synthetic auction capture", name)
	}
	return b
}

func TestBoundAuctionGetterRequiresBlockAndDropsPrivateStackAndTransactions(t *testing.T) {
	code := codeFixture(t, "matched_library")
	for _, exit := range []int32{0, 1, 219, 333} {
		getter, err := DecodeBoundAuctionGetter(boundAuctionWire(t, exit), code)
		if err != nil || getter.State.ExitCode != exit {
			t.Fatal("bound getter decode failed", err)
		}
		if getterSucceeded(exit) {
			if *getter.State.Bid != "9007199254740993" || *getter.State.MinBid != "1329227995784915872903807060280344575" || *getter.State.EndTimeUnix != 4294967295 {
				t.Fatal("source precision/sentinels lost")
			}
		} else if getter.State.Bid != nil || getter.State.MinBid != nil || getter.State.BidTS != nil || getter.State.EndTimeUnix != nil {
			t.Fatal("failure fabricated numeric values")
		}
		data, _ := json.Marshal(getter)
		for _, forbidden := range []string{"PRIVATE_SECRET", "stack", "bidder", "last_transaction", "raw_state"} {
			if strings.Contains(string(data), forbidden) {
				t.Fatal("private/raw getter fields persisted")
			}
		}
	}
	for _, pair := range [][2]string{
		{`"seqno":100`, `"seqno":101`}, {`"workchain":-1`, `"workchain":0`},
		{strings.Repeat("f", 64), strings.Repeat("a", 64)},
		{`"shard":"-9223372036854775808"`, `"shard":"1"`},
		{`"block_id":`, `"Block_id":`}, {`"block_id":`, `"missing_block":`},
		{`"seqno":100`, `"seqno":100,"seqno":100`},
		{`"exit_code":0`, `"exit_code":0,"exit_code":0`},
	} {
		wire := strings.Replace(string(boundAuctionWire(t, 0)), pair[0], pair[1], 1)
		if _, err := DecodeBoundAuctionGetter([]byte(wire), code); err == nil {
			t.Fatal("unbound/ambiguous getter accepted")
		}
	}
	if _, err := DecodeBoundAuctionGetter(boundAuctionWire(t, 0), codeFixture(t, "unrecognized")); err == nil {
		t.Fatal("unrecognized code accepted as a getter reference")
	}
	fileHash := strings.Repeat("0", 64)
	code.Snapshot.AccountCode.Block.FileHash = &fileHash
	code, _ = NewCodeBundle(code.Snapshot, code.Dataset)
	wire := strings.Replace(string(boundAuctionWire(t, 0)), `"file_hash":null`, `"file_hash":"`+strings.Repeat("1", 64)+`"`, 1)
	if _, err := DecodeBoundAuctionGetter([]byte(wire), code); err == nil {
		t.Fatal("contradictory block file hashes accepted")
	}
}

func TestCaptureAuctionGetterHasTwoOrThreeFixedReadsAndNoFallback(t *testing.T) {
	for _, scenario := range []string{"observed", "no_auction", "failed", "unrecognized", "inactive", "missing_suspension", "mismatch", "http", "malformed", "cancel_read"} {
		t.Run(scenario, func(t *testing.T) {
			client, _ := NewClient("synthetic_key_for_tests_only")
			client.now = func() time.Time { return time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC) }
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Scheme != "https" || r.URL.Host != "toncenter.com" || r.URL.RawQuery != "" || r.Header.Get("X-API-Key") != "synthetic_key_for_tests_only" {
					t.Fatal("capture escaped fixed source")
				}
				status := 200
				wire := `{"last":{"workchain":-1,"seqno":100,"root_hash":"` + strings.Repeat("f", 64) + `"}}`
				switch calls {
				case 1:
					if r.Method != "GET" || r.URL.Path != membershipHeadEndpoint {
						t.Fatal("unexpected head read")
					}
				case 2:
					if r.Method != "POST" || r.URL.Path != accountCodeEndpoint {
						t.Fatal("unexpected code read")
					}
					wire = codeWire(t)
					if scenario == "inactive" {
						wire = strings.Replace(wire, `"state":"active"`, `"state":"frozen"`, 1)
					}
					if scenario == "missing_suspension" {
						wire = strings.Replace(wire, `"suspended":false`, `"suspended":null`, 1)
					}
					if scenario == "unrecognized" {
						var raw map[string]any
						_ = json.Unmarshal([]byte(wire), &raw)
						raw["result"].(map[string]any)["code"] = codeVectors(t)[0].BOC
						b, _ := json.Marshal(raw)
						wire = string(b)
					}
				case 3:
					if r.Method != "POST" || r.URL.Path != getterEndpoint {
						t.Fatal("unexpected getter read")
					}
					var body map[string]any
					data, _ := io.ReadAll(r.Body)
					if json.Unmarshal(data, &body) != nil || len(body) != 4 || body["address"] != nftAddress() || body["method"] != "get_telemint_auction_state" || body["seqno"] != float64(100) || body["stack"] == nil || len(body["stack"].([]any)) != 0 {
						t.Fatal("getter request lost exact account/height/ABI binding")
					}
					exit := int32(0)
					if scenario == "no_auction" {
						exit = 219
					}
					if scenario == "failed" {
						exit = 333
					}
					wire = string(boundAuctionWire(t, exit))
					if scenario == "mismatch" {
						wire = strings.Replace(wire, `"seqno":100`, `"seqno":101`, 1)
					}
					if scenario == "http" {
						status, wire = 429, "PRIVATE_SECRET"
					}
					if scenario == "malformed" {
						wire = "PRIVATE_SECRET"
					}
				default:
					t.Fatal("capture retried or added enrichment")
				}
				var reader io.Reader = strings.NewReader(wire)
				if scenario == "cancel_read" && calls == 3 {
					reader = auctionCancelReader{reader, cancel}
				}
				return &http.Response{StatusCode: status, Body: io.NopCloser(reader), Header: make(http.Header)}, nil
			})
			b, err := client.CaptureAuctionGetter(ctx, nftAddress())
			skipped := scenario == "unrecognized" || scenario == "inactive" || scenario == "missing_suspension"
			want := 3
			if skipped {
				want = 2
			}
			if calls != want {
				t.Fatal("unexpected source request count", calls)
			}
			switch scenario {
			case "mismatch", "http", "malformed":
				var failure *APIError
				if !errors.As(err, &failure) || b.SchemaVersion != 0 || strings.Contains(err.Error(), "PRIVATE_SECRET") {
					t.Fatal("unsafe failure or fallback sample")
				}
			case "cancel_read":
				if !errors.Is(err, context.Canceled) || b.SchemaVersion != 0 {
					t.Fatal("cancelled capture returned a sample")
				}
			default:
				if err != nil || b.Validate() != nil || b.Facts.DeploymentVerified || b.Facts.Outcome != "unavailable" || b.Dataset != "recorded-ton-auction-capture-v1" || (b.Snapshot.Getter == nil) != skipped {
					t.Fatal("invalid captured facts", err)
				}
			}
		})
	}
	client, _ := NewClient("synthetic_key_for_tests_only")
	client.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid/cancelled capture reached source")
		return nil, ErrInvalid
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.CaptureAuctionGetter(ctx, nftAddress()); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel ignored")
	}
	if _, err := client.CaptureAuctionGetter(t.Context(), "invalid"); err != ErrInvalid {
		t.Fatal("invalid address accepted")
	}
}

func TestAuctionCaptureReplayRejectsRehashedSemanticAndPrivacyTampering(t *testing.T) {
	for _, name := range []string{"observed", "zero", "no_auction", "failed", "unrecognized", "inactive", "suspended", "missing_code", "missing_suspension"} {
		if auctionCaptureFixture(t, name).Validate() != nil {
			t.Fatal("fixture cannot replay", name)
		}
	}
	for _, scenario := range []string{"block", "file", "clock", "endpoint", "calls", "proof", "outcome", "reason", "dataset", "no_getter", "unexpected_getter", "overflow", "negative_time", "nan_time"} {
		b := auctionCaptureFixture(t, "observed")
		s := &b.Snapshot
		switch scenario {
		case "block":
			s.Getter.Block.Seqno++
		case "file":
			a, c := strings.Repeat("a", 64), strings.Repeat("c", 64)
			s.Code.Snapshot.AccountCode.Block.FileHash, s.Getter.Block.FileHash = &a, &c
			s.Code.SnapshotHash = codeSnapshotHash(s.Code.Snapshot)
		case "clock":
			s.Calls[0].ObservedAt = s.Calls[0].ObservedAt.Add(-time.Second)
		case "endpoint":
			s.Calls[0].Endpoint = "/api/v2/getAddressInformation"
		case "calls":
			s.Calls = append(s.Calls, s.Calls[0])
		case "proof":
			b.Facts.DeploymentVerified = true
		case "outcome":
			b.Facts.Outcome = "sold"
		case "reason":
			b.Facts.Reason = "no_auction_reported"
		case "dataset":
			b.Dataset = "recorded-ton-auction-capture-v1"
		case "no_getter":
			s.Getter = nil
		case "unexpected_getter":
			s.Code = codeFixture(t, "unrecognized")
		case "overflow":
			amount := "1329227995784915872903807060280344576"
			s.Getter.State.Bid = &amount
		case "negative_time":
			s.Calls[0].ElapsedMS = -1
		case "nan_time":
			s.Calls[0].ElapsedMS = math.NaN()
		}
		b.SnapshotHash = auctionCaptureHash(*s)
		if b.Validate() == nil {
			t.Fatal("rehashed semantic tampering accepted", scenario)
		}
	}
	base, _ := json.Marshal(auctionCaptureFixture(t, "observed"))
	for _, pair := range [][2]string{{`"getter":{`, `"getter":{"bidder":"PRIVATE_SECRET",`}, {`"state":{`, `"state":{"stack":"PRIVATE_SECRET",`}, {`"calls":[`, `"Calls":[`}, {`"deployment_verified":false`, `"deployment_verified":false,"deployment_verified":false`}} {
		var b AuctionCaptureBundle
		if json.Unmarshal([]byte(strings.Replace(string(base), pair[0], pair[1], 1)), &b) == nil {
			t.Fatal("private/aliased/duplicate field accepted")
		}
	}
}

func BenchmarkDecodeBoundAuctionGetter(b *testing.B) {
	code, wire := codeFixture(b, "matched_library"), boundAuctionWire(b, 0)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := DecodeBoundAuctionGetter(wire, code); err != nil {
			b.Fatal(err)
		}
	}
}

func FuzzBoundAuctionGetter(f *testing.F) {
	code := codeFixture(f, "matched_library")
	f.Add(boundAuctionWire(f, 0))
	f.Add(boundAuctionWire(f, 219))
	f.Add([]byte(`{}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 65536 {
			t.Skip()
		}
		g, err := DecodeBoundAuctionGetter(data, code)
		if err == nil && (!g.Block.matches(code.Snapshot.Head) || g.State.Validate() != nil) {
			t.Fatal("accepted invalid getter")
		}
	})
}
