package gateway

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/eventstore"
	"github.com/lochin-app/lochin/libs/normalize"
	"github.com/lochin-app/lochin/libs/projector"
)

type fakeNameSource struct{}

func (fakeNameSource) Ready(context.Context) error { return nil }
func (fakeNameSource) IndexSeq(context.Context) (uint64, error) {
	return 3, nil
}
func (fakeNameSource) Name(_ context.Context, kind, value string) (NameDetail, error) {
	if kind == "username" && value == "alice_1" {
		return NameDetail{Kind: kind, Value: value, State: "auction"}, nil
	}
	return NameDetail{}, ErrNotFound
}
func (fakeNameSource) Names(context.Context, string, *string, *string, int) (NamePage, error) {
	return NamePage{Names: []NameDetail{{Kind: "username", Value: "alice_1", State: "auction"}}}, nil
}

func TestNameHandlersWithFakeSource(t *testing.T) {
	s := New(Options{Names: fakeNameSource{}, AllowInsecureNoAuth: true})
	w := getItems(s, "/v1/usernames/Alice_1")
	if w.Code != 200 {
		t.Fatalf("normalized username: %d %s", w.Code, w.Body.String())
	}
	if w := getItems(s, "/v1/usernames/1bad!"); w.Code != 400 {
		t.Fatalf("invalid username: %d", w.Code)
	}
	if w := getItems(s, "/v1/numbers/888123"); w.Code != 404 {
		t.Fatalf("unknown number: %d", w.Code)
	}
	if w := getItems(s, "/v1/numbers/+888123"); w.Code != 404 {
		// ids.Number strips '+' so this reaches lookup and misses.
		t.Fatalf("plus number: %d %s", w.Code, w.Body.String())
	}
	if w := getItems(s, "/v1/usernames?state=bogus"); w.Code != 400 {
		t.Fatalf("bad state filter: %d", w.Code)
	}
	plain := New(Options{AllowInsecureNoAuth: true})
	if w := getItems(plain, "/v1/usernames/alice_1"); w.Code != 503 {
		t.Fatalf("no source: %d", w.Code)
	}
}

// Runs only with LOCHIN_TEST_DATABASE_URL set (disposable DB, migrations 001-004 applied).
func TestDBNameSourceReadsProjectedState(t *testing.T) {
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
	store, err := eventstore.New(db)
	if err != nil {
		t.Fatal(err)
	}
	proj, err := projector.New(db)
	if err != nil {
		t.Fatal(err)
	}
	source, err := NewDBNameSource(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	observed := now.Add(-time.Minute)
	price := "500000000000"
	gram := "GRAM"
	event, err := normalize.NameStateChanged(events.NameStateChangedPayload{Kind: "username", Value: "alice_1", ToState: "auction", PriceNative: &price, Currency: &gram}, "ton", observed, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Append(ctx, event, now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	detail, err := source.Name(ctx, "username", "alice_1")
	if err != nil {
		t.Fatal(err)
	}
	if detail.State != "auction" || detail.Price == nil || detail.Price.Decimal() != "500.000000000" {
		t.Fatalf("detail=%+v price=%v", detail, detail.Price)
	}
	page, err := source.Names(ctx, "username", nil, nil, 10)
	if err != nil || len(page.Names) != 1 {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	if _, err := source.Name(ctx, "username", "nobody"); err == nil {
		t.Fatal("unknown name accepted")
	}
}
