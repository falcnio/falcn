package projectorrunner

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/eventstore"
	"github.com/lochin-app/lochin/libs/normalize"
	libsprojector "github.com/lochin-app/lochin/libs/projector"
	"github.com/lochin-app/lochin/libs/sources"
)

func TestValidateRebuildGuards(t *testing.T) {
	cases := []struct {
		name                    string
		allow                   bool
		confirm, reason, actual string
		want                    error
	}{
		{name: "all guards pass", allow: true, confirm: "lochin_test", reason: "repair pending projection", actual: "lochin_test"},
		{name: "env opt-in missing", allow: false, confirm: "lochin_test", reason: "repair", actual: "lochin_test", want: ErrRebuildNotAllowed},
		{name: "empty reason", allow: true, confirm: "lochin_test", reason: "", actual: "lochin_test", want: ErrRebuildReasonRequired},
		{name: "whitespace reason", allow: true, confirm: "lochin_test", reason: "  \t ", actual: "lochin_test", want: ErrRebuildReasonRequired},
		{name: "empty confirm", allow: true, confirm: "", reason: "repair", actual: "lochin_test", want: ErrRebuildDBNameMismatch},
		{name: "mismatched confirm", allow: true, confirm: "lochin_prod", reason: "repair", actual: "lochin_test", want: ErrRebuildDBNameMismatch},
		{name: "case-differing confirm is a mismatch", allow: true, confirm: "LOCHIN_TEST", reason: "repair", actual: "lochin_test", want: ErrRebuildDBNameMismatch},
		{name: "confirm with surrounding space is a mismatch", allow: true, confirm: " lochin_test", reason: "repair", actual: "lochin_test", want: ErrRebuildDBNameMismatch},
		{name: "unknown actual database cannot confirm", allow: true, confirm: "lochin_test", reason: "repair", actual: "", want: ErrRebuildDBNameMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateRebuildGuards(tc.allow, tc.confirm, tc.reason, tc.actual)
			if tc.want == nil {
				if err != nil {
					t.Fatalf("ValidateRebuildGuards err=%v, want nil", err)
				}
				return
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("ValidateRebuildGuards err=%v, want %v", err, tc.want)
			}
			// Guard errors are fixed class strings; they must never
			// echo operator input back.
			if strings.Contains(err.Error(), tc.reason) && tc.reason != "" && tc.want != ErrRebuildReasonRequired {
				t.Fatalf("guard error leaked reason input: %q", err.Error())
			}
		})
	}
}

func TestRebuildAllowedFromLookup(t *testing.T) {
	lookup := func(value string) func(string) string {
		return func(key string) string {
			if key == envAllowRebuild {
				return value
			}
			return ""
		}
	}
	for value, want := range map[string]bool{
		"1":    true,
		"true": false,
		"0":    false,
		"":     false,
		" 1":   false,
		"1 ":   false,
		"yes":  false,
		"11":   false,
	} {
		if got := RebuildAllowedFromLookup(lookup(value)); got != want {
			t.Fatalf("RebuildAllowedFromLookup(%q)=%v, want %v", value, got, want)
		}
	}
	if RebuildAllowedFromLookup(nil) {
		t.Fatal("nil lookup must not allow a rebuild")
	}
}

func TestDBNameFromDSN(t *testing.T) {
	cases := []struct {
		name string
		dsn  string
		want string
	}{
		{name: "url with credentials and params", dsn: "postgres://user:s3cret@127.0.0.1:5432/lochin_test?sslmode=disable", want: "lochin_test"},
		{name: "url without port", dsn: "postgres://user@db.internal/lochin", want: "lochin"},
		{name: "url with escaped name", dsn: "postgres://user@host/my%20db", want: "my db"},
		{name: "keyword form", dsn: "host=127.0.0.1 port=5432 user=lochin dbname=lochin_test sslmode=disable", want: "lochin_test"},
		{name: "keyword quoted", dsn: "host=127.0.0.1 dbname='lochin test' sslmode=disable", want: "lochin test"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DBNameFromDSN(tc.dsn)
			if err != nil || got != tc.want {
				t.Fatalf("DBNameFromDSN=%q err=%v, want %q", got, err, tc.want)
			}
		})
	}
	for _, dsn := range []string{
		"",
		"   ",
		"postgres://user:s3cret@host:5432/",
		"postgres://user:s3cret@host:5432",
		"host=127.0.0.1 user=lochin",
		"dbname=",
		"dbname='unterminated",
		"not-a-dsn",
	} {
		if _, err := DBNameFromDSN(dsn); !errors.Is(err, ErrInvalid) {
			t.Fatalf("DBNameFromDSN(%q) err=%v, want ErrInvalid", dsn, err)
		}
	}
	// The parse error must never carry DSN material (passwords).
	_, err := DBNameFromDSN("postgres://user:s3cret@host:5432/")
	if err != nil && strings.Contains(err.Error(), "s3cret") {
		t.Fatalf("DBNameFromDSN error leaked DSN secret: %q", err.Error())
	}
}

func TestRebuildRejectsNilDBAndBadBatch(t *testing.T) {
	valid := RebuildOptions{AllowRebuild: true, ConfirmDBName: "lochin_test", Reason: "repair"}
	if _, err := Rebuild(context.Background(), nil, valid); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil db err=%v, want ErrInvalid", err)
	}
	badBatch := valid
	badBatch.BatchSize = MaxBatchSize + 1
	if _, err := Rebuild(context.Background(), nil, badBatch); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversize batch err=%v, want ErrInvalid", err)
	}
	// Guard failures are reported before any database is needed.
	if _, err := Rebuild(context.Background(), nil, RebuildOptions{}); !errors.Is(err, ErrRebuildNotAllowed) {
		t.Fatalf("no opt-in err=%v, want ErrRebuildNotAllowed", err)
	}
	noReason := valid
	noReason.Reason = " "
	if _, err := Rebuild(context.Background(), nil, noReason); !errors.Is(err, ErrRebuildReasonRequired) {
		t.Fatalf("blank reason err=%v, want ErrRebuildReasonRequired", err)
	}
}

// TestRebuildDryRunWithoutDBFailsClosed is the pure half of dry-run
// purity: a dry run is not a way to skip the guard/DB requirements,
// and with no database it cannot fabricate counts. The DB-backed
// half (counts/checkpoint/tables unchanged) is
// TestRebuildAgainstTestDB.
func TestRebuildDryRunWithoutDBFailsClosed(t *testing.T) {
	opts := RebuildOptions{AllowRebuild: true, ConfirmDBName: "lochin_test", Reason: "check only", DryRun: true}
	if _, err := Rebuild(context.Background(), nil, opts); !errors.Is(err, ErrInvalid) {
		t.Fatalf("dry-run without db err=%v, want ErrInvalid", err)
	}
	opts.AllowRebuild = false
	if _, err := Rebuild(context.Background(), nil, opts); !errors.Is(err, ErrRebuildNotAllowed) {
		t.Fatalf("dry-run without opt-in err=%v, want ErrRebuildNotAllowed (guards apply to dry runs too)", err)
	}
}

// rebuildSnapshotItem is an explicitly local pointer helper.
func rebuildPtr[T any](v T) *T { return &v }

type rebuildSnapshot struct {
	SlugPrefix     sql.NullString
	Issued         sql.NullInt64
	Total          sql.NullInt64
	ItemSlug       string
	OwnerKind      int
	OwnerWallet    sql.NullString
	PendingKind    sql.NullInt64
	PendingWallet  sql.NullString
	PendingChecked sql.NullTime
	ItemLastSeq    uint64
	AttrCount      int
	ListingCount   int
	ListingPrice   sql.NullString
	ListingStatus  sql.NullInt64
	NameState      int
	NameOwner      sql.NullString
	Checkpoint     uint64
}

func takeRebuildSnapshot(t *testing.T, ctx context.Context, db *sql.DB, giftID int64, slug, nameValue string) rebuildSnapshot {
	t.Helper()
	var snap rebuildSnapshot
	if err := db.QueryRowContext(ctx, `SELECT slug_prefix, issued, total FROM collections WHERE gift_id=$1`, giftID).
		Scan(&snap.SlugPrefix, &snap.Issued, &snap.Total); err != nil {
		t.Fatalf("snapshot collection: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT slug, owner_kind, owner_wallet, pending_owner_kind, pending_owner_wallet, pending_owner_checked_at, last_seq
		FROM items WHERE gift_id=$1 AND slug=$2`, giftID, slug).
		Scan(&snap.ItemSlug, &snap.OwnerKind, &snap.OwnerWallet, &snap.PendingKind, &snap.PendingWallet, &snap.PendingChecked, &snap.ItemLastSeq); err != nil {
		t.Fatalf("snapshot item: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM attributes WHERE gift_id=$1`, giftID).Scan(&snap.AttrCount); err != nil {
		t.Fatalf("snapshot attributes: %v", err)
	}
	if err := db.QueryRowContext(ctx, `
		SELECT count(*), max(price_native::text), max(status) FROM listings l
		JOIN items i ON i.item_id = l.item_id WHERE i.gift_id=$1`, giftID).
		Scan(&snap.ListingCount, &snap.ListingPrice, &snap.ListingStatus); err != nil {
		t.Fatalf("snapshot listings: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT state, owner_wallet FROM names WHERE kind=1 AND value=$1`, nameValue).
		Scan(&snap.NameState, &snap.NameOwner); err != nil {
		t.Fatalf("snapshot name: %v", err)
	}
	checkpoint, err := checkpointSeq(ctx, db)
	if err != nil {
		t.Fatalf("snapshot checkpoint: %v", err)
	}
	snap.Checkpoint = checkpoint
	return snap
}

// TestRebuildAgainstTestDB runs only with LOCHIN_TEST_DATABASE_URL
// set, against a disposable database with migrations 001-005
// applied. It seeds a collection, a minted item, a PENDING
// owner_change (which post-Lane-2 projection keeps in pending_*
// only), a listing and a name; projects; proves pending stayed
// pending; proves dry-run and guard refusals change nothing; then
// rebuilds for real and asserts the scoped projected state is
// byte-identical, the checkpoint is back at the tail, and the
// durable log (events count, event_sequence) plus private_subjects
// and media_assets counts are untouched. A rebuild clears ALL
// projected tables, so this test needs the same fresh-disposable-DB
// discipline as the other DB tests in this package/tree: run it
// against a database nothing else still needs.
func TestRebuildAgainstTestDB(t *testing.T) {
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
	proj, err := libsprojector.New(db)
	if err != nil {
		t.Fatal(err)
	}
	actualDBName, err := currentDBName(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if parsed, perr := DBNameFromDSN(dsn); perr != nil || parsed != actualDBName {
		t.Fatalf("DBNameFromDSN=%q err=%v, want live database %q", parsed, perr, actualDBName)
	}

	const giftID = int64(5000000000000000077)
	const slug = "RebuildBloom-1"
	const nameValue = "rebuildbloom1"
	pendingWallet := "0:" + strings.Repeat("7", 64)
	nameWallet := "0:" + strings.Repeat("8", 64)
	nftAddress := "0:" + strings.Repeat("9", 64)

	now := time.Now().UTC().Truncate(time.Second)
	observed := now.Add(-time.Minute)
	appendEvent := func(e events.Event, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := store.Append(ctx, e, now); err != nil {
			t.Fatal(err)
		}
	}

	collection := sources.Collection{GiftID: "5000000000000000077", Title: rebuildPtr("Rebuild Bloom"), Issued: rebuildPtr(uint32(10)), Total: rebuildPtr(uint32(100))}
	appendEvent(normalize.CollectionAdded(collection, observed, now))
	permille, backdrop77 := uint16(15), uint32(77)
	gift := sources.Gift{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: collection.GiftID, Slug: slug, Num: 1, NFTAddress: &nftAddress,
		Attributes: sources.Attributes{
			Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: &permille}, DocumentID: "6000000000000000101"},
			Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000102"},
			Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: &backdrop77, Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
		},
	}
	appendEvent(normalize.ItemMinted(gift, events.OriginUpgrade, now))
	appendEvent(normalize.OwnerChanged(sources.Transfer{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "ton", Provider: "toncenter", ObservedAt: now},
		TxHash: strings.Repeat("d", 64), LT: "7001", Finality: events.Pending,
		EventTime:         now.Add(-time.Second),
		NFTAddress:        nftAddress,
		CollectionAddress: "0:" + strings.Repeat("c", 64),
		ToWallet:          &pendingWallet,
	}, now))
	listing := sources.Listing{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: collection.GiftID, Slug: slug, Num: 1,
		Market: "telegram", Currency: "STARS", PriceNative: "140000",
		ListedAt: observed.Add(-time.Hour), PriceChangedAt: observed.Add(-time.Minute),
	}
	appendEvent(normalize.ListingCreated(listing, now))
	appendEvent(normalize.NameStateChanged(events.NameStateChangedPayload{
		Kind: "username", Value: nameValue, ToState: "owned", OwnerWallet: &nameWallet,
	}, "ton", observed, now))

	if _, _, err := proj.Apply(ctx, 100); err != nil {
		t.Fatal(err)
	}
	before := takeRebuildSnapshot(t, ctx, db, giftID, slug, nameValue)
	// Post-Lane-2 pending semantics: pending lives ONLY in
	// pending_owner_*; the current owner stays hidden.
	if before.OwnerKind != 3 || before.OwnerWallet.Valid {
		t.Fatalf("before rebuild: owner_kind=%d wallet=%v, want hidden=3 null (pending must not become current)", before.OwnerKind, before.OwnerWallet)
	}
	if !before.PendingKind.Valid || before.PendingKind.Int64 != 2 || !before.PendingWallet.Valid || before.PendingWallet.String != pendingWallet {
		t.Fatalf("before rebuild: pending kind=%v wallet=%v, want 2/%s", before.PendingKind, before.PendingWallet, pendingWallet)
	}
	if before.AttrCount != 3 || before.ListingCount != 1 || before.NameState != 4 {
		t.Fatalf("before rebuild snapshot=%+v, want 3 attributes, 1 listing, name owned=4", before)
	}
	logBefore, err := countLog(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	var subjectsBefore, mediaBefore int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM private_subjects`).Scan(&subjectsBefore); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM media_assets`).Scan(&mediaBefore); err != nil {
		t.Fatal(err)
	}
	if before.Checkpoint != logBefore.lastSeq {
		t.Fatalf("before rebuild checkpoint=%d last_seq=%d, want caught up", before.Checkpoint, logBefore.lastSeq)
	}

	// Dry run: would-clear counts and checkpoint reported, nothing
	// changes (counts, checkpoint, projected rows, log).
	dryResult, err := Rebuild(ctx, db, RebuildOptions{
		AllowRebuild: true, ConfirmDBName: actualDBName, Reason: "integration dry run",
		DryRun: true, BatchSize: 2,
	})
	if err != nil {
		t.Fatalf("dry-run rebuild: %v", err)
	}
	if !dryResult.DryRun || dryResult.CheckpointBefore != before.Checkpoint || dryResult.CheckpointAfter != before.Checkpoint ||
		dryResult.Counts.Items < 1 || dryResult.Counts.Collections < 1 || dryResult.Counts.Listings < 1 ||
		dryResult.EventsBefore != logBefore.events || dryResult.EventsAfter != logBefore.events ||
		dryResult.LastSeqBefore != logBefore.lastSeq || dryResult.LastSeqAfter != logBefore.lastSeq {
		t.Fatalf("dry-run result=%+v, want unchanged checkpoint/log and positive would-clear counts", dryResult)
	}
	if after := takeRebuildSnapshot(t, ctx, db, giftID, slug, nameValue); !reflect.DeepEqual(before, after) {
		t.Fatalf("dry run mutated projected state:\nbefore=%+v\nafter=%+v", before, after)
	}

	// Guard refusals against the live DB change nothing either.
	if _, err := Rebuild(ctx, db, RebuildOptions{AllowRebuild: true, ConfirmDBName: "definitely_not_this_db", Reason: "wrong db"}); !errors.Is(err, ErrRebuildDBNameMismatch) {
		t.Fatalf("wrong-db rebuild err=%v, want ErrRebuildDBNameMismatch", err)
	}
	if _, err := Rebuild(ctx, db, RebuildOptions{AllowRebuild: false, ConfirmDBName: actualDBName, Reason: "no opt-in"}); !errors.Is(err, ErrRebuildNotAllowed) {
		t.Fatalf("no-opt-in rebuild err=%v, want ErrRebuildNotAllowed", err)
	}
	if _, err := Rebuild(ctx, db, RebuildOptions{AllowRebuild: true, ConfirmDBName: actualDBName, Reason: "  "}); !errors.Is(err, ErrRebuildReasonRequired) {
		t.Fatalf("blank-reason rebuild err=%v, want ErrRebuildReasonRequired", err)
	}
	if after := takeRebuildSnapshot(t, ctx, db, giftID, slug, nameValue); !reflect.DeepEqual(before, after) {
		t.Fatalf("guard refusal mutated projected state:\nbefore=%+v\nafter=%+v", before, after)
	}

	// Real rebuild with a tiny batch size to exercise multi-batch
	// replay. The scoped projected state must come back identical,
	// the checkpoint back at the tail, and the log untouched.
	result, err := Rebuild(ctx, db, RebuildOptions{
		AllowRebuild: true, ConfirmDBName: actualDBName, Reason: "integration rebuild round-trip",
		BatchSize: 2,
	})
	if err != nil {
		t.Fatalf("rebuild: %v (result %+v)", err, result)
	}
	if result.DryRun || result.CheckpointBefore != before.Checkpoint || result.CheckpointAfter != logBefore.lastSeq ||
		result.LastSeqBefore != logBefore.lastSeq || result.LastSeqAfter != logBefore.lastSeq ||
		result.EventsBefore != logBefore.events || result.EventsAfter != logBefore.events ||
		result.Counts.Items < 1 || result.ReplayApplied < 1 {
		t.Fatalf("rebuild result=%+v beforeCheckpoint=%d log=%+v", result, before.Checkpoint, logBefore)
	}
	after := takeRebuildSnapshot(t, ctx, db, giftID, slug, nameValue)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("rebuilt projected state differs:\nbefore=%+v\nafter=%+v", before, after)
	}
	if after.OwnerKind != 3 || after.OwnerWallet.Valid || !after.PendingWallet.Valid || after.PendingWallet.String != pendingWallet {
		t.Fatalf("after rebuild pending semantics lost: owner_kind=%d wallet=%v pending=%v", after.OwnerKind, after.OwnerWallet, after.PendingWallet)
	}
	if after.Checkpoint != logBefore.lastSeq {
		t.Fatalf("after rebuild checkpoint=%d, want tail %d", after.Checkpoint, logBefore.lastSeq)
	}
	logAfter, err := countLog(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if logAfter != logBefore {
		t.Fatalf("rebuild touched the durable log: before=%+v after=%+v", logBefore, logAfter)
	}
	var subjectsAfter, mediaAfter int64
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM private_subjects`).Scan(&subjectsAfter); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM media_assets`).Scan(&mediaAfter); err != nil {
		t.Fatal(err)
	}
	if subjectsAfter != subjectsBefore {
		t.Fatalf("rebuild touched private_subjects: %d -> %d", subjectsBefore, subjectsAfter)
	}
	if mediaAfter != mediaBefore {
		t.Fatalf("rebuild touched media_assets: %d -> %d (retained by design; see rebuild.go)", mediaBefore, mediaAfter)
	}
	// The runner peeker agrees the projection is caught up.
	peeker, err := NewDBPeeker(db)
	if err != nil {
		t.Fatal(err)
	}
	info, err := peeker.Peek(ctx, DefaultBatchSize)
	if err != nil {
		t.Fatal(err)
	}
	if info.Pending != 0 || info.Lag() != 0 || info.CheckpointSeq != logBefore.lastSeq {
		t.Fatalf("peek after rebuild=%+v, want pending=0 lag=0 checkpoint=%d", info, logBefore.lastSeq)
	}
}
