package projector

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/eventstore"
	"github.com/lochin-app/lochin/libs/normalize"
	"github.com/lochin-app/lochin/libs/sources"
)

func uptr[T any](v T) *T { return &v }

// Runs only with LOCHIN_TEST_DATABASE_URL set (disposable DB, migrations 001-004 applied).
func TestProjectorNameFlow(t *testing.T) {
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
	proj, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	observed := now.Add(-time.Minute)
	wallet := "0:" + strings.Repeat("9", 64)
	price := "500000000000"
	gram := "GRAM"
	appendName := func(p events.NameStateChangedPayload) {
		event, err := normalize.NameStateChanged(p, "ton", observed, now)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.Append(ctx, event, now); err != nil {
			t.Fatal(err)
		}
	}
	appendName(events.NameStateChangedPayload{Kind: "username", Value: "alice_1", ToState: "auction", PriceNative: &price, Currency: &gram})
	appendName(events.NameStateChangedPayload{Kind: "number", Value: "88812345678", ToState: "owned", OwnerWallet: &wallet})
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	var state int
	var owner sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT state, owner_wallet FROM names WHERE kind=2 AND value='88812345678'`).Scan(&state, &owner); err != nil {
		t.Fatal(err)
	}
	if state != 4 || !owner.Valid || owner.String != wallet {
		t.Fatalf("number row state=%d owner=%v", state, owner)
	}
	if err := db.QueryRowContext(ctx, `SELECT state FROM names WHERE kind=1 AND value='alice_1'`).Scan(&state); err != nil || state != 2 {
		t.Fatalf("username row state=%d err=%v, want auction=2", state, err)
	}
	// Transition auction -> owned with wallet applies once.
	appendName(events.NameStateChangedPayload{Kind: "username", Value: "alice_1", FromState: func() *string { s := "auction"; return &s }(), ToState: "owned", OwnerWallet: &wallet})
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	var priceAfter sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT state, price_native::text FROM names WHERE kind=1 AND value='alice_1'`).Scan(&state, &priceAfter); err != nil {
		t.Fatal(err)
	}
	if state != 4 || priceAfter.Valid {
		t.Fatalf("username after transition state=%d price=%v, want owned=4 null price", state, priceAfter)
	}
}

// Runs only with LOCHIN_TEST_DATABASE_URL set (disposable DB, migrations
// 001-004 applied).
func TestProjectorListingFlow(t *testing.T) {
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
	proj, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	observed := now.Add(-time.Minute)
	collection := sources.Collection{GiftID: "5000000000000000009", Title: uptr("Listing Bloom"), Issued: uptr(uint32(10)), Total: uptr(uint32(100))}
	appendEvent := func(e events.Event, err error) {
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.Append(ctx, e, now); err != nil {
			t.Fatal(err)
		}
	}
	appendEvent(normalize.CollectionAdded(collection, observed, now))
	permille15, backdrop77 := uint16(15), uint32(77)
	gift := sources.Gift{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: collection.GiftID, Slug: "ListingBloom-1", Num: 1,
		Attributes: sources.Attributes{
			Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: &permille15}, DocumentID: "6000000000000000001"},
			Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000002"},
			Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: &backdrop77, Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
		},
	}
	appendEvent(normalize.ItemMinted(gift, events.OriginUpgrade, now))
	listing := sources.Listing{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: collection.GiftID, Slug: "ListingBloom-1", Num: 1,
		Market: "telegram", Currency: "STARS", PriceNative: "140000",
		ListedAt: observed.Add(-time.Hour), PriceChangedAt: observed.Add(-time.Minute),
	}
	appendEvent(normalize.ListingCreated(listing, now))

	applied, _, err := proj.Apply(ctx, 100)
	if err != nil || applied != 3 {
		t.Fatalf("apply created flow: applied=%d err=%v", applied, err)
	}
	var price string
	var status int
	if err := db.QueryRowContext(ctx, `SELECT price_native::text, status FROM listings WHERE item_id=(SELECT item_id FROM items WHERE slug='ListingBloom-1')`).Scan(&price, &status); err != nil {
		t.Fatal(err)
	}
	if price != "140000" || status != 1 {
		t.Fatalf("listing row price=%s status=%d", price, status)
	}

	changed := listing
	changed.PriceNative = "120000"
	changed.PriceChangedAt = observed
	oldPrice := "140000"
	appendEvent(normalize.ListingPriceChanged(changed, &oldPrice, now))
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT price_native::text FROM listings WHERE item_id=(SELECT item_id FROM items WHERE slug='ListingBloom-1')`).Scan(&price); err != nil || price != "120000" {
		t.Fatalf("after price change price=%s err=%v", price, err)
	}

	appendEvent(normalize.ListingRemoved(collection.GiftID, "ListingBloom-1", 1, "telegram", events.ListingRemovedDelisted, &changed.PriceNative, "telegram", observed, now))
	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT status FROM listings WHERE item_id=(SELECT item_id FROM items WHERE slug='ListingBloom-1')`).Scan(&status); err != nil || status != 3 {
		t.Fatalf("after removal status=%d err=%v, want cancelled=3", status, err)
	}
}

// Runs only with LOCHIN_TEST_DATABASE_URL set (disposable DB, migrations
// 001-004 applied). Skipped elsewhere.
func TestProjectorCatalogFlow(t *testing.T) {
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
	proj, err := New(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	observed := now.Add(-time.Minute)

	collection := sources.Collection{GiftID: "5000000000000000001", Title: uptr("Fixture Bloom"), Issued: uptr(uint32(10)), Total: uptr(uint32(100))}
	added, err := normalize.CollectionAdded(collection, observed, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Append(ctx, added, now); err != nil {
		t.Fatal(err)
	}
	supplyNext := collection
	supplyNext.Issued = uptr(uint32(11))
	supply, err := normalize.SupplyChanged(collection, supplyNext, observed, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Append(ctx, supply, now); err != nil {
		t.Fatal(err)
	}
	gift := sources.Gift{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: collection.GiftID, Slug: "FixtureBloom-1", Num: 1,
		Attributes: sources.Attributes{
			Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: uptr(uint16(15))}, DocumentID: "6000000000000000001"},
			Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000002"},
			Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: uptr(uint32(77)), Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
		},
	}
	minted, err := normalize.ItemMinted(gift, events.OriginUpgrade, now)
	if err != nil {
		t.Fatal(err)
	}
	mintedSeq, _, err := store.Append(ctx, minted, now)
	if err != nil {
		t.Fatal(err)
	}

	applied, skipped, err := proj.Apply(ctx, 100)
	if err != nil || applied != 3 || skipped != 0 {
		t.Fatalf("apply: applied=%d skipped=%d err=%v", applied, skipped, err)
	}
	var slugPrefix, generatedID sql.NullString
	var issued, total sql.NullInt64
	var itemLastSeq uint64
	var ownerKind int
	if err := db.QueryRowContext(ctx, `SELECT slug_prefix, id, issued, total FROM collections WHERE gift_id=$1`, 5000000000000000001).
		Scan(&slugPrefix, &generatedID, &issued, &total); err != nil {
		t.Fatal(err)
	}
	if !slugPrefix.Valid || slugPrefix.String != "FixtureBloom" || !issued.Valid || issued.Int64 != 11 || !total.Valid || total.Int64 != 100 {
		t.Fatalf("collection row: prefix=%v id=%v issued=%v total=%v", slugPrefix, generatedID, issued, total)
	}
	if err := db.QueryRowContext(ctx, `SELECT last_seq, owner_kind FROM items WHERE gift_id=$1 AND num=1`, 5000000000000000001).
		Scan(&itemLastSeq, &ownerKind); err != nil {
		t.Fatal(err)
	}
	if itemLastSeq != mintedSeq.Seq || ownerKind != 3 {
		t.Fatalf("item last_seq=%d owner_kind=%d, want seq=%d hidden=3", itemLastSeq, ownerKind, mintedSeq.Seq)
	}
	var attrCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM attributes WHERE gift_id=$1`, 5000000000000000001).Scan(&attrCount); err != nil || attrCount != 3 {
		t.Fatalf("attributes=%d err=%v", attrCount, err)
	}

	// Second run is a no-op: checkpoint already at the end.
	applied, skipped, err = proj.Apply(ctx, 100)
	if err != nil || applied != 0 || skipped != 0 {
		t.Fatalf("replay apply: applied=%d skipped=%d err=%v", applied, skipped, err)
	}

	// Owner change with slug + wallet updates the item once.
	wallet := "0:" + strings.Repeat("3", 64)
	ownerEvent, err := normalize.OwnerChanged(sources.Transfer{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "ton", Provider: "tonapi", ObservedAt: now},
		TxHash: strings.Repeat("a", 64), LT: "99", Finality: events.Pending,
		EventTime:         now.Add(-time.Second),
		NFTAddress:        "0:" + strings.Repeat("1", 64),
		CollectionAddress: "0:" + strings.Repeat("c", 64),
		ToWallet:          &wallet,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	// Transfer-only events carry no slug; attach the known slug explicitly
	// (as a future NFT-to-slug mapping step would) via payload rewrite is
	// out of scope here, so this event must be skipped, not guessed.
	if _, _, err := store.Append(ctx, ownerEvent, now); err != nil {
		t.Fatal(err)
	}
	applied, skipped, err = proj.Apply(ctx, 100)
	if err != nil || applied != 0 || skipped != 1 {
		t.Fatalf("owner-skip apply: applied=%d skipped=%d err=%v", applied, skipped, err)
	}

	// Slug-less transfers resolve through the item's NFT address once the
	// item is minted with that address: a fresh transfer applies by lookup.
	gift2 := gift
	gift2.Slug = "FixtureBloom-2"
	gift2.Num = 2
	nftAddress := "0:" + strings.Repeat("1", 64)
	gift2.NFTAddress = &nftAddress
	minted2, err := normalize.ItemMinted(gift2, events.OriginUpgrade, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Append(ctx, minted2, now); err != nil {
		t.Fatal(err)
	}
	transfer2, err := normalize.OwnerChanged(sources.Transfer{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "ton", Provider: "toncenter", ObservedAt: now},
		TxHash: strings.Repeat("b", 64), LT: "100", Finality: events.Pending,
		EventTime:         now.Add(-time.Second),
		NFTAddress:        nftAddress,
		CollectionAddress: "0:" + strings.Repeat("c", 64),
		ToWallet:          &wallet,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Append(ctx, transfer2, now); err != nil {
		t.Fatal(err)
	}
	applied, skipped, err = proj.Apply(ctx, 100)
	if err != nil || applied != 2 || skipped != 0 {
		t.Fatalf("nft-resolved apply: applied=%d skipped=%d err=%v", applied, skipped, err)
	}
	var ownerKind2 int
	var ownerWallet sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT owner_kind, owner_wallet FROM items WHERE gift_id=$1 AND num=2`, 5000000000000000001).Scan(&ownerKind2, &ownerWallet); err != nil {
		t.Fatal(err)
	}
	if ownerKind2 != 2 || !ownerWallet.Valid || ownerWallet.String != wallet {
		t.Fatalf("item2 owner kind=%d wallet=%v, want ton_wallet %s", ownerKind2, ownerWallet, wallet)
	}
}
