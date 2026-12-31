package fxingest

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/money"
)

func TestSpotQuotes(t *testing.T) {
	const kraken = `{"error":[],"result":{"TONUSD":{"b":["0.680"],"a":["0.681"]},"USDTZUSD":{"b":["0.99883"],"a":["0.99884"]}}}`
	const binance = `{"symbol":"GRAMUSDT","bidPrice":"0.680","askPrice":"0.681"}`
	for _, tc := range []struct {
		name, binance, kraken string
		wantGram, wantUSDT    string
	}{
		{"cross", binance, kraken, "679707", "998835"},
		{"disagreement", `{"symbol":"GRAMUSDT","bidPrice":"0.71","askPrice":"0.72"}`, kraken, "", "998835"},
		{"wrong pair", `{"symbol":"OTHER","bidPrice":"0.680","askPrice":"0.681"}`, kraken, "", "998835"},
		{"crossed book", `{"symbol":"GRAMUSDT","bidPrice":"0.681","askPrice":"0.680"}`, kraken, "", "998835"},
		{"no USD reference", binance, `{"error":[],"result":{"TONUSD":{"b":["0.680"],"a":["0.681"]}}}`, "", ""},
		{"kraken error", binance, `{"error":["EGeneral:Unavailable"]}`, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/binance" {
					_, _ = w.Write([]byte(tc.binance))
				} else {
					_, _ = w.Write([]byte(tc.kraken))
				}
			}))
			defer server.Close()
			source, err := NewSpotSource(HTTPFeedConfig{})
			if err != nil {
				t.Fatal(err)
			}
			source.binance.feed.url = server.URL + "/binance"
			source.kraken.feed.url = server.URL + "/kraken"
			ticks, err := source.Fetch(t.Context())
			if (err != nil) != (tc.wantUSDT == "") {
				t.Fatalf("fetch: %v", err)
			}
			cfg := DefaultAggregateConfig()
			cfg.DirectUSDT = true
			result, err := Aggregate(ticks, cfg)
			if err != nil {
				t.Fatal(err)
			}
			got := map[money.Currency]string{}
			for _, tick := range result.Ticks {
				got[tick.Currency] = tick.UsdMicroPerMajorUnit
			}
			if got[money.Gram] != tc.wantGram || got[money.USDT] != tc.wantUSDT {
				t.Fatalf("unexpected rates: %+v", result.Ticks)
			}
		})
	}
}

func TestSpotRejectsCachedAndHonorsRetryAfter(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			w.Header().Set("Date", time.Now().Add(-time.Minute).UTC().Format(http.TimeFormat))
			return
		}
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	feed, err := NewHTTPFeedSource(server.URL+"/old", HTTPFeedConfig{})
	if err != nil {
		t.Fatal(err)
	}
	endpoint := spotEndpoint{feed: feed}
	if _, err := endpoint.fetch(t.Context()); err != ErrFeedInvalid {
		t.Fatalf("cached quote: %v", err)
	}
	feed.url = server.URL
	_, err = endpoint.fetch(t.Context())
	if err == nil || time.Until(endpoint.retryAt) < 119*time.Second {
		t.Fatal("missing backoff")
	}
}
