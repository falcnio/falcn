package eventstore

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/events"
)

// Integration test: runs only with LOCHIN_TEST_DATABASE_URL pointing at a
// disposable database with migrations 001-005 applied. Skipped elsewhere.
func TestDurableAppendSemantics(t *testing.T) {
	dsn := os.Getenv("LOCHIN_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("LOCHIN_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	store, err := Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err := store.db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	mk := func(key string, finality events.Finality, supersedes string, lt string) events.Event {
		id, err := events.ID("ton", key)
		if err != nil {
			t.Fatal(err)
		}
		payload, _ := json.Marshal(events.OwnerChangedPayload{
			NFTAddress: "0:" + strings.Repeat("1", 64), CollectionAddress: "0:" + strings.Repeat("c", 64),
			ToWallet: func() *string { s := "0:" + strings.Repeat("3", 64); return &s }(),
			TxHash:   strings.Repeat("a", 64), LT: lt,
		})
		return events.Event{Envelope: events.Envelope{
			EventID: id, EventType: "item.owner_changed", AssetType: events.Gift,
			EventTime: now.Add(-time.Second), IngestedAt: now, Source: "ton",
			Finality: finality, SchemaVersion: 1, Supersedes: supersedes,
		}, Payload: payload}
	}

	pending := mk("store-pending", events.Pending, "", "7")
	first, deduped, err := store.Append(ctx, pending, now)
	if err != nil || deduped || first.Seq == 0 || first.PrevSeq != first.Seq-1 {
		t.Fatalf("first append: %+v deduped=%v err=%v", first.Envelope, deduped, err)
	}
	again, deduped, err := store.Append(ctx, pending, now)
	if err != nil || !deduped || again.Seq != first.Seq {
		t.Fatalf("redelivery: seq=%d deduped=%v err=%v", again.Seq, deduped, err)
	}
	conflict := mk("store-pending", events.Pending, "", "8")
	if _, _, err := store.Append(ctx, conflict, now); !errors.Is(err, ErrConflict) {
		t.Fatalf("conflict err=%v, want ErrConflict", err)
	}
	finalEarly := mk("store-final", events.Final, "0", "7")
	unknownID, _ := events.ID("ton", "never-appended")
	finalEarly.Supersedes = unknownID
	if _, _, err := store.Append(ctx, finalEarly, now); !errors.Is(err, ErrSupersedes) {
		t.Fatalf("unknown supersedes err=%v, want ErrSupersedes", err)
	}
	final := mk("store-final", events.Final, pending.EventID, "7")
	assigned, deduped, err := store.Append(ctx, final, now)
	if err != nil || deduped || assigned.Seq != first.Seq+1 || assigned.Supersedes != pending.EventID {
		t.Fatalf("final append: %+v deduped=%v err=%v", assigned.Envelope, deduped, err)
	}
	second := mk("store-final-2", events.Final, pending.EventID, "7")
	if _, _, err := store.Append(ctx, second, now); !errors.Is(err, ErrSupersedes) {
		t.Fatalf("double supersede err=%v, want ErrSupersedes", err)
	}
	last, err := store.LastSeq(ctx)
	if err != nil || last != assigned.Seq {
		t.Fatalf("last_seq=%d err=%v, want %d", last, err, assigned.Seq)
	}
	// Typed-payload enforcement happens before insert: neither an invalid
	// per-family payload nor an unknown event type may consume a sequence.
	invalidTyped := mk("store-invalid-typed", events.Pending, "", "7")
	invalidTyped.Payload = json.RawMessage(`{"lt":"7"}`)
	if _, _, err := store.Append(ctx, invalidTyped, now); !errors.Is(err, ErrInvalidPayload) {
		t.Fatalf("invalid typed payload err=%v, want ErrInvalidPayload", err)
	}
	unknownType := mk("store-unknown-type", events.Pending, "", "7")
	unknownType.EventType = "bogus.type"
	if _, _, err := store.Append(ctx, unknownType, now); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown event type err=%v, want ErrInvalid", err)
	}
	if lastAfter, err := store.LastSeq(ctx); err != nil || lastAfter != last {
		t.Fatalf("rejected appends consumed a sequence: last_seq=%d err=%v, want %d", lastAfter, err, last)
	}
	found, ok, err := store.Lookup(ctx, pending.EventID)
	if err != nil || !ok || found.Seq != first.Seq {
		t.Fatalf("lookup: ok=%v err=%v found=%+v", ok, err, found.Envelope)
	}
	if _, ok, err := store.Lookup(ctx, unknownID); err != nil || ok {
		t.Fatalf("unknown lookup: ok=%v err=%v", ok, err)
	}
}
