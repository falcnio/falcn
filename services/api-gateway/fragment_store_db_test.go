package gateway

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/money"
	_ "github.com/lib/pq"
)

// Runs only with LOCHIN_TEST_DATABASE_URL set (disposable DB, all migrations).
func TestDBFragmentStoreKeepsHistory(t *testing.T) {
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
	store, err := NewDBFragmentStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	price := func(decimal string) *money.Amount {
		amount, err := money.Parse("GRAM", decimal)
		if err != nil {
			t.Fatal(err)
		}
		return &amount
	}
	soon, later := now.Add(10*time.Minute), now.Add(48*time.Hour)
	list := []MarketName{
		{Username: "storedlater", Status: "auction", Price: price("5"), EndsAt: &later},
		{Username: "storedsoon", Status: "auction", Price: price("11"), EndsAt: &soon},
		{Username: "storedsoon", Status: "auction", Price: price("11"), EndsAt: &soon},
		{Username: "storedtaken", Status: "taken"},
	}
	if err := store.SaveNames(ctx, "username", list, now); err != nil {
		t.Fatal(err)
	}
	if _, due, err := store.NextDue(ctx, now); err != nil || due != "storedsoon" {
		t.Fatalf("the auction ending first is due first: %q %v", due, err)
	}
	if _, err := store.Page(ctx, "username", "storedsoon"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a list row is not a page: %v", err)
	}
	wallet := &FragmentWallet{Address: "EQDx-3VRDlJ_q1MUaqvudwoXrW9ymdHEUWHtFm-2r0iu_cm6", Name: "dope.ton"}
	page := FragmentPage{
		Username: "storedsoon", Status: "auction", MinimumBid: price("11"), EndsAt: &soon, Source: "fragment.com", ObservedAt: now,
		Bids:      []FragmentEntry{{Price: price("10"), At: now.Add(-time.Hour), Wallet: wallet}},
		Ownership: []FragmentEntry{{Transferred: true, At: now.Add(-24 * time.Hour)}},
		Offers:    []FragmentEntry{},
	}
	if err := store.SavePage(ctx, page); err != nil {
		t.Fatal(err)
	}
	// The next read shows a newer bid only: the older one stays.
	page.ObservedAt = now.Add(time.Minute)
	page.Bids = []FragmentEntry{{Price: price("12.000000001"), At: now, Wallet: wallet}}
	if err := store.SavePage(ctx, page); err != nil {
		t.Fatal(err)
	}
	if err := store.SavePage(ctx, page); err != nil {
		t.Fatal(err)
	}
	held, err := store.Page(ctx, "username", "storedsoon")
	if err != nil || len(held.Bids) != 2 || len(held.Ownership) != 1 || held.Bids[0].Price.Decimal() != "12.000000001" || held.Bids[1].Wallet.Name != "dope.ton" || !held.Ownership[0].Transferred || held.Ownership[0].Wallet != nil {
		t.Fatalf("history: %+v %v", held, err)
	}
	names, err := store.Stored(ctx, "username", "auction", "storedlater", 10)
	if err != nil || len(names) != 1 || names[0].Username != "storedsoon" || names[0].Price.Decimal() != "11.000000000" {
		t.Fatalf("stored: %+v %v", names, err)
	}
	if err := store.Tried(ctx, "username", "storedlater", now); err != nil {
		t.Fatal(err)
	}
	if _, due, err := store.NextDue(ctx, now.Add(time.Minute)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nothing is due just after reading: %q %v", due, err)
	}
	// Numbers share the tables, apart from usernames.
	if err := store.SaveNames(ctx, "number", []MarketName{{Number: "88801920168", Status: "auction", Price: price("12603"), EndsAt: &later}}, now); err != nil {
		t.Fatal(err)
	}
	if kind, due, err := store.NextDue(ctx, now.Add(time.Minute)); err != nil || kind != "number" || due != "88801920168" {
		t.Fatalf("number due: %s %q %v", kind, due, err)
	}
	if err := store.SavePage(ctx, FragmentPage{Number: "88801920168", Status: "auction", ObservedAt: now.Add(time.Minute), Bids: page.Bids}); err != nil {
		t.Fatal(err)
	}
	if number, err := store.Page(ctx, "number", "88801920168"); err != nil || len(number.Bids) != 1 || number.Number != "88801920168" {
		t.Fatalf("number page: %+v %v", number, err)
	}
	if numbers, err := store.Stored(ctx, "number", "", "", 10); err != nil || len(numbers) != 1 || numbers[0].Number != "88801920168" || numbers[0].Username != "" {
		t.Fatalf("stored numbers: %+v %v", numbers, err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM fragment_names WHERE value LIKE 'stored%' OR value = '88801920168'`); err != nil {
		t.Fatal(err)
	}
}

// Runs only with LOCHIN_TEST_DATABASE_URL set (disposable DB, all migrations).
func TestDBFragmentStoreKeepsGiftHistory(t *testing.T) {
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
	store, err := NewDBFragmentStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	const slug = "storedgift-1"
	clean := func() {
		if _, err := db.ExecContext(ctx, `DELETE FROM fragment_gifts WHERE slug = $1`, slug); err != nil {
			t.Fatal(err)
		}
	}
	clean()
	defer clean()
	if _, err := store.Gift(ctx, slug); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nothing read yet: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	minted, second := now.Add(-48*time.Hour), now.Add(-24*time.Hour)
	wallet := func(tag, name string) *FragmentWallet {
		return &FragmentWallet{Address: giftAddress(tag), Name: name}
	}
	first := FragmentGift{
		Slug: slug, Owner: wallet("Buyer", ""), MintedAt: &minted, Source: "fragment.com", ObservedAt: now,
		// Two changes of one second, newest first.
		Ownership: []FragmentEntry{
			{At: second, Transferred: true, Wallet: wallet("Buyer", "")},
			{At: second, Transferred: true, Wallet: wallet("Market", "")},
			{At: minted, Minted: true, Wallet: wallet("Minter", "fixture.ton")},
		},
	}
	if err := store.SaveGift(ctx, first); err != nil {
		t.Fatal(err)
	}
	// A later page is cut off: no mint, one new change and one already held.
	sale, err := money.Parse("GRAM", "12.5")
	if err != nil {
		t.Fatal(err)
	}
	later := FragmentGift{
		Slug: slug, Owner: wallet("Holder", ""), SalePrice: &sale, MoreOwnership: true, Source: "fragment.com", ObservedAt: now.Add(time.Hour),
		Ownership: []FragmentEntry{{At: now, Price: &sale, Wallet: wallet("Holder", "")}, first.Ownership[0]},
	}
	for range 2 {
		if err := store.SaveGift(ctx, later); err != nil {
			t.Fatal(err)
		}
	}
	held, err := store.Gift(ctx, slug)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, entry := range held.Ownership {
		got = append(got, entry.Wallet.Address)
	}
	want := []string{giftAddress("Holder"), giftAddress("Buyer"), giftAddress("Market"), giftAddress("Minter")}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("history order: %v", got)
	}
	if held.Owner.Address != giftAddress("Holder") || held.MintedAt == nil || !held.MintedAt.Equal(minted) || !held.MoreOwnership ||
		held.Ownership[0].Price.Decimal() != "12.500000000" || !held.Ownership[3].Minted || held.Ownership[3].Wallet.Name != "fixture.ton" {
		t.Fatalf("held: %+v", held)
	}
	// An older read does not replace a newer page.
	if err := store.SaveGift(ctx, first); err != nil {
		t.Fatal(err)
	}
	if held, err = store.Gift(ctx, slug); err != nil || held.Owner.Address != giftAddress("Holder") {
		t.Fatalf("older read won: %v %+v", err, held)
	}
}
