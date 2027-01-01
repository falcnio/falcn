package gateway

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/money"
)

type fakeFxSource struct {
	ticks []money.FxRate
	err   error
	calls int

	gotCurrencies []money.Currency
	gotNow        time.Time
}

func (f *fakeFxSource) LatestTicks(_ context.Context, currencies []money.Currency, now time.Time) ([]money.FxRate, error) {
	f.calls++
	f.gotCurrencies = currencies
	f.gotNow = now
	if f.err != nil {
		return nil, f.err
	}
	return f.ticks, nil
}

var fxNow = time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)

func mustFxRate(t *testing.T, currency, perMajor string, observedAt time.Time) money.FxRate {
	t.Helper()
	rate, err := money.NewFxRate(currency, perMajor, observedAt, "fake-feed")
	if err != nil {
		t.Fatal(err)
	}
	return rate
}

func fxServer(fake *fakeFxSource) http.Handler {
	return New(Options{Fx: fake, AllowInsecureNoAuth: true, Now: func() time.Time { return fxNow }})
}

func getFx(t *testing.T, s http.Handler, path string) (int, FxResponse) {
	t.Helper()
	w := getItems(s, path)
	if w.Code != 200 {
		t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
	}
	var body FxResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("%s: decode %v (%s)", path, err, w.Body.String())
	}
	return w.Code, body
}

func TestFxHandlerLatestSelectionStaleBoundaryAndFutureExclusion(t *testing.T) {
	fake := &fakeFxSource{ticks: []money.FxRate{
		// Deliberately unsorted and with superseded/future rows: the
		// handler must pick the newest admissible tick per currency.
		mustFxRate(t, "GRAM", "1800000", fxNow.Add(-2*time.Hour)),
		mustFxRate(t, "STARS", "5000", fxNow.Add(-money.FxFreshnessTTL)),
		mustFxRate(t, "GRAM", "9999999", fxNow.Add(fxFutureSkew+time.Second)),
		mustFxRate(t, "GRAM", "2000000", fxNow.Add(-30*time.Second)),
	}}
	status, body := getFx(t, fxServer(fake), "/v1/fx")
	if status != 200 || len(body.Ticks) != 2 {
		t.Fatalf("status=%d body=%+v", status, body)
	}
	if !body.GeneratedAt.Equal(fxNow) {
		t.Fatalf("generated_at=%v want %v", body.GeneratedAt, fxNow)
	}
	if !fake.gotNow.Equal(fxNow) || fake.gotCurrencies != nil {
		t.Fatalf("source args now=%v currencies=%v", fake.gotNow, fake.gotCurrencies)
	}
	gram, stars := body.Ticks[0], body.Ticks[1] // sorted by currency
	if gram.Currency != "GRAM" || gram.UsdMicroPerMajorUnit != "2000000" || gram.UsdStale || gram.Source != "fake-feed" ||
		!gram.ObservedAt.Equal(fxNow.Add(-30*time.Second)) {
		t.Fatalf("gram tick=%+v", gram)
	}
	// Exactly FxFreshnessTTL old is still fresh (age <= TTL, matching
	// money.ConvertToUsdMicro).
	if stars.Currency != "STARS" || stars.UsdStale {
		t.Fatalf("stars tick at TTL boundary=%+v", stars)
	}
}

func TestFxHandlerStalenessAndFutureSkewBoundaries(t *testing.T) {
	cases := []struct {
		name       string
		observedAt time.Time
		wantTicks  int
		wantStale  bool
	}{
		{"one second past TTL is stale", fxNow.Add(-money.FxFreshnessTTL - time.Second), 1, true},
		{"exactly TTL is fresh", fxNow.Add(-money.FxFreshnessTTL), 1, false},
		{"future within skew is selected fresh", fxNow.Add(fxFutureSkew), 1, false},
		{"future beyond skew is excluded", fxNow.Add(fxFutureSkew + time.Second), 0, false},
	}
	for _, tc := range cases {
		fake := &fakeFxSource{ticks: []money.FxRate{mustFxRate(t, "GRAM", "2000000", tc.observedAt)}}
		_, body := getFx(t, fxServer(fake), "/v1/fx")
		if len(body.Ticks) != tc.wantTicks {
			t.Fatalf("%s: ticks=%+v", tc.name, body.Ticks)
		}
		if tc.wantTicks == 1 && body.Ticks[0].UsdStale != tc.wantStale {
			t.Fatalf("%s: stale=%v want %v", tc.name, body.Ticks[0].UsdStale, tc.wantStale)
		}
	}
}

func TestFxHandlerCurrencyParamParsing(t *testing.T) {
	valid := []struct {
		path string
		want []money.Currency
	}{
		{"/v1/fx", nil},
		{"/v1/fx?currency=GRAM,STARS", []money.Currency{money.Gram, money.Stars}},
		{"/v1/fx?currency=GRAM&currency=stars", []money.Currency{money.Gram, money.Stars}},
		{"/v1/fx?currency=TON", []money.Currency{money.Gram}},
		{"/v1/fx?currency=GRAM,usdt", []money.Currency{money.Gram, money.USDT}},
		{"/v1/fx?currency=GRAM,GRAM", []money.Currency{money.Gram}},
		{"/v1/fx?currency=%20GRAM%20,%20STARS%20", []money.Currency{money.Gram, money.Stars}},
	}
	for _, tc := range valid {
		fake := &fakeFxSource{}
		_, body := getFx(t, fxServer(fake), tc.path)
		if len(body.Ticks) != 0 {
			t.Fatalf("%s: ticks=%+v", tc.path, body.Ticks)
		}
		if len(fake.gotCurrencies) != len(tc.want) {
			t.Fatalf("%s: currencies=%v want %v", tc.path, fake.gotCurrencies, tc.want)
		}
		for i := range tc.want {
			if fake.gotCurrencies[i] != tc.want[i] {
				t.Fatalf("%s: currencies=%v want %v", tc.path, fake.gotCurrencies, tc.want)
			}
		}
	}

	invalid := []string{
		"/v1/fx?currency=EUR",
		"/v1/fx?currency=USD",
		"/v1/fx?currency=GRAM,,STARS",
		"/v1/fx?currency=",
		"/v1/fx?currency=" + strings.Repeat("GRAM,", 16) + "GRAM", // 17 raw tokens
		"/v1/fx?bogus=GRAM",
	}
	for _, path := range invalid {
		fake := &fakeFxSource{}
		w := getItems(fxServer(fake), path)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "VALIDATION_FAILED") || fake.calls != 0 {
			t.Fatalf("%s: %d calls=%d %s", path, w.Code, fake.calls, w.Body.String())
		}
	}
}

func TestFxHandlerNoTicksIsEmpty200Not503(t *testing.T) {
	fake := &fakeFxSource{}
	w := getItems(fxServer(fake), "/v1/fx?currency=GRAM")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"ticks":[]`) {
		t.Fatalf("no ticks: %d %s", w.Code, w.Body.String())
	}
}

func TestFxHandlerUnavailableSourceIsHonest503(t *testing.T) {
	plain := New(Options{AllowInsecureNoAuth: true, Now: func() time.Time { return fxNow }})
	if w := getItems(plain, "/v1/fx"); w.Code != 503 || !strings.Contains(w.Body.String(), "SOURCE_UNAVAILABLE") {
		t.Fatalf("nil source: %d %s", w.Code, w.Body.String())
	}
	failing := &fakeFxSource{err: errors.New("private provider error including a secret")}
	w := getItems(fxServer(failing), "/v1/fx")
	if w.Code != 503 || strings.Contains(w.Body.String(), "secret") || w.Header().Get("Retry-After") == "" {
		t.Fatalf("failing source: %d %s", w.Code, w.Body.String())
	}
}

func TestFxHandlerRequiresAuthByDefault(t *testing.T) {
	fake := &fakeFxSource{}
	// No keys configured and no opt-out: data routes deny by default.
	denied := New(Options{Fx: fake, Now: func() time.Time { return fxNow }})
	if w := getItems(denied, "/v1/fx"); w.Code != 401 || !strings.Contains(w.Body.String(), "UNAUTHORIZED") || fake.calls != 0 {
		t.Fatalf("deny-by-default: %d calls=%d %s", w.Code, fake.calls, w.Body.String())
	}
	// With a key: missing/wrong key is 401, the right key passes.
	keyed := New(Options{Fx: fake, APIKeys: []string{"fx-key"}, RateBurst: 20, Now: func() time.Time { return fxNow }})
	requestWithKey := func(key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/v1/fx", nil)
		if key != "" {
			req.Header.Set("X-API-Key", key)
		}
		w := httptest.NewRecorder()
		keyed.ServeHTTP(w, req)
		return w
	}
	if w := requestWithKey(""); w.Code != 401 {
		t.Fatalf("missing key: %d", w.Code)
	}
	if w := requestWithKey("wrong"); w.Code != 401 {
		t.Fatalf("wrong key: %d", w.Code)
	}
	if w := requestWithKey("fx-key"); w.Code != 200 {
		t.Fatalf("valid key: %d %s", w.Code, w.Body.String())
	}
	// Non-GET on the known path is the standard 405 problem.
	req := httptest.NewRequest(http.MethodPost, "/v1/fx", nil)
	req.Header.Set("X-API-Key", "fx-key")
	w := httptest.NewRecorder()
	keyed.ServeHTTP(w, req)
	if w.Code != 405 || w.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("POST: %d allow=%q %s", w.Code, w.Header().Get("Allow"), w.Body.String())
	}
}

func TestDBFxSourceRequiresDatabase(t *testing.T) {
	if _, err := NewDBFxSource(nil); err == nil {
		t.Fatal("nil database accepted")
	}
	var zero DBFxSource
	if _, err := zero.LatestTicks(context.Background(), nil, fxNow); err == nil {
		t.Fatal("zero-value source accepted")
	}
}

// Runs only with LOCHIN_TEST_DATABASE_URL set and migration 006 applied
// (disposable DB; skipped when fx_ticks is absent, e.g. a 001-005 DB),
// following the items_db_test / projector fx_test patterns.
func TestDBFxSourceLatestPerCurrency(t *testing.T) {
	dsn := os.Getenv("LOCHIN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("LOCHIN_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var ticksTable bool
	if err := db.QueryRowContext(ctx, `SELECT to_regclass('fx_ticks') IS NOT NULL`).Scan(&ticksTable); err != nil {
		t.Fatal(err)
	}
	if !ticksTable {
		t.Skip("fx_ticks absent (migration 006 not applied)")
	}
	source, err := NewDBFxSource(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	cleanup := func() {
		if _, err := db.ExecContext(ctx, `DELETE FROM fx_ticks WHERE source='fx-endpoint-test'`); err != nil {
			t.Fatal(err)
		}
	}
	cleanup()
	defer cleanup()
	seeds := []struct {
		currency string
		rate     string
		at       time.Time
	}{
		{"GRAM", "1000000", now.Add(-2 * time.Hour)},
		{"GRAM", "2000000", now.Add(-10 * time.Second)},
		{"GRAM", "3000000", now.Add(10 * time.Minute)}, // future beyond skew: excluded
		{"STARS", "5000", now.Add(-10 * time.Minute)},
		{"USDT", "998835", now},
	}
	for _, seed := range seeds {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO fx_ticks (currency, usd_micro_per_unit, observed_at, source)
			VALUES ($1, $2, $3, 'fx-endpoint-test')`, seed.currency, seed.rate, seed.at); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE fx_ticks SET usd_exact='2.00000025' WHERE source='fx-endpoint-test' AND currency='GRAM' AND usd_micro_per_unit=2000000`); err != nil {
		t.Fatal(err)
	}
	rates, err := source.LatestTicks(ctx, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	byCurrency := make(map[money.Currency]money.FxRate, len(rates))
	for _, rate := range rates {
		byCurrency[rate.Currency] = rate
	}
	if len(rates) != 3 || byCurrency[money.USDT].UsdMicroPerMajorUnit != "998835" || byCurrency[money.Gram].UsdMicroPerMajorUnit != "2000000" ||
		byCurrency[money.Gram].Decimal() != "2.00000025" || byCurrency[money.USDT].Decimal() != "0.998835" ||
		!byCurrency[money.Gram].ObservedAt.Equal(now.Add(-10*time.Second)) ||
		byCurrency[money.Stars].UsdMicroPerMajorUnit != "5000" {
		t.Fatalf("latest ticks=%+v", rates)
	}
	rates, err = source.LatestTicks(ctx, []money.Currency{money.Stars}, now)
	if err != nil || len(rates) != 1 || rates[0].Currency != money.Stars {
		t.Fatalf("filtered ticks=%+v err=%v", rates, err)
	}
	if _, err := source.LatestTicks(ctx, []money.Currency{money.USD}, now); err == nil {
		t.Fatal("USD tick request accepted")
	}
	many := make([]money.Currency, fxMaxCurrencies+1)
	for i := range many {
		many[i] = money.Gram
	}
	if _, err := source.LatestTicks(ctx, many, now); err == nil {
		t.Fatal("over-bound currency list accepted")
	}
}
