package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/money"
)

type priceFixture struct {
	fakeItemSource
	offers []ItemOffer
}

func (f *priceFixture) Prices(_ context.Context, slugs []string) ([]ItemPrices, error) {
	return []ItemPrices{{Slug: slugs[0], Offers: f.offers}}, nil
}

func TestItemPricesReferenceUSD(t *testing.T) {
	gram, err := money.Parse("GRAM", "1234.123456789")
	if err != nil {
		t.Fatal(err)
	}
	stars, err := money.Parse("STARS", "10")
	if err != nil {
		t.Fatal(err)
	}
	rate := mustFxRate(t, "GRAM", "679707", fxNow)
	rate.USDExact = "0.67970725"
	const expected = "838.84266097454502025"
	for _, tc := range []struct {
		name string
		at   time.Time
		err  error
		want string
	}{
		{"current", fxNow, nil, expected},
		{"boundary", fxNow.Add(-money.FxFreshnessTTL), nil, expected},
		{"stale", fxNow.Add(-money.FxFreshnessTTL - time.Second), nil, ""},
		{"future", fxNow.Add(time.Second), nil, ""},
		{"failed", fxNow, errors.New("unavailable"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rate.ObservedAt = tc.at
			fx := &fakeFxSource{ticks: []money.FxRate{rate}, err: tc.err}
			source := &priceFixture{offers: []ItemOffer{
				{Price: gram}, {Price: stars, Price2: &gram}, {Price: stars},
			}}
			server := New(Options{Items: source, Fx: fx, AllowInsecureNoAuth: true, Now: func() time.Time { return fxNow }})
			rec := httptest.NewRecorder()
			server.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/items:prices", strings.NewReader(`{"slugs":["FixtureBloom-1"]}`)))
			var response struct{ Items []ItemPrices }
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &response) != nil || len(response.Items) != 1 || fx.calls != 1 {
				t.Fatalf("status=%d calls=%d body=%s", rec.Code, fx.calls, rec.Body.String())
			}
			offers := response.Items[0].Offers
			if len(offers) != 3 || offers[0].PriceUSD != tc.want || offers[1].Price2USD != tc.want ||
				offers[1].PriceUSD != "" || offers[2].USDRate != nil || offers[0].Price.Decimal() != gram.Decimal() {
				t.Fatalf("wrong conversion: %s", rec.Body.String())
			}
			if tc.want != "" && (offers[0].USDRate == nil || offers[0].USDRate.USDPerMajorUnit != rate.USDExact) {
				t.Fatalf("wrong reference: %s", rec.Body.String())
			}
			if tc.want == "" && strings.Contains(rec.Body.String(), "usd_") {
				t.Fatalf("unavailable rate returned: %s", rec.Body.String())
			}
		})
	}
}
