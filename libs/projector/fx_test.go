package projector

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/eventstore"
	"github.com/lochin-app/lochin/libs/money"
	"github.com/lochin-app/lochin/libs/normalize"
	"github.com/lochin-app/lochin/libs/sources"
)

// fakeFxLookup is the pure FxLookup double: it records the lookup instant
// so tests can prove event-time (not wall-clock) conversion, and returns a
// canned tick/absence/error.
type fakeFxLookup struct {
	rate    money.FxRate
	found   bool
	err     error
	calls   int
	gotCurr money.Currency
	gotAt   time.Time
}

func (f *fakeFxLookup) LatestRateAt(_ context.Context, _ FxQuerier, currency money.Currency, at time.Time) (money.FxRate, bool, error) {
	f.calls++
	f.gotCurr = currency
	f.gotAt = at
	return f.rate, f.found, f.err
}

func fakeRate(t *testing.T, currency, perMajor string, observedAt time.Time) money.FxRate {
	t.Helper()
	r, err := money.NewFxRate(currency, perMajor, observedAt, "fake-feed")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestListingPriceUSDWithFakeLookup(t *testing.T) {
	eventTime := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name        string
		currency    string
		priceNative string
		rate        money.FxRate
		found       bool
		lookupErr   error
		eventTime   any
		want        any // int64 micro, or nil for NULL
		wantErr     bool
	}{
		{
			name: "gram fresh tick populates", currency: "GRAM", priceNative: "1250000000000",
			rate: fakeRate(t, "GRAM", "1950000", eventTime.Add(-time.Second)), found: true,
			eventTime: eventTime, want: int64(2437500000),
		},
		{
			name: "stars fresh tick populates", currency: "STARS", priceNative: "140000",
			rate: fakeRate(t, "STARS", "10000", eventTime.Add(-time.Minute)), found: true,
			eventTime: eventTime, want: int64(1400000000),
		},
		{
			name: "no tick stays null", currency: "GRAM", priceNative: "1250000000000",
			found: false, eventTime: eventTime, want: nil,
		},
		{
			name: "stale tick stays null", currency: "GRAM", priceNative: "1250000000000",
			rate: fakeRate(t, "GRAM", "1950000", eventTime.Add(-money.FxFreshnessTTL-time.Second)), found: true,
			eventTime: eventTime, want: nil,
		},
		{
			name: "future tick stays null", currency: "GRAM", priceNative: "1250000000000",
			rate: fakeRate(t, "GRAM", "1950000", eventTime.Add(time.Second)), found: true,
			eventTime: eventTime, want: nil,
		},
		{
			name: "rounds to zero stays null", currency: "GRAM", priceNative: "1",
			rate: fakeRate(t, "GRAM", "1000", eventTime.Add(-time.Second)), found: true,
			eventTime: eventTime, want: nil, // BIGINT CHECK > 0: 0 micro is unstoreable
		},
		{
			name: "beyond int64 stays null", currency: "STARS", priceNative: "9999999999999999999",
			rate: fakeRate(t, "STARS", "2", eventTime.Add(-time.Second)), found: true,
			eventTime: eventTime, want: nil, // 19-digit money result, BIGINT overflow
		},
		{
			name: "beyond 38 digits stays null", currency: "STARS", priceNative: strings.Repeat("9", 38),
			rate: fakeRate(t, "STARS", "9999999999", eventTime.Add(-time.Second)), found: true,
			eventTime: eventTime, want: nil,
		},
		{
			name: "unusable event time stays null without lookup", currency: "GRAM", priceNative: "1250000000000",
			rate: fakeRate(t, "GRAM", "1950000", eventTime.Add(-time.Second)), found: true,
			eventTime: "2026-12-12T10:00:00Z", want: nil,
		},
		{
			name: "lookup error propagates", currency: "GRAM", priceNative: "1250000000000",
			found: false, lookupErr: errors.New("connection reset"), eventTime: eventTime, wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeFxLookup{rate: tc.rate, found: tc.found, err: tc.lookupErr}
			p := &Projector{fx: fake}
			got, err := p.listingPriceUSD(context.Background(), nil, tc.currency, tc.priceNative, tc.eventTime)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("got %v nil error, want propagated lookup error", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("err=%v, want nil", err)
			}
			if got != tc.want {
				t.Fatalf("got %v (%T), want %v", got, got, tc.want)
			}
			if tc.eventTime == eventTime {
				// Event-time correctness: the lookup instant is the
				// envelope event time, never wall-clock now.
				if fake.calls != 1 || !fake.gotAt.Equal(eventTime) {
					t.Fatalf("lookup calls=%d at=%v, want 1 call at event time %v", fake.calls, fake.gotAt, eventTime)
				}
				if string(fake.gotCurr) != tc.currency {
					t.Fatalf("lookup currency=%q, want %q", fake.gotCurr, tc.currency)
				}
			}
		})
	}
}

func TestListingPriceUSDInvalidPriceQuarantines(t *testing.T) {
	p := &Projector{fx: &fakeFxLookup{}}
	_, err := p.listingPriceUSD(context.Background(), nil, "GRAM", "12.34", time.Now())
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("err=%v, want ErrInvalid quarantine class", err)
	}
}

// Runs only with LOCHIN_TEST_DATABASE_URL set and migration 006 applied
// (disposable DB; skipped when fx_ticks is absent, e.g. a 001-005 DB).
// GRAM listing converts from the newest tick at/before its event time, a
// STARS listing with no tick stays NULL, and a price change whose event
// time is past the freshness TTL clears USD back to NULL.
func TestProjectorListingFXPopulation(t *testing.T) {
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
	store, err := eventstore.New(db)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	event1 := now.Add(-30 * time.Minute)  // listing.created event time
	tickFresh := event1.Add(-time.Minute) // 1m before event: fresh
	tickOlder := event1.Add(-time.Hour)   // superseded by tickFresh
	event2 := now.Add(-10 * time.Minute)  // price_changed: tick is 21m old > TTL
	for _, tick := range []struct {
		rate string
		at   time.Time
	}{{"1000000", tickOlder}, {"2000000", tickFresh}} {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO fx_ticks (currency, usd_micro_per_unit, observed_at, source)
			VALUES ('GRAM', $1, $2, 'fx-population-test')
			ON CONFLICT (currency, observed_at) DO NOTHING`, tick.rate, tick.at); err != nil {
			t.Fatal(err)
		}
	}
	appendEvent := func(e events.Event, err error) {
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.Append(ctx, e, now); err != nil {
			t.Fatal(err)
		}
	}
	collection := sources.Collection{GiftID: "5000000000000000031", Title: uptr("Fx Bloom"), Issued: uptr(uint32(10)), Total: uptr(uint32(100))}
	appendEvent(normalize.CollectionAdded(collection, event1, now))
	permille15, backdrop77 := uint16(15), uint32(77)
	mint := func(slug string, num uint32) {
		gift := sources.Gift{
			Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: event1},
			GiftID: collection.GiftID, Slug: slug, Num: num,
			Attributes: sources.Attributes{
				Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: &permille15}, DocumentID: "6000000000000000001"},
				Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000002"},
				Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: &backdrop77, Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
			},
		}
		appendEvent(normalize.ItemMinted(gift, events.OriginUpgrade, now))
	}
	mint("FxBloom-1", 1)
	mint("FxBloom-2", 2)
	gramListing := sources.Listing{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: event1},
		GiftID: collection.GiftID, Slug: "FxBloom-1", Num: 1,
		Market: "telegram", Currency: "GRAM", PriceNative: "1250000000000",
		ListedAt: event1.Add(-time.Hour), PriceChangedAt: event1,
	}
	appendEvent(normalize.ListingCreated(gramListing, now))
	starsListing := gramListing
	starsListing.Slug, starsListing.Num = "FxBloom-2", 2
	starsListing.Currency, starsListing.PriceNative = "STARS", "140000"
	appendEvent(normalize.ListingCreated(starsListing, now))

	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	usdOf := func(slug string) sql.NullInt64 {
		var v sql.NullInt64
		if err := db.QueryRowContext(ctx, `
			SELECT l.price_usd_micro FROM listings l
			JOIN items i ON i.item_id=l.item_id WHERE i.slug=$1`, slug).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	// 1250 GRAM at the newest pre-event tick ($2.00/GRAM): 2_500_000_000 micro.
	if got := usdOf("FxBloom-1"); !got.Valid || got.Int64 != 2500000000 {
		t.Fatalf("gram listing price_usd_micro=%v, want 2500000000", got)
	}
	// No STARS tick exists in this test (or any other): NULL, not fabricated.
	if got := usdOf("FxBloom-2"); got.Valid {
		t.Fatalf("stars listing price_usd_micro=%v, want NULL", got)
	}

	// Price change event is past the freshness TTL from the newest GRAM
	// tick: native price updates, USD clears to NULL.
	changed := gramListing
	changed.Meta.ObservedAt = event2
	changed.PriceNative = "1000000000000"
	changed.PriceChangedAt = event2
	oldPrice := "1250000000000"
	appendEvent(normalize.ListingPriceChanged(changed, &oldPrice, now))
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if got := usdOf("FxBloom-1"); got.Valid {
		t.Fatalf("stale-tick price change price_usd_micro=%v, want NULL", got)
	}
	var native string
	if err := db.QueryRowContext(ctx, `
		SELECT l.price_native::text FROM listings l
		JOIN items i ON i.item_id=l.item_id WHERE i.slug='FxBloom-1'`).Scan(&native); err != nil {
		t.Fatal(err)
	}
	if native != "1000000000000" {
		t.Fatalf("price_native=%s, want 1000000000000", native)
	}
}
