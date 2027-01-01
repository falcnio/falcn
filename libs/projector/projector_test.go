package projector

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/eventstore"
	"github.com/falcnio/falcn/libs/normalize"
	"github.com/falcnio/falcn/libs/sources"
)

func uptr[T any](v T) *T { return &v }

// Runs only with LOCHIN_TEST_DATABASE_URL set (disposable DB, migrations 001-005 applied).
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
// 001-005 applied).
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
// 001-005 applied). Skipped elsewhere.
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
	// HIGH-5 regression: transfer2 is finality=pending, so it must write
	// ONLY pending_owner_*; the current owner stays hidden (kind=3, no
	// wallet) exactly as minted. Requires migration 005 pending columns.
	var ownerKind2 int
	var ownerWallet sql.NullString
	var pendingKind sql.NullInt64
	var pendingWallet sql.NullString
	var pendingCheckedAt sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT owner_kind, owner_wallet, pending_owner_kind, pending_owner_wallet, pending_owner_checked_at FROM items WHERE gift_id=$1 AND num=2`, 5000000000000000001).Scan(&ownerKind2, &ownerWallet, &pendingKind, &pendingWallet, &pendingCheckedAt); err != nil {
		t.Fatal(err)
	}
	if ownerKind2 != 3 || ownerWallet.Valid {
		t.Fatalf("item2 after pending owner kind=%d wallet=%v, want hidden=3 null wallet", ownerKind2, ownerWallet)
	}
	if !pendingKind.Valid || pendingKind.Int64 != 2 || !pendingWallet.Valid || pendingWallet.String != wallet || !pendingCheckedAt.Valid {
		t.Fatalf("item2 pending kind=%v wallet=%v checked=%v, want 2/%s/set", pendingKind, pendingWallet, pendingCheckedAt, wallet)
	}

	// The final confirmation (same transfer coordinates, finality=final,
	// supersedes transfer2) becomes current ownership and clears pending_*.
	finalTransfer, err := normalize.OwnerChanged(sources.Transfer{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "ton", Provider: "toncenter", ObservedAt: now},
		TxHash: strings.Repeat("b", 64), LT: "100", Finality: events.Final,
		EventTime:         now.Add(-time.Second),
		NFTAddress:        nftAddress,
		CollectionAddress: "0:" + strings.Repeat("c", 64),
		ToWallet:          &wallet,
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Append(ctx, finalTransfer, now); err != nil {
		t.Fatal(err)
	}
	res, err := proj.ApplyDetailed(ctx, 100)
	if err != nil || res.Applied != 1 || res.Skipped != 0 || res.Quarantined != 0 {
		t.Fatalf("final owner apply: res=%+v err=%v, want applied=1", res, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT owner_kind, owner_wallet, pending_owner_kind, pending_owner_wallet, pending_owner_checked_at FROM items WHERE gift_id=$1 AND num=2`, 5000000000000000001).Scan(&ownerKind2, &ownerWallet, &pendingKind, &pendingWallet, &pendingCheckedAt); err != nil {
		t.Fatal(err)
	}
	if ownerKind2 != 2 || !ownerWallet.Valid || ownerWallet.String != wallet {
		t.Fatalf("item2 after final owner kind=%d wallet=%v, want ton_wallet %s", ownerKind2, ownerWallet, wallet)
	}
	if pendingKind.Valid || pendingWallet.Valid || pendingCheckedAt.Valid {
		t.Fatalf("item2 pending after final kind=%v wallet=%v checked=%v, want all null", pendingKind, pendingWallet, pendingCheckedAt)
	}
}

// Runs only with LOCHIN_TEST_DATABASE_URL set (disposable DB, migrations
// 001-005 applied, in particular projection_quarantine from 005).
// HIGH-2 + slug-prefix + unprojected-family regression: a poison
// item.minted={} and a wrong-case listing slug are quarantined without
// wedging the batch, valid neighbours apply, a known-but-unprojected
// family is an explicit counted skip, and the checkpoint advances past
// all of them exactly once.
func TestProjectorPoisonAndSlugMismatch(t *testing.T) {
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
	appendEvent := func(e events.Event) events.Event {
		stored, _, err := store.Append(ctx, e, now)
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	rawEvent := func(typ, key string) events.Event {
		id, err := events.ID("telegram", key)
		if err != nil {
			t.Fatal(err)
		}
		return events.Event{
			Envelope: events.Envelope{
				EventID: id, EventType: typ, AssetType: events.Gift,
				EventTime: observed, IngestedAt: now, Source: "telegram",
				Finality: events.Final, SchemaVersion: 1,
			},
			Payload: []byte(`{}`),
		}
	}

	collection := sources.Collection{GiftID: "5000000000000000021", Title: uptr("Poison Bloom"), Issued: uptr(uint32(10)), Total: uptr(uint32(100))}
	added, err := normalize.CollectionAdded(collection, observed, now)
	if err != nil {
		t.Fatal(err)
	}
	appendEvent(added)
	// Seed the poison row through append_event SQL directly: Lane 1's
	// eventstore now rejects typed-invalid payloads at append, but the
	// projector must still survive poison sequenced before that hardening
	// (or by direct append_event callers). append_event is the same
	// sequencer the store uses, so seq allocation/dedup stay realistic.
	appendRawViaSQL := func(typ, key string) events.Event {
		id, err := events.ID("telegram", key)
		if err != nil {
			t.Fatal(err)
		}
		var seq uint64
		var deduped bool
		if err := db.QueryRowContext(ctx, `SELECT seq, deduped FROM append_event($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			id, typ, "gift", observed, now, "telegram", "final", 1, nil, []byte(`{}`)).Scan(&seq, &deduped); err != nil {
			t.Fatal(err)
		}
		return events.Event{Envelope: events.Envelope{Seq: seq, EventID: id, EventType: typ}}
	}
	poison := appendRawViaSQL("item.minted", "phase1-poison-minted-0021")

	gift := sources.Gift{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: collection.GiftID, Slug: "PoisonBloom-1", Num: 1,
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
	appendEvent(minted)

	// Wrong-case slug prefix: must quarantine, never attach to PoisonBloom-1.
	listing := sources.Listing{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: collection.GiftID, Slug: "poisonbloom-1", Num: 1,
		Market: "telegram", Currency: "STARS", PriceNative: "140000",
		ListedAt: observed.Add(-time.Hour), PriceChangedAt: observed.Add(-time.Minute),
	}
	listingEvent, err := normalize.ListingCreated(listing, now)
	if err != nil {
		t.Fatal(err)
	}
	listingEvent = appendEvent(listingEvent)

	// Known type this projector version does not project: counted skip.
	sale := appendEvent(rawEvent("sale.completed", "phase1-unprojected-sale-0021"))

	res, err := proj.ApplyDetailed(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied != 2 || res.Quarantined != 2 || res.Skipped != 1 || res.Unprojected != 1 || res.UnknownItem != 0 || res.UnknownType != 0 {
		t.Fatalf("poison batch res=%+v, want applied=2 quarantined=2 skipped=1 unprojected=1", res)
	}
	// Legacy view of the same batch: skipped includes quarantined.
	if res.LegacySkipped() != 3 {
		t.Fatalf("LegacySkipped=%d, want 3", res.LegacySkipped())
	}
	var poisonReason string
	var poisonSeq uint64
	if err := db.QueryRowContext(ctx, `SELECT reason, seq FROM projection_quarantine WHERE event_id=$1`, poison.EventID).Scan(&poisonReason, &poisonSeq); err != nil {
		t.Fatal(err)
	}
	if poisonReason != "invalid_payload" || poisonSeq != poison.Seq {
		t.Fatalf("poison quarantine reason=%q seq=%d, want invalid_payload/%d", poisonReason, poisonSeq, poison.Seq)
	}
	var slugReason string
	var slugSeq uint64
	if err := db.QueryRowContext(ctx, `SELECT reason, seq FROM projection_quarantine WHERE event_id=$1`, listingEvent.EventID).Scan(&slugReason, &slugSeq); err != nil {
		t.Fatal(err)
	}
	if slugReason != "slug_prefix_mismatch" || slugSeq != listingEvent.Seq {
		t.Fatalf("slug quarantine reason=%q seq=%d, want slug_prefix_mismatch/%d", slugReason, slugSeq, listingEvent.Seq)
	}
	var listingCount int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM listings l JOIN items i ON i.item_id=l.item_id WHERE i.gift_id=5000000000000000021`).Scan(&listingCount); err != nil {
		t.Fatal(err)
	}
	if listingCount != 0 {
		t.Fatalf("listings=%d, want 0 (wrong-case slug must not attach)", listingCount)
	}
	var checkpoint uint64
	if err := db.QueryRowContext(ctx, `SELECT last_seq FROM projection_checkpoints WHERE projection='catalog-items' AND version=1 AND partition_key='all'`).Scan(&checkpoint); err != nil {
		t.Fatal(err)
	}
	if checkpoint != sale.Seq {
		t.Fatalf("checkpoint=%d, want sale seq=%d (advanced past poison/quarantine/skip)", checkpoint, sale.Seq)
	}
	// Checkpoint never rewinds or reprocesses: second run is a no-op.
	res2, err := proj.ApplyDetailed(ctx, 100)
	if err != nil || res2 != (Result{}) {
		t.Fatalf("second apply res=%+v err=%v, want zero result", res2, err)
	}
}

// A gift can be seen before its collection's catalog entry, leaving a row
// without a title. The later name must still be recorded.
func TestProjectorFillsLateCollectionTitle(t *testing.T) {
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
	const giftID = "5000000000000000991"
	if _, err := db.ExecContext(ctx, `INSERT INTO collections (gift_id, id) VALUES ($1, $2) ON CONFLICT (gift_id) DO UPDATE SET title=NULL`, giftID, "gift-"+giftID); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	title := "Late Name"
	event, err := normalize.CollectionAdded(sources.Collection{GiftID: giftID, Title: &title}, now.Add(-time.Minute), now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Append(ctx, event, now); err != nil {
		t.Fatal(err)
	}
	if _, _, err := proj.Apply(ctx, 1000); err != nil {
		t.Fatal(err)
	}
	var stored sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT title FROM collections WHERE gift_id=$1`, giftID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored.String != title {
		t.Fatalf("title = %q", stored.String)
	}
}

// A gift read from the chain and from Telegram is one item, whichever read came
// first. Runs only with LOCHIN_TEST_DATABASE_URL set.
func TestProjectorChainMintedGiftStaysOneItem(t *testing.T) {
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
	const giftID = "5000000000000000777"
	now := time.Now().UTC().Truncate(time.Second)
	observed := now.Add(-time.Minute)
	address := func(c string) string { return "0:" + strings.Repeat("7c"+c, 21) + "7" }
	appendEvent := func(event events.Event, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.Append(ctx, event, now); err != nil {
			t.Fatal(err)
		}
	}
	apply := func() {
		t.Helper()
		for {
			result, err := proj.ApplyDetailed(ctx, 100)
			if err != nil || result.Quarantined != 0 {
				var detail string
				_ = db.QueryRowContext(ctx, `SELECT q.reason || ' ' || e.event_type || ' ' || e.payload::text
					FROM projection_quarantine q JOIN events e USING (event_id) ORDER BY q.seq DESC LIMIT 1`).Scan(&detail)
				t.Fatalf("apply: %+v %v %s", result, err, detail)
			}
			if result.Applied+result.Skipped == 0 {
				return
			}
		}
	}
	colors := sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}
	telegram := func(num uint32, custody string, nft *string) {
		t.Helper()
		appendEvent(normalize.ItemMinted(sources.Gift{
			Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
			GiftID: giftID, Slug: fmt.Sprintf("ChainBloom-%d", num), Num: num, NFTAddress: nft, Custody: custody,
			Attributes: sources.Attributes{
				Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: uptr(uint16(15))}, DocumentID: "11"},
				Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Permille: uptr(uint16(30))}, DocumentID: "22"},
				Backdrop: sources.Attribute{Name: "Slate", Rarity: sources.Rarity{Permille: uptr(uint16(20))}, BackdropID: uptr(uint32(7)), Colors: &colors},
			},
		}, events.OriginUpgrade, now))
	}
	chain := func(num uint32, model, nft string) {
		t.Helper()
		appendEvent(normalize.ChainMinted(normalize.ChainGift{
			GiftID: giftID, Slug: fmt.Sprintf("ChainBloom-%d", num), Num: num, NFTAddress: nft,
			Origin: events.OriginUpgrade, ObservedAt: observed,
			Attributes: events.MintedAttributes{
				Model:    events.MintedAttribute{Name: model, RarityPermille: uptr(uint16(15)), DocumentID: "11"},
				Pattern:  events.MintedAttribute{Name: "Orbit", RarityPermille: uptr(uint16(30)), DocumentID: "22"},
				Backdrop: events.MintedAttribute{Name: "Slate", RarityPermille: uptr(uint16(20)), BackdropID: uptr(uint32(7)), Colors: &events.MintedColors{Center: colors.Center, Edge: colors.Edge, Pattern: colors.Pattern, Text: colors.Text}},
			},
		}, now))
	}
	type row struct {
		state, ownerKind int
		nft, wallet      string
	}
	read := func(num uint32) (got row) {
		t.Helper()
		if err := db.QueryRowContext(ctx, `SELECT state, owner_kind, COALESCE(nft_address,''), COALESCE(owner_wallet,'')
			FROM items WHERE gift_id=$1 AND num=$2`, giftID, num).Scan(&got.state, &got.ownerKind, &got.nft, &got.wallet); err != nil {
			t.Fatal(err)
		}
		return got
	}

	// Telegram first, before either gift had an address.
	telegram(1, sources.CustodyInTelegram, nil)
	telegram(2, sources.CustodyInTelegram, nil)
	apply()
	// The chain adds the address where the traits agree, and nowhere else.
	chain(1, "Alpha", address("1"))
	chain(2, "Beta", address("2"))
	// A gift first seen on chain, with its holder, then read from Telegram.
	chain(3, "Alpha", address("3"))
	wallet := address("9")
	appendEvent(normalize.HolderObserved(normalize.Holder{
		Slug: "ChainBloom-3", NFTAddress: address("3"), CollectionAddress: address("c"), Wallet: wallet, ObservedAt: observed,
	}, now))
	apply()
	nft := address("3")
	telegram(3, sources.CustodyHosted, &nft)
	apply()

	for num, want := range map[uint32]row{
		1: {state: 1, ownerKind: 3, nft: address("1")},
		2: {state: 1, ownerKind: 3},
		3: {state: 3, ownerKind: 2, nft: address("3"), wallet: wallet},
	} {
		if got := read(num); got != want {
			t.Errorf("ChainBloom-%d = %+v, want %+v", num, got, want)
		}
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM items WHERE gift_id=$1`, giftID).Scan(&count); err != nil || count != 3 {
		t.Fatalf("items=%d err=%v", count, err)
	}
}
