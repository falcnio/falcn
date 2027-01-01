package gateway

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

// Runs only with LOCHIN_TEST_DATABASE_URL set (disposable DB, all migrations).
// The event log is append only, so each run uses a gift of its own.
func TestDBChainStoreKeepsGiftHistory(t *testing.T) {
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
	store, err := NewDBChainStore(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	slug := "ChainStored-" + strconv.FormatInt(time.Now().Unix(), 10)
	nft := chainAddress("11")
	defer db.ExecContext(ctx, `DELETE FROM gift_chain_reads WHERE slug = $1`, slug)
	if _, err := store.Chain(ctx, slug, nft); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nothing read yet: %v", err)
	}
	// Hashes are unique per run, as each event identity must be.
	moves := wholeHistory()[:3]
	for i := range moves {
		moves[i].TxHash = fmt.Sprintf("%063d%d", time.Now().UnixNano(), i)
	}
	now := time.Now().UTC().Truncate(time.Second)
	record := ChainRecord{
		Slug: slug, NFTAddress: nft, Collection: chainAddress("cc"), Changes: moves[:2],
		Accounts: chainAccounts(), LastLT: moves[1].LT, ReadAt: now,
	}
	if err := store.SaveChain(ctx, record, moves[:2], now); err != nil {
		t.Fatal(err)
	}
	// Saving again, with one change more, redelivers the first two.
	record.Changes, record.LastLT, record.More = moves, moves[2].LT, true
	if err := store.SaveChain(ctx, record, moves, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	held, err := store.Chain(ctx, slug, nft)
	if err != nil {
		t.Fatal(err)
	}
	if len(held.Changes) != 3 || held.LastLT != moves[2].LT || !held.More || held.Collection != chainAddress("cc") ||
		held.Changes[0].From != "" || !slices.Equal(held.Changes, moves) || held.Accounts[firstOwner].Domain != "first.ton" {
		t.Fatalf("held: %+v", held)
	}
	var events int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE payload->>'slug' = $1`, slug).Scan(&events); err != nil || events != 3 {
		t.Fatalf("events: %d %v", events, err)
	}
	if _, err := store.Chain(ctx, slug, chainAddress("12")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another NFT's history: %v", err)
	}
}
