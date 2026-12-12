package scheduler

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/completeness"
	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/resalepoll"
	"github.com/lochin-app/lochin/libs/sources"
	"github.com/lochin-app/lochin/libs/toncenter"
)

var testNow = time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)

const (
	tgGiftID  = "5000000000000000001"
	tonGiftID = "5000000000000000002"
)

func u32p(v uint32) *uint32   { return &v }
func strp(v string) *string   { return &v }
func boolp(v bool) *bool      { return &v }
func strPtr(v string) *string { return &v }

func tgListing(num uint32, price string) sources.Listing {
	return sources.Listing{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: testNow},
		GiftID: tgGiftID,
		Slug:   fmt.Sprintf("FixtureBloom-%d", num), Num: num, Market: "telegram", Currency: "STARS", PriceNative: price,
		ListedAt:       testNow.Add(-24 * time.Hour),
		PriceChangedAt: testNow.Add(-time.Hour),
	}
}

func tonListing(num uint32, price string) sources.Listing {
	return sources.Listing{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "ton", Provider: "toncenter", ObservedAt: testNow},
		GiftID: tonGiftID,
		Slug:   fmt.Sprintf("TonBloom-%d", num), Num: num, Market: "getgems", Currency: "GRAM", PriceNative: price,
		ListedAt:       testNow.Add(-24 * time.Hour),
		PriceChangedAt: testNow.Add(-time.Hour),
	}
}

func eventTypes(evs []events.Event) []string {
	out := make([]string, len(evs))
	for i, ev := range evs {
		out[i] = ev.EventType
	}
	return out
}

// fakeClockLim returns a limiter whose sleeps advance a fake clock.
func fakeClockLim(t *testing.T, rps float64) (*Limiter, *time.Time) {
	t.Helper()
	lim, err := NewLimiter(rps)
	if err != nil {
		t.Fatal(err)
	}
	now := new(time.Time)
	*now = testNow
	lim.now = func() time.Time { return *now }
	lim.sleep = func(_ context.Context, d time.Duration) error {
		*now = now.Add(d)
		return nil
	}
	lim.baseBackoff = 100 * time.Millisecond
	lim.maxBackoff = time.Second
	return lim, now
}

func TestLimiterSpacingBackoffAndFloodPark(t *testing.T) {
	lim, now := fakeClockLim(t, 2) // 500ms spacing
	ctx := context.Background()
	if err := lim.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	first := *now
	if err := lim.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if gap := now.Sub(first); gap != 500*time.Millisecond {
		t.Fatalf("spacing = %v, want 500ms", gap)
	}
	// One failure parks 100ms (already covered by the 500ms slot, so use
	// a fresh limiter to observe the park directly).
	lim2, now2 := fakeClockLim(t, 1000)
	lim2.RecordFailure(errors.New("boom"))
	if err := lim2.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if got := now2.Sub(testNow); got != 100*time.Millisecond {
		t.Fatalf("backoff park = %v, want 100ms", got)
	}
	lim2.RecordFailure(errors.New("boom2"))
	if lim2.Failures() != 2 {
		t.Fatalf("failures = %d, want 2", lim2.Failures())
	}
	// Flood wait: full Retry-After honored over exponential backoff.
	lim3, now3 := fakeClockLim(t, 1000)
	secs := uint32(30)
	lim3.RecordFailure(&toncenter.APIError{Code: "RATE_LIMITED", HTTPStatus: 429, RetryAfterSeconds: &secs})
	if err := lim3.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if got := now3.Sub(testNow); got != 30*time.Second {
		t.Fatalf("flood park = %v, want 30s", got)
	}
	if _, err := NewLimiter(-1); err == nil {
		t.Fatal("negative rps accepted")
	}
}

func TestPlanToReplaySweepToSink(t *testing.T) {
	previous := []sources.Listing{tgListing(1, "100"), tgListing(2, "200"), tgListing(3, "300")}
	stream := []sources.Listing{tgListing(2, "250"), tgListing(4, "400"), tgListing(1, "100")}
	src, err := NewReplaySource(stream)
	if err != nil {
		t.Fatal(err)
	}
	sink := &MemorySink{}
	lim, _ := fakeClockLim(t, 1000)
	deps := Deps{
		Snapshots: StaticSnapshot{Value: Snapshot{
			Collections: []completeness.Collection{
				{GiftID: tgGiftID, SlugPrefix: strp("FixtureBloom"), Issued: u32p(4), PreviousIssued: u32p(3), KnownNums: []uint32{1, 2, 3}},
				{GiftID: "5000000000000000009", Issued: nil, KnownNums: []uint32{1}}, // denominator unavailable
			},
			PreviousTelegram: map[string][]sources.Listing{tgGiftID: previous},
		}},
		Telegram: src,
		Sink:     sink,
		Limiter:  lim,
		Now:      func() time.Time { return testNow },
	}
	report, err := SweepOnce(context.Background(), Config{PageSize: 2, MaxRPS: 1000}, deps)
	if err != nil {
		t.Fatal(err)
	}
	// Planner: mint #4 (P1), gap #4 only for the known collection;
	// the nil-denominator collection is skipped, never fabricated.
	if report.Gaps != 1 || report.Work != 1 {
		t.Fatalf("gaps/work = %d/%d, want 1/1: %+v", report.Gaps, report.Work, report)
	}
	if len(report.Skipped) != 1 || report.Skipped[0].Reason != "denominator_unavailable" {
		t.Fatalf("skipped = %+v", report.Skipped)
	}
	if len(report.Tasks) != 1 || report.Tasks[0].Status != "ok" || !report.Tasks[0].Complete ||
		report.Tasks[0].Priority != string(completeness.PriorityMint) {
		t.Fatalf("tasks = %+v", report.Tasks)
	}
	evs := sink.Events()
	want := []string{"listing.created", "listing.price_changed", "listing.removed"}
	got := eventTypes(evs)
	// Slug order: -2 changed, -3 removed, -4 created.
	wantOrdered := []string{"listing.price_changed", "listing.removed", "listing.created"}
	if strings.Join(got, ",") != strings.Join(wantOrdered, ",") {
		t.Fatalf("events = %v, want %v (all: %v)", got, wantOrdered, want)
	}
	for _, ev := range evs {
		if ev.Seq != 0 {
			t.Fatalf("scheduler must not assign sequences, got seq %d", ev.Seq)
		}
		if err := events.ValidatePayload(ev.Payload); err != nil {
			t.Fatalf("invalid payload: %v", err)
		}
		if !events.KnownType(ev.EventType) {
			t.Fatalf("unknown event type %q", ev.EventType)
		}
	}
}

func TestPartialSweepNeverEmitsRemovals(t *testing.T) {
	previous := []sources.Listing{tgListing(1, "100"), tgListing(2, "200"), tgListing(3, "300"), tgListing(4, "400")}
	stream := []sources.Listing{tgListing(9, "900"), tgListing(3, "300"), tgListing(2, "200"), tgListing(1, "100"), tgListing(4, "400")}
	src, err := NewReplaySource(stream)
	if err != nil {
		t.Fatal(err)
	}
	sink := &MemorySink{}
	lim, _ := fakeClockLim(t, 1000)
	deps := Deps{
		Snapshots: StaticSnapshot{Value: Snapshot{
			PreviousTelegram: map[string][]sources.Listing{tgGiftID: previous},
		}},
		Telegram: src, Sink: sink, Limiter: lim,
		Now: func() time.Time { return testNow },
	}
	report, err := SweepOnce(context.Background(), Config{PageSize: 3, UnchangedThreshold: 2, MaxRPS: 1000}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tasks) != 1 || report.Tasks[0].Complete {
		t.Fatalf("expected partial sweep: %+v", report.Tasks)
	}
	for _, ev := range sink.Events() {
		if ev.EventType == "listing.removed" {
			t.Fatalf("partial sweep emitted removal: %+v", ev)
		}
	}
	if len(sink.Events()) != 1 || sink.Events()[0].EventType != "listing.created" {
		t.Fatalf("events = %+v", sink.Events())
	}
}

type failingSource struct{ calls int }

func (f *failingSource) ResalePage(ctx context.Context, _, _ string, _ int) (resalepoll.Page, error) {
	f.calls++
	return resalepoll.Page{}, errors.New("source down")
}

func TestSourceErrorFailsClosedNoRetryStorm(t *testing.T) {
	src := &failingSource{}
	sink := &MemorySink{}
	lim, _ := fakeClockLim(t, 1000)
	deps := Deps{
		Snapshots: StaticSnapshot{Value: Snapshot{
			PreviousTelegram: map[string][]sources.Listing{tgGiftID: {tgListing(1, "100")}},
		}},
		Telegram: src, Sink: sink, Limiter: lim,
		Now: func() time.Time { return testNow },
	}
	report, err := SweepOnce(context.Background(), Config{MaxRPS: 1000}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if src.calls != 1 {
		t.Fatalf("source calls = %d, want exactly 1 (no retry)", src.calls)
	}
	if len(report.Tasks) != 1 || report.Tasks[0].Status != "failed" || len(sink.Events()) != 0 {
		t.Fatalf("report/sink = %+v / %+v", report.Tasks, sink.Events())
	}
	if lim.Failures() != 1 {
		t.Fatalf("limiter failures = %d, want 1 (backoff parked)", lim.Failures())
	}
}

type greedySource struct{ perPage int }

func (g greedySource) ResalePage(_ context.Context, giftID, offset string, limit int) (resalepoll.Page, error) {
	items := make([]sources.Listing, g.perPage)
	for i := range items {
		items[i] = tgListing(uint32(i+1), "100")
	}
	return resalepoll.Page{Listings: items}, nil
}

func TestMaxItemsBoundFailsClosed(t *testing.T) {
	sink := &MemorySink{}
	lim, _ := fakeClockLim(t, 1000)
	deps := Deps{
		Snapshots: StaticSnapshot{Value: Snapshot{
			PreviousTelegram: map[string][]sources.Listing{tgGiftID: {tgListing(1, "100")}},
		}},
		Telegram: greedySource{perPage: 50}, Sink: sink, Limiter: lim,
		Now: func() time.Time { return testNow },
	}
	report, err := SweepOnce(context.Background(), Config{PageSize: 10, MaxItemsPerSweep: 20, MaxRPS: 1000}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tasks) != 1 || report.Tasks[0].Status != "failed" || len(sink.Events()) != 0 {
		t.Fatalf("oversized page must fail closed: %+v sink=%+v", report.Tasks, sink.Events())
	}
}

type blockingSource struct{}

func (blockingSource) ResalePage(ctx context.Context, _, _ string, _ int) (resalepoll.Page, error) {
	<-ctx.Done()
	return resalepoll.Page{}, ctx.Err()
}

func TestPerCallTimeoutBoundsFetch(t *testing.T) {
	sink := &MemorySink{}
	deps := Deps{
		Snapshots: StaticSnapshot{Value: Snapshot{
			PreviousTelegram: map[string][]sources.Listing{tgGiftID: {tgListing(1, "100")}},
		}},
		Telegram: blockingSource{}, Sink: sink,
		Now: func() time.Time { return testNow },
	}
	start := time.Now()
	report, err := SweepOnce(context.Background(), Config{CallTimeout: 30 * time.Millisecond, MaxRPS: 1000}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("sweep not timeout-bounded: %v", elapsed)
	}
	if len(report.Tasks) != 1 || report.Tasks[0].Status != "failed" || len(sink.Events()) != 0 {
		t.Fatalf("timeout must fail closed: %+v", report.Tasks)
	}
}

func TestReplayUnknownCollectionFailsClosed(t *testing.T) {
	src, err := NewReplaySource([]sources.Listing{tgListing(1, "100")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := src.ResalePage(context.Background(), "5000000000000000999", "", 10); !errors.Is(err, ErrNoFixtureData) {
		t.Fatalf("err = %v, want ErrNoFixtureData", err)
	}
	// Strict JSON: a private field must be rejected, never persisted.
	bad := []byte(`[{"schema_version":1,"source":"telegram","provider":"telegram","observed_at":"2026-12-12T00:00:00Z","gift_id":"5000000000000000001","slug":"FixtureBloom-1","num":1,"market":"telegram","currency":"STARS","price_native":"100","listed_at":"2026-12-01T00:00:00Z","price_changed_at":"2026-12-01T00:00:00Z","sender":"someone"}]`)
	if _, err := NewReplaySourceFromJSON(bad); err == nil {
		t.Fatal("fixture with private sender field accepted")
	}
}

func TestRecordedCatalogDenominatorsUnavailable(t *testing.T) {
	data, err := os.ReadFile("../../tests/recorded/telegram/2026-12-03-public-sample.json")
	if err != nil {
		t.Fatal(err)
	}
	collections, err := CollectionsFromRecordedCatalog(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(collections) != 151 {
		t.Fatalf("collections = %d, want 151", len(collections))
	}
	for _, c := range collections {
		if c.Issued != nil {
			t.Fatalf("catalog issued fabricated for %s: %d", c.GiftID, *c.Issued)
		}
		if c.SlugPrefix != nil {
			t.Fatalf("slug prefix guessed from catalog for %s", c.GiftID)
		}
	}
	plan, err := completeness.Compute(testNow, collections, nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Gaps != 0 || len(plan.Work) != 0 || len(plan.Skipped) != 151 {
		t.Fatalf("plan = gaps %d work %d skipped %d, want 0/0/151", plan.Gaps, len(plan.Work), len(plan.Skipped))
	}
	for _, s := range plan.Skipped {
		if s.Reason != "denominator_unavailable" {
			t.Fatalf("skip reason = %q", s.Reason)
		}
	}
}

func TestRunLoopStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	snapshots := SnapshotFunc(func(ctx context.Context) (Snapshot, error) {
		calls++
		if calls >= 2 {
			cancel()
		}
		return Snapshot{}, nil
	})
	reports := 0
	deps := Deps{Snapshots: snapshots, Sink: &MemorySink{}, Now: func() time.Time { return testNow }}
	err := Run(ctx, Config{LoopInterval: time.Millisecond, MaxRPS: 1000}, deps, func(Report) { reports++ })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if reports < 2 {
		t.Fatalf("reports = %d, want >= 2 passes", reports)
	}
}

func TestTONFixtureSweepAndResalepollRejection(t *testing.T) {
	previous := []sources.Listing{tonListing(1, "1000000000"), tonListing(3, "3000000000")}
	stream := []sources.Listing{tonListing(2, "2000000000"), tonListing(1, "1500000000")}
	src, err := NewFixtureTONSource(stream)
	if err != nil {
		t.Fatal(err)
	}
	// resalepoll.Sweep is telegram-market only: the same pages are
	// rejected there, which is why the scheduler diffs TON via listingdiff.
	if _, err := resalepoll.Sweep(context.Background(), src, tonGiftID, previous, 10, 20, 5); !errors.Is(err, resalepoll.ErrInvalid) {
		t.Fatalf("resalepoll TON err = %v, want ErrInvalid", err)
	}
	sink := &MemorySink{}
	lim, _ := fakeClockLim(t, 1000)
	deps := Deps{
		Snapshots: StaticSnapshot{Value: Snapshot{
			PreviousTON: map[string][]sources.Listing{tonGiftID: previous},
		}},
		TON: src, Sink: sink, Limiter: lim,
		Now: func() time.Time { return testNow },
	}
	report, err := SweepOnce(context.Background(), Config{MaxRPS: 1000}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tasks) != 1 || report.Tasks[0].Kind != "ton" || report.Tasks[0].Status != "ok" || !report.Tasks[0].Complete {
		t.Fatalf("tasks = %+v", report.Tasks)
	}
	want := []string{"listing.price_changed", "listing.created", "listing.removed"}
	if got := eventTypes(sink.Events()); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("events = %v, want %v", got, want)
	}
}

func TestLiveTONFailsClosed(t *testing.T) {
	sink := &MemorySink{}
	lim, _ := fakeClockLim(t, 1000)
	deps := Deps{
		Snapshots: StaticSnapshot{Value: Snapshot{
			PreviousTON: map[string][]sources.Listing{tonGiftID: {tonListing(1, "1000000000")}},
		}},
		TON: LiveTONSource{}, Sink: sink, Limiter: lim,
		Now: func() time.Time { return testNow },
	}
	report, err := SweepOnce(context.Background(), Config{MaxRPS: 1000}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tasks) != 1 || report.Tasks[0].Status != "failed" || len(sink.Events()) != 0 {
		t.Fatalf("live-missing must fail closed with no events: %+v", report.Tasks)
	}
	if !strings.Contains(report.Tasks[0].Error, ErrLiveEndpointMissing.Error()) {
		t.Fatalf("task error = %q, want missing-endpoint", report.Tasks[0].Error)
	}
}

func TestIndexedSaleToListingMapping(t *testing.T) {
	active := toncenter.IndexedSale{
		Binding:      toncenter.SaleBinding{ContractAddress: "0:" + strings.Repeat("a", 64), NFTAddress: "0:" + strings.Repeat("b", 64)},
		ProviderKind: "getgems_sale",
		IsComplete:   boolp(false),
		FullPrice:    strPtr("2500000000"),
	}
	created := uint32(testNow.Add(-48 * time.Hour).Unix())
	active.CreatedAtUnix = &created
	listing, err := IndexedSaleToListing(active, tonGiftID, "TonBloom-7", 7, "getgems", "GRAM", testNow)
	if err != nil {
		t.Fatal(err)
	}
	if listing.PriceNative != "2500000000" || !listing.ListedAt.Equal(time.Unix(int64(created), 0).UTC()) {
		t.Fatalf("listing = %+v", listing)
	}
	complete := active
	complete.IsComplete = boolp(true)
	if _, err := IndexedSaleToListing(complete, tonGiftID, "TonBloom-7", 7, "getgems", "GRAM", testNow); err == nil {
		t.Fatal("completed sale mapped to active listing")
	}
	unknown := active
	unknown.IsComplete = nil
	if _, err := IndexedSaleToListing(unknown, tonGiftID, "TonBloom-7", 7, "getgems", "GRAM", testNow); err == nil {
		t.Fatal("unknown completion mapped to active listing")
	}
	zeroPrice := active
	zeroPrice.FullPrice = strPtr("0")
	if _, err := IndexedSaleToListing(zeroPrice, tonGiftID, "TonBloom-7", 7, "getgems", "GRAM", testNow); err == nil {
		t.Fatal("zero price mapped to listing")
	}
	if _, err := IndexedSaleToListing(active, tonGiftID, "TonBloom-7", 7, "getgems", "STARS", testNow); err == nil {
		t.Fatal("non-GRAM currency accepted for TON sale")
	}
}

func TestFixtureFilesLoadAndPage(t *testing.T) {
	tgData, err := os.ReadFile("testdata/telegram-listings.json")
	if err != nil {
		t.Fatal(err)
	}
	tg, err := NewReplaySourceFromJSON(tgData)
	if err != nil {
		t.Fatal(err)
	}
	page, err := tg.ResalePage(context.Background(), tgGiftID, "", 2)
	if err != nil || len(page.Listings) != 2 || !page.HasMore {
		t.Fatalf("page1 = %+v err=%v", page, err)
	}
	page2, err := tg.ResalePage(context.Background(), tgGiftID, page.NextOffset, 2)
	if err != nil || len(page2.Listings) != 1 || page2.HasMore {
		t.Fatalf("page2 = %+v err=%v", page2, err)
	}
	tonData, err := os.ReadFile("testdata/ton-listings.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewFixtureTONSourceFromJSON(tonData); err != nil {
		t.Fatal(err)
	}
}

// TestLiveTONCaptureSaleGated is opt-in only: it runs a single bounded
// single-binding CaptureSale read when LOCHIN_SCHEDULER_LIVE_TON=1 and
// an explicit contract/NFT binding is supplied via environment. It is
// skipped in normal test runs and proves only the single-item client
// path — it does not supply the missing paged resale endpoint.
func TestLiveTONCaptureSaleGated(t *testing.T) {
	if os.Getenv("LOCHIN_SCHEDULER_LIVE_TON") != "1" {
		t.Skip("opt-in live TON probe disabled (set LOCHIN_SCHEDULER_LIVE_TON=1 with an explicit binding)")
	}
	contract := os.Getenv("LOCHIN_SCHEDULER_LIVE_TON_CONTRACT")
	nft := os.Getenv("LOCHIN_SCHEDULER_LIVE_TON_NFT")
	if contract == "" || nft == "" {
		t.Skip("opt-in live TON probe needs LOCHIN_SCHEDULER_LIVE_TON_CONTRACT and _NFT")
	}
	binding := toncenter.SaleBinding{ContractAddress: contract, NFTAddress: nft}
	if binding.Validate() != nil {
		t.Skip("live TON binding malformed")
	}
	keyPath := os.Getenv("LOCHIN_TONCENTER_CREDENTIALS")
	if keyPath == "" {
		if root := os.Getenv("LOCALAPPDATA"); root != "" {
			keyPath = root + `\Lochin\secrets\dev-credentials.json`
		}
	}
	if keyPath == "" {
		t.Skip("no Toncenter credential file configured")
	}
	// Credential loading stays in sources.ReadExternalProviderKey; the
	// key itself is never logged.
	key, err := sources.ReadExternalProviderKey(keyPath, "toncenter")
	if err != nil {
		t.Skip("Toncenter credentials unavailable")
	}
	client, err := toncenter.NewClient(key)
	if err != nil {
		t.Fatal("invalid Toncenter credential shape")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	bundle, err := client.CaptureSale(ctx, binding)
	if err != nil {
		t.Fatalf("bounded live CaptureSale failed: %v", err)
	}
	t.Logf("live CaptureSale indexed_record=%v completion=%s (single-binding only; paged endpoint still missing)",
		bundle.Facts.IndexedRecord, bundle.Facts.Completion)
}
