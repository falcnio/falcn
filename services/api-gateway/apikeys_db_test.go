package gateway

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strconv"
	"testing"
	"time"

	_ "github.com/lib/pq"
)

// Runs only with LOCHIN_TEST_DATABASE_URL set (disposable database).
func TestDBKeyStore(t *testing.T) {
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
	store, err := NewDBKeyStore(db)
	if err != nil {
		t.Fatal(err)
	}
	owner := "github:" + strconv.FormatInt(time.Now().UnixNano(), 10)
	var first APIKey
	var firstDigest [32]byte
	for i := 0; i < keysPerOwner; i++ {
		_, prefix, digest, err := newSecret()
		if err != nil {
			t.Fatal(err)
		}
		key, err := store.Create(ctx, owner, "bot "+strconv.Itoa(i), prefix, digest)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first, firstDigest = key, digest
		}
	}
	_, prefix, digest, _ := newSecret()
	if _, err := store.Create(ctx, owner, "one too many", prefix, digest); !errors.Is(err, errKeyLimit) {
		t.Fatalf("limit: %v", err)
	}
	if found, err := store.Lookup(ctx, firstDigest); err != nil || found.Owner != owner || found.ID != first.ID {
		t.Fatalf("lookup: %+v %v", found, err)
	}
	if err := store.Revoke(ctx, "github:1", first.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign revoke: %v", err)
	}
	if err := store.Revoke(ctx, owner, "not-a-uuid"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bad id: %v", err)
	}
	if err := store.Revoke(ctx, owner, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Lookup(ctx, firstDigest); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoked key found: %v", err)
	}
	if keys, err := store.List(ctx, owner); err != nil || len(keys) != keysPerOwner-1 {
		t.Fatalf("list: %v %v", keys, err)
	}
	day := time.Now()
	for _, n := range []int64{3, 4} {
		if err := store.AddUsage(ctx, owner, day, n); err != nil {
			t.Fatal(err)
		}
	}
	if used, err := store.Usage(ctx, owner, day); err != nil || used != 7 {
		t.Fatalf("usage: %d %v", used, err)
	}
}
