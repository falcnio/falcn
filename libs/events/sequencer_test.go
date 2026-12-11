package events

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"
)

var seqNow = time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)

func unsequenced(t *testing.T, key, eventType string, asset Asset, finality Finality, supersedes string, payload any) Event {
	t.Helper()
	id, err := ID("ton", key)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return Event{
		Envelope: Envelope{
			EventID: id, EventType: eventType, AssetType: asset,
			EventTime: seqNow.Add(-time.Second), IngestedAt: seqNow,
			Source: "ton", Finality: finality, SchemaVersion: 1, Supersedes: supersedes,
		},
		Payload: data,
	}
}

func TestSequencerChainAndDedupe(t *testing.T) {
	s := NewSequencer()
	first := unsequenced(t, "a", "item.owner_changed", Gift, Pending, "", OwnerChangedPayload{
		NFTAddress: rawAddr("1"), CollectionAddress: rawAddr("c"), ToWallet: stringp(rawAddr("3")),
		TxHash: txHashA(), LT: "7",
	})
	assigned, deduped, err := s.Assign(first, seqNow)
	if err != nil || deduped || assigned.Seq != 1 || assigned.PrevSeq != 0 {
		t.Fatalf("first assign failed: seq=%d prev=%d deduped=%v err=%v", assigned.Seq, assigned.PrevSeq, deduped, err)
	}
	again, deduped, err := s.Assign(first, seqNow)
	if err != nil || !deduped || again.Seq != 1 || s.Len() != 1 || s.LastSeq() != 1 {
		t.Fatalf("redelivery not deduplicated: %+v deduped=%v err=%v len=%d", again, deduped, err, s.Len())
	}
	// Same id, different payload is a conflict, never a silent duplicate.
	conflict := unsequenced(t, "a", "item.owner_changed", Gift, Pending, "", OwnerChangedPayload{
		NFTAddress: rawAddr("1"), CollectionAddress: rawAddr("c"), ToWallet: stringp(rawAddr("4")),
		TxHash: txHashA(), LT: "7",
	})
	if _, _, err := s.Assign(conflict, seqNow); err == nil {
		t.Fatal("conflicting redelivery accepted")
	}
	// Mutating a returned payload must not corrupt stored history.
	assigned.Payload[0] = 'x'
	stored, ok := s.Lookup(first.EventID)
	if !ok || stored.Payload[0] != '{' {
		t.Fatal("stored event mutated through returned copy")
	}
}

func txHashA() string {
	b := make([]byte, 64)
	for i := range b {
		b[i] = 'a'
	}
	return string(b)
}

func TestSequencerSupersedesRules(t *testing.T) {
	s := NewSequencer()
	pending := unsequenced(t, "p", "item.owner_changed", Gift, Pending, "", OwnerChangedPayload{
		NFTAddress: rawAddr("1"), CollectionAddress: rawAddr("c"), ToWallet: stringp(rawAddr("3")),
		TxHash: txHashA(), LT: "7",
	})
	finalEarly := unsequenced(t, "f", "item.owner_changed", Gift, Final, pending.EventID, OwnerChangedPayload{
		NFTAddress: rawAddr("1"), CollectionAddress: rawAddr("c"), ToWallet: stringp(rawAddr("3")),
		TxHash: txHashA(), LT: "7",
	})
	if _, _, err := s.Assign(finalEarly, seqNow); err == nil {
		t.Fatal("final superseding an unsequenced pending event accepted")
	}
	if _, _, err := s.Assign(pending, seqNow); err != nil {
		t.Fatal(err)
	}
	final, deduped, err := s.Assign(finalEarly, seqNow)
	if err != nil || deduped || final.Seq != 2 || final.PrevSeq != 1 || final.Supersedes != pending.EventID {
		t.Fatalf("final assign failed: %+v deduped=%v err=%v", final.Envelope, deduped, err)
	}
	secondFinal := unsequenced(t, "f2", "item.owner_changed", Gift, Final, pending.EventID, OwnerChangedPayload{
		NFTAddress: rawAddr("1"), CollectionAddress: rawAddr("c"), ToWallet: stringp(rawAddr("3")),
		TxHash: txHashA(), LT: "7",
	})
	if _, _, err := s.Assign(secondFinal, seqNow); err == nil {
		t.Fatal("superseding an already-final event accepted")
	}
	// A rejected assignment consumes no sequence number.
	next := unsequenced(t, "n", "item.owner_changed", Gift, Pending, "", OwnerChangedPayload{
		NFTAddress: rawAddr("1"), CollectionAddress: rawAddr("c"), ToWallet: stringp(rawAddr("3")),
		TxHash: txHashA(), LT: "8",
	})
	assigned, _, err := s.Assign(next, seqNow)
	if err != nil || assigned.Seq != 3 {
		t.Fatalf("sequence consumed by rejected event: seq=%d err=%v", assigned.Seq, err)
	}
}

func TestSequencerRejectsFutureAndBadPayload(t *testing.T) {
	s := NewSequencer()
	event := unsequenced(t, "x", "item.owner_changed", Gift, Pending, "", OwnerChangedPayload{
		NFTAddress: rawAddr("1"), CollectionAddress: rawAddr("c"), ToWallet: stringp(rawAddr("3")),
		TxHash: txHashA(), LT: "7",
	})
	event.IngestedAt = seqNow.Add(time.Hour)
	if _, _, err := s.Assign(event, seqNow); err == nil {
		t.Fatal("future ingestion accepted")
	}
	event.IngestedAt = seqNow
	event.Payload = json.RawMessage(`[]`)
	if _, _, err := s.Assign(event, seqNow); err == nil {
		t.Fatal("non-object payload accepted")
	}
	if s.LastSeq() != 0 {
		t.Fatal("rejected events advanced the sequence")
	}
}

func TestSequencerConcurrentAssignmentIsUniqueAndContiguous(t *testing.T) {
	s := NewSequencer()
	const n = 100
	seqs := make([]uint64, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			event := unsequenced(t, fmt.Sprintf("c%d", i), "item.owner_changed", Gift, Pending, "", OwnerChangedPayload{
				NFTAddress: rawAddr("1"), CollectionAddress: rawAddr("c"), ToWallet: stringp(rawAddr("3")),
				TxHash: txHashA(), LT: fmt.Sprint(100 + i),
			})
			assigned, deduped, err := s.Assign(event, seqNow)
			if err != nil || deduped {
				t.Errorf("assign %d failed: deduped=%v err=%v", i, deduped, err)
				return
			}
			seqs[i] = assigned.Seq
		}(i)
	}
	wg.Wait()
	seen := make(map[uint64]bool, n)
	for _, seq := range seqs {
		if seq < 1 || seq > n || seen[seq] {
			t.Fatalf("non-contiguous or duplicate sequence %d in %v", seq, seqs)
		}
		seen[seq] = true
	}
	if s.Len() != n || s.LastSeq() != n {
		t.Fatalf("sequencer state len=%d last=%d, want %d/%d", s.Len(), s.LastSeq(), n, n)
	}
}
