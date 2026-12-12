package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
	"github.com/lochin-app/lochin/libs/tonapi"
)

// Fake sale fetcher serving synthetic-from-docs sale facts (official
// TonAPI v2 OpenAPI shape; see docs/verification/
// 2026-12-12-phase1-ton-resale-prices.md). No live payload claimed.
type fakeSaleFetcher struct {
	sales map[string]tonapi.NFTSale
	err   error
	now   *time.Time
	times []time.Time
	calls int
}

func (f *fakeSaleFetcher) CaptureNFTSale(_ context.Context, address string) (tonapi.NFTSale, tonapi.Call, error) {
	f.calls++
	if f.now != nil {
		f.times = append(f.times, *f.now)
	}
	if f.err != nil {
		return tonapi.NFTSale{}, tonapi.Call{}, f.err
	}
	if sale, ok := f.sales[address]; ok {
		return sale, tonapi.Call{}, nil
	}
	return tonapi.NFTSale{Address: address}, tonapi.Call{}, nil // no active sale
}

func pricedTonSale(address, marketName, token, currencyType, value string, decimals int) tonapi.NFTSale {
	name := marketName
	return tonapi.NFTSale{
		Address: address,
		Sale: &tonapi.NFTSaleInfo{
			MarketName:   &name,
			CurrencyType: currencyType,
			TokenName:    token,
			Value:        value,
			Decimals:     decimals,
		},
	}
}

func strPtrVal(s string) *string { return &s }

func TestTONSaleObservationConversionRules(t *testing.T) {
	cases := []struct {
		name     string
		info     tonapi.NFTSaleInfo
		wantSkip TONSaleSkipKind
		want     TONSaleObservation
	}{
		{"getgems gram native", tonapi.NFTSaleInfo{MarketName: strPtrVal("Getgems"), CurrencyType: "native", TokenName: "Gram", Value: "2500000000", Decimals: 9}, "",
			TONSaleObservation{Market: "getgems", Currency: "GRAM", PriceNative: "2500000000", TokenName: "Gram"}},
		{"fragment TON alias", tonapi.NFTSaleInfo{MarketName: strPtrVal("fragment"), CurrencyType: "native", TokenName: "TON", Value: "1000000000", Decimals: 9}, "",
			TONSaleObservation{Market: "fragment", Currency: "GRAM", PriceNative: "1000000000", TokenName: "TON"}},
		{"decimals below gram scale rescales exactly", tonapi.NFTSaleInfo{MarketName: strPtrVal("getgems"), CurrencyType: "native", TokenName: "Gram", Value: "2500000", Decimals: 6}, "",
			TONSaleObservation{Market: "getgems", Currency: "GRAM", PriceNative: "2500000000", TokenName: "Gram"}},
		{"decimals above gram scale strips exact zeros", tonapi.NFTSaleInfo{MarketName: strPtrVal("getgems"), CurrencyType: "native", TokenName: "Gram", Value: "2500000000000", Decimals: 12}, "",
			TONSaleObservation{Market: "getgems", Currency: "GRAM", PriceNative: "2500000000", TokenName: "Gram"}},
		{"stars whole units", tonapi.NFTSaleInfo{MarketName: strPtrVal("Fragment"), CurrencyType: "native", TokenName: "STARS", Value: "42", Decimals: 0}, "",
			TONSaleObservation{Market: "fragment", Currency: "STARS", PriceNative: "42", TokenName: "STARS"}},
		{"stars decimals strip", tonapi.NFTSaleInfo{MarketName: strPtrVal("Fragment"), CurrencyType: "native", TokenName: "STARS", Value: "4200", Decimals: 2}, "",
			TONSaleObservation{Market: "fragment", Currency: "STARS", PriceNative: "42", TokenName: "STARS"}},
		{"unknown marketplace", tonapi.NFTSaleInfo{MarketName: strPtrVal("UnknownVenue"), CurrencyType: "native", TokenName: "Gram", Value: "1", Decimals: 9}, TONSaleSkipUnknownMarketplace, TONSaleObservation{}},
		{"missing marketplace name", tonapi.NFTSaleInfo{CurrencyType: "native", TokenName: "Gram", Value: "1", Decimals: 9}, TONSaleSkipUnknownMarketplace, TONSaleObservation{}},
		{"mrkt not a TON listing market", tonapi.NFTSaleInfo{MarketName: strPtrVal("mrkt"), CurrencyType: "native", TokenName: "Gram", Value: "1", Decimals: 9}, TONSaleSkipUnknownMarketplace, TONSaleObservation{}},
		{"jetton currency type", tonapi.NFTSaleInfo{MarketName: strPtrVal("getgems"), CurrencyType: "jetton", TokenName: "Gram", Value: "1", Decimals: 9}, TONSaleSkipUnknownToken, TONSaleObservation{}},
		{"unknown token", tonapi.NFTSaleInfo{MarketName: strPtrVal("getgems"), CurrencyType: "native", TokenName: "NOTCOIN", Value: "1", Decimals: 9}, TONSaleSkipUnknownToken, TONSaleObservation{}},
		{"usd token not a listing currency", tonapi.NFTSaleInfo{MarketName: strPtrVal("getgems"), CurrencyType: "native", TokenName: "USD", Value: "1000000", Decimals: 6}, TONSaleSkipUnknownToken, TONSaleObservation{}},
		{"inexact decimals above scale", tonapi.NFTSaleInfo{MarketName: strPtrVal("getgems"), CurrencyType: "native", TokenName: "Gram", Value: "2500000000001", Decimals: 12}, TONSaleSkipRejectedPrice, TONSaleObservation{}},
		{"zero price", tonapi.NFTSaleInfo{MarketName: strPtrVal("getgems"), CurrencyType: "native", TokenName: "Gram", Value: "0", Decimals: 9}, TONSaleSkipRejectedPrice, TONSaleObservation{}},
		{"overflow beyond 38 minor digits", tonapi.NFTSaleInfo{MarketName: strPtrVal("getgems"), CurrencyType: "native", TokenName: "Gram", Value: "999999999999999999999999999999999999999", Decimals: 9}, TONSaleSkipRejectedPrice, TONSaleObservation{}},
		{"overflow via rescale padding", tonapi.NFTSaleInfo{MarketName: strPtrVal("getgems"), CurrencyType: "native", TokenName: "Gram", Value: "999999999999999999999999999999999999999", Decimals: 0}, TONSaleSkipRejectedPrice, TONSaleObservation{}},
	}
	for _, tc := range cases {
		got, skip := TONSaleObservationFromTonAPI(tc.info)
		if skip != tc.wantSkip {
			t.Fatalf("%s: skip = %q, want %q (obs %+v)", tc.name, skip, tc.wantSkip, got)
		}
		if tc.wantSkip == "" && got != tc.want {
			t.Fatalf("%s: obs = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestTONEnrichmentCountsSkipsAndLimiterSpacing(t *testing.T) {
	fake := newEnumFakeServer(t, "paged")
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
	lim, now := fakeClockLim(t, 2) // 500ms spacing
	saleFake := &fakeSaleFetcher{
		now: now,
		sales: map[string]tonapi.NFTSale{
			enumItemAddress(0): pricedTonSale(enumItemAddress(0), "Getgems", "Gram", "native", "2500000000", 9),
			// item 1: no sale entry -> unpriced, enumeration-only
			enumItemAddress(2): pricedTonSale(enumItemAddress(2), "UnknownVenue", "Gram", "native", "1000000000", 9),
			enumItemAddress(3): pricedTonSale(enumItemAddress(3), "getgems", "NOTCOIN", "native", "1000000000", 9),
			enumItemAddress(4): pricedTonSale(enumItemAddress(4), "getgems", "Gram", "native", "999999999999999999999999999999999999999", 9),
		},
	}
	live := LiveTONSource{Fetcher: client, SaleFetcher: saleFake, SaleLimiter: lim, Mapping: mapping}
	page, err := live.TONEnumerationPage(context.Background(), enumGiftID, 0, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !page.SaleChecked || page.PricedObserved != 1 ||
		page.SaleSkippedMarketplace != 1 || page.SaleSkippedToken != 1 || page.SaleSkippedPrice != 1 {
		t.Fatalf("enrichment counts wrong: checked=%v priced=%d skips=%d/%d/%d",
			page.SaleChecked, page.PricedObserved, page.SaleSkippedMarketplace, page.SaleSkippedToken, page.SaleSkippedPrice)
	}
	if page.Items[0].Sale == nil || page.Items[0].Sale.Market != "getgems" ||
		page.Items[0].Sale.Currency != "GRAM" || page.Items[0].Sale.PriceNative != "2500000000" {
		t.Fatalf("priced item wrong: %+v", page.Items[0].Sale)
	}
	for _, i := range []int{1, 2, 3, 4} {
		if page.Items[i].Sale != nil {
			t.Fatalf("item %d must stay unpriced: %+v", i, page.Items[i].Sale)
		}
	}
	if saleFake.calls != 5 {
		t.Fatalf("sale fetches = %d, want one per item (5)", saleFake.calls)
	}
	if len(saleFake.times) != 5 {
		t.Fatalf("sale fetch times recorded = %d, want 5", len(saleFake.times))
	}
	for i := 1; i < len(saleFake.times); i++ {
		if gap := saleFake.times[i].Sub(saleFake.times[i-1]); gap != 500*time.Millisecond {
			t.Fatalf("sale fetch %d spacing = %v, want limiter 500ms", i, gap)
		}
	}
}

func TestTONEnrichmentFetchErrorAndMismatchFailClosed(t *testing.T) {
	items := []TONEnumerationItem{{Address: enumItemAddress(0)}}
	boom := &fakeSaleFetcher{err: errors.New("transport down")}
	if _, _, err := EnrichTONEnumerationItems(context.Background(), items, boom, nil, 0); err == nil {
		t.Fatal("fetch error must fail enrichment closed")
	}
	mismatch := &fakeSaleFetcher{sales: map[string]tonapi.NFTSale{
		enumItemAddress(0): pricedTonSale(enumItemAddress(1), "getgems", "Gram", "native", "5", 9),
	}}
	if _, _, err := EnrichTONEnumerationItems(context.Background(), items, mismatch, nil, 0); !errors.Is(err, ErrSourceProtocol) {
		t.Fatalf("address mismatch err = %v, want ErrSourceProtocol", err)
	}
	if _, _, err := EnrichTONEnumerationItems(context.Background(), items, nil, nil, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil fetcher err = %v, want ErrInvalid", err)
	}
}

func TestTONSaleToListingRequiresObservedSlugNum(t *testing.T) {
	obs := TONSaleObservation{Market: "getgems", Currency: "GRAM", PriceNative: "2500000000", TokenName: "Gram"}
	listing, err := TONSaleToListing(obs, tonGiftID, "TonBloom-7", 7, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if listing.Meta.Source != "ton" || listing.Meta.Provider != "tonapi" ||
		listing.Market != "getgems" || listing.Currency != "GRAM" ||
		listing.PriceNative != "2500000000" || listing.Validate(testNow) != nil {
		t.Fatalf("listing wrong: %+v", listing)
	}
	// Slug/num disagreement and unobserved slugs fail closed: the
	// caller must supply a slug observed elsewhere, never derived
	// from the provider index.
	if _, err := TONSaleToListing(obs, tonGiftID, "TonBloom-8", 7, testNow); err == nil {
		t.Fatal("slug/num mismatch accepted")
	}
	if _, err := TONSaleToListing(obs, tonGiftID, "", 7, testNow); err == nil {
		t.Fatal("empty slug accepted")
	}
	bad := obs
	bad.Market = "mrkt"
	if _, err := TONSaleToListing(bad, tonGiftID, "TonBloom-7", 7, testNow); err == nil {
		t.Fatal("non-TON market accepted")
	}
	var listingCheck sources.Listing = listing
	if listingCheck.Slug != "TonBloom-7" {
		t.Fatal("slug lost")
	}
}

func TestTONEnrichedEnumerationSweepReportsPricesWithoutEvents(t *testing.T) {
	fake := newEnumFakeServer(t, "paged")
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
	saleFake := &fakeSaleFetcher{sales: map[string]tonapi.NFTSale{
		enumItemAddress(0): pricedTonSale(enumItemAddress(0), "fragment", "Gram", "native", "1000000000", 9),
		enumItemAddress(2): pricedTonSale(enumItemAddress(2), "UnknownVenue", "Gram", "native", "1000000000", 9),
	}}
	live := LiveTONSource{Fetcher: client, SaleFetcher: saleFake, Mapping: mapping}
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
	if task.Status != "ok" || !task.Enumeration || !task.Complete ||
		task.EnumerationObserved != enumTotalItems || task.Events != 0 ||
		task.PricedObserved != 1 || task.SaleSkippedMarketplace != 1 ||
		task.SaleSkippedToken != 0 || task.SaleSkippedPrice != 0 {
		t.Fatalf("enriched enumeration task wrong: %+v", task)
	}
	if task.PriceAvailable == nil || !*task.PriceAvailable {
		t.Fatalf("sale-checked enumeration must report price_available true: %+v", task.PriceAvailable)
	}
	if report.PricedObserved != 1 || report.SaleSkippedMarketplace != 1 ||
		report.EventsEmitted != 0 || len(sink.Events()) != 0 {
		t.Fatalf("priced observations must not become listing events: report priced=%d skip=%d events=%d sink=%d",
			report.PricedObserved, report.SaleSkippedMarketplace, report.EventsEmitted, len(sink.Events()))
	}
	// 3 enumeration pages + 5 per-item sale fetches, all paced by
	// the shared limiter through the injected copy.
	if saleFake.calls != enumTotalItems {
		t.Fatalf("sale fetches = %d, want %d", saleFake.calls, enumTotalItems)
	}
}

func TestTONPageWithSaleFetcherStillFailsClosedOnSlugGap(t *testing.T) {
	fake := newEnumFakeServer(t, "paged")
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
	saleFake := &fakeSaleFetcher{}
	live := LiveTONSource{Fetcher: client, SaleFetcher: saleFake, Mapping: mapping}
	if _, err := live.TONPage(context.Background(), enumGiftID, "", 2); !errors.Is(err, ErrResalePriceUnavailable) {
		t.Fatalf("TONPage err = %v, want ErrResalePriceUnavailable (no slug/num in either shape)", err)
	}
	if fake.calls != 0 || saleFake.calls != 0 {
		t.Fatalf("slug-gap path fetched: enum=%d sale=%d, want 0/0", fake.calls, saleFake.calls)
	}
	// Without a sale fetcher the same sentinel fires (existing
	// contract); enriched enumeration is the priced output.
	live.SaleFetcher = nil
	if _, err := live.TONPage(context.Background(), enumGiftID, "", 2); !errors.Is(err, ErrResalePriceUnavailable) {
		t.Fatalf("TONPage without sale fetcher err = %v, want ErrResalePriceUnavailable", err)
	}
}
