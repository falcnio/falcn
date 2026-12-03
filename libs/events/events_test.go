package events

import (
	"strings"
	"testing"
	"time"
)

func TestIdempotentAndUnambiguousIdentity(t *testing.T) {
	a, _ := ID("ab", "c")
	b, _ := ID("a", "bc")
	retry, _ := ID("ab", "c")
	pending, _ := ID("ton", "tx:lt:msg:pending")
	final, _ := ID("ton", "tx:lt:msg:final")
	if a == b || a != retry || len(a) != 64 || pending == final {
		t.Fatal("event identity is ambiguous or unstable")
	}
	if _, err := ID("ton", ""); err == nil {
		t.Fatal("accepted missing event key")
	}
	if _, err := ID("ton", string([]byte{0xff})); err == nil {
		t.Fatal("accepted invalid UTF-8 event key")
	}
}

func TestEnvelopeFinalityAndPrivacyBoundary(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	pending, _ := ID("ton", "tx:pending")
	final, _ := ID("ton", "tx:final")
	e := Envelope{Seq: 2, PrevSeq: 1, EventID: final, Supersedes: pending, EventType: "item.owner_changed", AssetType: Gift, EventTime: now.Add(-time.Second), IngestedAt: now, Source: "ton", Finality: Final, SchemaVersion: 1}
	if err := e.Validate(now); err != nil {
		t.Fatal(err)
	}
	e.Finality = Pending
	if err := e.Validate(now); err == nil {
		t.Fatal("pending observation superseded an event")
	}
	e.Finality = Final
	e.EventType = "system.coverage_gap_opened"
	if e.PartnerVisible() {
		t.Fatal("internal incident escaped into partner visibility")
	}
	e.EventType = "unexpected.new_type"
	if e.PartnerVisible() || e.Validate(now) == nil {
		t.Fatal("unknown event silently accepted")
	}
	e.EventType = "item.minted"
	e.EventID = strings.ToUpper(final)
	if e.Validate(now) == nil {
		t.Fatal("noncanonical id accepted")
	}
}
