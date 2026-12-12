package scheduler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/completeness"
	"github.com/lochin-app/lochin/libs/sources"
	"github.com/lochin-app/lochin/libs/tonapi"
)

const (
	enumGiftID      = "5000000000000000007"
	enumCollection  = "0:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	enumForeignColl = "0:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	enumTotalItems  = 5
)

func enumItemAddress(n int) string { return fmt.Sprintf("0:%064x", n+1) }

// enumRow builds one recorded-shape TonAPI collection item row. The
// poison fields stand in for owner/preview/metadata/sale payloads the
// decoder must ignore by omission; no live payload is claimed.
func enumRow(n int, index string, collection string) string {
	return fmt.Sprintf(`{"address":%q,"index":%s,"collection":{"address":%q,"owner":"PRIVATE_SECRET"},"owner":{"address":"PRIVATE_SECRET"},"preview":{"description":"PRIVATE_SECRET"},"metadata":{"sender":"PRIVATE_SECRET","recipient":"PRIVATE_SECRET","message":"PRIVATE_SECRET"},"sale":{"price_native":"PRIVATE_SECRET"}}`,
		enumItemAddress(n), index, collection)
}

type enumFakeServer struct {
	srv   *httptest.Server
	calls int
	mode  string
}

// newEnumFakeServer serves recorded-shape collection-items pages on
// loopback only (httptest). Modes: paged (5 items), foreign,
// duplicate-in-page, duplicate-across-pages.
func newEnumFakeServer(t *testing.T, mode string) *enumFakeServer {
	t.Helper()
	f := &enumFakeServer{mode: mode}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls++
		if r.URL.Path != "/v2/nfts/collections/"+enumCollection+"/items" {
			t.Errorf("unexpected enumeration path: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		indexFor := func(n int) string {
			if n == 3 {
				return "null" // provider did not report an index: stays null
			}
			return strconv.Itoa(n)
		}
		var rows []string
		switch f.mode {
		case "foreign":
			rows = []string{enumRow(0, "0", enumForeignColl)}
		case "duplicate-in-page":
			rows = []string{enumRow(0, "0", enumCollection), enumRow(0, "1", enumCollection)}
		case "duplicate-across-pages":
			if offset == 0 {
				rows = []string{enumRow(0, "0", enumCollection), enumRow(1, "1", enumCollection)}
			} else {
				// Repeat page 1's first address under a new index.
				rows = []string{enumRow(0, "99", enumCollection), enumRow(2, "2", enumCollection)}
			}
		default: // paged
			for n := offset; n < offset+limit && n < enumTotalItems; n++ {
				rows = append(rows, enumRow(n, indexFor(n), enumCollection))
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(fmt.Sprintf(`{"nft_items":[%s],"total":null}`, strings.Join(rows, ","))))
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func enumLiveSource(t *testing.T, fake *enumFakeServer) LiveTONSource {
	t.Helper()
	client, err := tonapi.NewClientWithLoopbackBaseURL("synthetic_key_for_tests_only", fake.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mapping, err := NewTONCollectionMappings([]TONCollectionMapping{
		{GiftID: enumGiftID, CollectionAddress: enumCollection},
	})
	if err != nil {
		t.Fatal(err)
	}
	return LiveTONSource{Fetcher: client, Mapping: mapping}
}

func enumPlannedSnapshot() Snapshot {
	return Snapshot{Collections: []completeness.Collection{
		{GiftID: enumGiftID, Issued: u32p(10), KnownNums: []uint32{1}},
	}}
}

func TestTONEnumerationPaginatesTerminatesAndCarriesNoPrice(t *testing.T) {
	fake := newEnumFakeServer(t, "paged")
	live := enumLiveSource(t, fake)
	ctx := context.Background()

	page, err := live.TONEnumerationPage(ctx, enumGiftID, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !page.HasMore || page.NextOffset == nil || *page.NextOffset != 2 || len(page.Items) != 2 ||
		page.GiftID != enumGiftID || page.CollectionAddress != enumCollection {
		t.Fatalf("first enumeration page wrong: %+v", page)
	}
	if *page.Items[0].Index != "0" || *page.Items[1].Index != "1" {
		t.Fatalf("indexes not preserved as int64 decimals: %+v", page.Items)
	}
	encoded, _ := json.Marshal(page)
	for _, poison := range []string{"PRIVATE_SECRET", "owner", "preview", "metadata", "sender", "recipient", "sale", "price"} {
		if strings.Contains(string(encoded), poison) {
			t.Fatalf("enumeration page retained %q: %s", poison, encoded)
		}
	}

	result, err := TONEnumerate(ctx, live, enumGiftID, 2, 10, 100)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Complete || result.Pages != 3 || len(result.Items) != enumTotalItems {
		t.Fatalf("enumeration termination wrong: complete=%v pages=%d items=%d", result.Complete, result.Pages, len(result.Items))
	}
	// The provider-null index stays null (never 0, never a num).
	if result.Items[3].Index != nil {
		t.Fatalf("null index fabricated: %+v", result.Items[3])
	}
	if result.Items[4].Address != enumItemAddress(4) || *result.Items[4].Index != "4" {
		t.Fatalf("final item wrong: %+v", result.Items[4])
	}
}

func TestTONEnumerateBoundsStopPartialWithoutError(t *testing.T) {
	fake := newEnumFakeServer(t, "paged")
	live := enumLiveSource(t, fake)
	ctx := context.Background()

	byPages, err := TONEnumerate(ctx, live, enumGiftID, 2, 1, 100)
	if err != nil || byPages.Complete || byPages.Pages != 1 || len(byPages.Items) != 2 {
		t.Fatalf("page-bound partial wrong: %+v err=%v", byPages, err)
	}
	byItems, err := TONEnumerate(ctx, live, enumGiftID, 2, 10, 3)
	if err != nil || byItems.Complete || byItems.Pages != 2 || len(byItems.Items) != 3 {
		t.Fatalf("item-bound partial wrong: %+v err=%v", byItems, err)
	}
}

func TestTONEnumerationSweepCountsWithoutEvents(t *testing.T) {
	fake := newEnumFakeServer(t, "paged")
	live := enumLiveSource(t, fake)
	sink := &MemorySink{}
	lim, _ := fakeClockLim(t, 1000)
	deps := Deps{
		Snapshots:      StaticSnapshot{Value: enumPlannedSnapshot()},
		TONEnumeration: live,
		Sink:           sink, Limiter: lim,
		Now: func() time.Time { return testNow },
	}
	report, err := SweepOnce(context.Background(), Config{PageSize: 2, MaxRPS: 1000}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tasks) != 1 {
		t.Fatalf("tasks = %+v", report.Tasks)
	}
	task := report.Tasks[0]
	if task.Kind != "ton" || task.Status != "ok" || !task.Enumeration || !task.Complete ||
		task.Pages != 3 || task.Observed != enumTotalItems ||
		task.EnumerationObserved != enumTotalItems || task.Events != 0 {
		t.Fatalf("enumeration task wrong: %+v", task)
	}
	if task.PriceAvailable == nil || *task.PriceAvailable {
		t.Fatalf("price availability must be explicit false: %+v", task.PriceAvailable)
	}
	if report.EnumerationObserved != enumTotalItems || report.EventsEmitted != 0 || len(sink.Events()) != 0 {
		t.Fatalf("membership must not create listing events: report=%+v sink=%d", report, len(sink.Events()))
	}
	if fake.calls != 3 {
		t.Fatalf("enumeration fetches = %d, want 3 pages", fake.calls)
	}
}

func TestTONEnumerationUnmappedCollectionSkippedNoFetch(t *testing.T) {
	fake := newEnumFakeServer(t, "paged")
	client, err := tonapi.NewClientWithLoopbackBaseURL("synthetic_key_for_tests_only", fake.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	// Mapping covers a different gift only: enumGiftID is unmapped.
	other, err := NewTONCollectionMappings([]TONCollectionMapping{
		{GiftID: tonGiftID, CollectionAddress: enumCollection},
	})
	if err != nil {
		t.Fatal(err)
	}
	live := LiveTONSource{Fetcher: client, Mapping: other}
	if _, err := live.TONEnumerationPage(context.Background(), enumGiftID, 0, 2); !errors.Is(err, ErrCollectionUnmapped) {
		t.Fatalf("unmapped page err = %v, want ErrCollectionUnmapped", err)
	}
	if fake.calls != 0 {
		t.Fatalf("unmapped gift caused %d fetches, want 0", fake.calls)
	}

	sink := &MemorySink{}
	lim, _ := fakeClockLim(t, 1000)
	deps := Deps{
		Snapshots:      StaticSnapshot{Value: enumPlannedSnapshot()},
		TONEnumeration: live,
		Sink:           sink, Limiter: lim,
		Now: func() time.Time { return testNow },
	}
	report, err := SweepOnce(context.Background(), Config{PageSize: 2, MaxRPS: 1000}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tasks) != 1 {
		t.Fatalf("tasks = %+v", report.Tasks)
	}
	task := report.Tasks[0]
	if task.Status != "skipped" || task.Error != ErrCollectionUnmapped.Error() ||
		task.EnumerationObserved != 0 || task.Events != 0 || len(sink.Events()) != 0 {
		t.Fatalf("unmapped task wrong: %+v", task)
	}
	if report.EnumerationSkipped != 1 || fake.calls != 0 {
		t.Fatalf("skipped accounting wrong: skipped=%d calls=%d", report.EnumerationSkipped, fake.calls)
	}
	if lim.Failures() != 0 {
		t.Fatalf("unmapped skip parked the limiter: failures=%d, want 0", lim.Failures())
	}
}

func TestTONPriceBearingLiveSweepFailsPriceUnavailable(t *testing.T) {
	fake := newEnumFakeServer(t, "paged")
	live := enumLiveSource(t, fake)
	ctx := context.Background()

	// Direct price-bearing page: statically unavailable, no fetch.
	if _, err := live.TONPage(ctx, enumGiftID, "", 2); !errors.Is(err, ErrResalePriceUnavailable) {
		t.Fatalf("TONPage err = %v, want ErrResalePriceUnavailable", err)
	}
	if fake.calls != 0 {
		t.Fatalf("price-unavailable path fetched %d pages, want 0", fake.calls)
	}

	previous := sources.Listing{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "ton", Provider: "toncenter", ObservedAt: testNow},
		GiftID: enumGiftID,
		Slug:   "EnumBloom-1", Num: 1, Market: "getgems", Currency: "GRAM", PriceNative: "1000000000",
		ListedAt: testNow.Add(-24 * time.Hour), PriceChangedAt: testNow.Add(-time.Hour),
	}
	sink := &MemorySink{}
	lim, _ := fakeClockLim(t, 1000)
	deps := Deps{
		Snapshots: StaticSnapshot{Value: Snapshot{
			PreviousTON: map[string][]sources.Listing{enumGiftID: {previous}},
		}},
		TON: live, Sink: sink, Limiter: lim,
		Now: func() time.Time { return testNow },
	}
	report, err := SweepOnce(ctx, Config{MaxRPS: 1000}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tasks) != 1 || report.Tasks[0].Status != "failed" ||
		!strings.Contains(report.Tasks[0].Error, ErrResalePriceUnavailable.Error()) ||
		len(sink.Events()) != 0 || fake.calls != 0 {
		t.Fatalf("price-bearing sweep must fail closed with no events/fetches: %+v calls=%d", report.Tasks, fake.calls)
	}
}

func TestTONEnumerationRejectsForeignAndDuplicates(t *testing.T) {
	ctx := context.Background()

	foreign := newEnumFakeServer(t, "foreign")
	live := enumLiveSource(t, foreign)
	if _, err := TONEnumerate(ctx, live, enumGiftID, 2, 10, 100); err == nil {
		t.Fatal("foreign-collection row accepted")
	}
	// Foreign rows are rejected by the tonapi decode, surfaced as
	// its safe RequestError kind.
	_, enumErr := TONEnumerate(ctx, live, enumGiftID, 2, 10, 100)
	var reqErr *tonapi.RequestError
	if !errors.As(enumErr, &reqErr) || reqErr.Code != "COLLECTION_ITEMS_DECODE_UNAVAILABLE" {
		t.Fatalf("foreign rejection kind wrong: %v", enumErr)
	}

	dupInPage := newEnumFakeServer(t, "duplicate-in-page")
	live2 := enumLiveSource(t, dupInPage)
	if _, err := TONEnumerate(ctx, live2, enumGiftID, 2, 10, 100); err == nil {
		t.Fatal("within-page duplicate address accepted")
	}

	dupAcross := newEnumFakeServer(t, "duplicate-across-pages")
	live3 := enumLiveSource(t, dupAcross)
	result, err := TONEnumerate(ctx, live3, enumGiftID, 2, 10, 100)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("cross-page duplicate err = %v, want ErrInvalid", err)
	}
	if len(result.Items) != 2 || result.Pages != 2 {
		t.Fatalf("partial counts before duplicate wrong: %+v", result)
	}
}

func TestTONCollectionMappingValidation(t *testing.T) {
	mapping, err := LoadTONCollectionMappingsJSON([]byte(
		`[{"gift_id":"` + enumGiftID + `","collection_address":"` + enumCollection + `"}]`))
	if err != nil || mapping.Len() != 1 {
		t.Fatalf("valid mapping rejected: %v len=%d", err, mapping.Len())
	}
	if addr, ok := mapping.CollectionForGift(enumGiftID); !ok || addr != enumCollection {
		t.Fatalf("CollectionForGift wrong: %q %v", addr, ok)
	}
	if gift, ok := mapping.GiftForCollection(enumCollection); !ok || gift != enumGiftID {
		t.Fatalf("GiftForCollection wrong: %q %v", gift, ok)
	}
	if _, ok := mapping.CollectionForGift(tonGiftID); ok {
		t.Fatal("unmapped gift claimed a collection")
	}

	bad := map[string]string{
		"duplicate gift":       `[{"gift_id":"` + enumGiftID + `","collection_address":"` + enumCollection + `"},{"gift_id":"` + enumGiftID + `","collection_address":"` + enumForeignColl + `"}]`,
		"duplicate collection": `[{"gift_id":"` + enumGiftID + `","collection_address":"` + enumCollection + `"},{"gift_id":"` + tonGiftID + `","collection_address":"` + enumCollection + `"}]`,
		"bad gift id":          `[{"gift_id":"0","collection_address":"` + enumCollection + `"}]`,
		"friendly address":     `[{"gift_id":"` + enumGiftID + `","collection_address":"EQCqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq"}]`,
		"unknown field":        `[{"gift_id":"` + enumGiftID + `","collection_address":"` + enumCollection + `","slug_prefix":"Guessed"}]`,
		"trailing data":        `[{"gift_id":"` + enumGiftID + `","collection_address":"` + enumCollection + `"}] {}`,
		"not an array":         `{"gift_id":"` + enumGiftID + `"}`,
	}
	for name, data := range bad {
		if _, err := LoadTONCollectionMappingsJSON([]byte(data)); err == nil {
			t.Fatal("invalid mapping accepted:", name)
		}
	}
	empty, err := LoadTONCollectionMappingsJSON([]byte(`[]`))
	if err != nil || empty.Len() != 0 {
		t.Fatal("empty mapping must load as zero mappings", err)
	}
	var zero TONCollectionMappings
	if _, ok := zero.CollectionForGift(enumGiftID); ok || zero.Len() != 0 {
		t.Fatal("zero mapping is not empty")
	}
}

// TestRecordedTonAPIFixturesCarryNoPriceEvidence encodes the search
// behind ErrResalePriceUnavailable: the in-repo recorded TonAPI
// fixtures carry no sale/price field in the item shape. If a future
// fixture gains one, this test fails and the price decision must be
// revisited with evidence instead of assumed here.
func TestRecordedTonAPIFixturesCarryNoPriceEvidence(t *testing.T) {
	files := []string{
		"../../tests/recorded/ton-nft-comparison/2026-12-05-ChillFlame-337.json",
		"../../tests/recorded/tonapi-onchain-share/2026-12-11-chillflame.json",
		"../../tests/recorded/tonapi-nft-getter/2026-12-05-ChillFlame-337.json",
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Skip("recorded fixture unavailable", path, err)
		}
		lowered := strings.ToLower(string(data))
		for _, key := range []string{`"sale"`, `"price"`, `"full_price"`, `"resale"`, `"price_native"`} {
			if strings.Contains(lowered, key) {
				t.Fatalf("recorded TonAPI fixture %s gained %s — price evidence changed, revisit ErrResalePriceUnavailable", path, key)
			}
		}
	}
}

func TestLiveTONZeroValueEnumerationMissingEndpoint(t *testing.T) {
	live := LiveTONSource{}
	if _, err := live.TONEnumerationPage(context.Background(), enumGiftID, 0, 2); !errors.Is(err, ErrLiveEndpointMissing) {
		t.Fatalf("zero-value enumeration err = %v, want ErrLiveEndpointMissing", err)
	}
}
