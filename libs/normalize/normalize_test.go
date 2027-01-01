package normalize

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/sources"
)

var (
	observed = time.Date(2026, 12, 1, 0, 0, 10, 0, time.UTC)
	testNow  = observed.Add(time.Minute)
)

func uptr[T any](v T) *T { return &v }

func rawAddr(c string) string { return "0:" + strings.Repeat(c, 64) }

func sampleCollection() sources.Collection {
	return sources.Collection{GiftID: "5000000000000000001", Title: uptr("Fixture Bloom"), Issued: uptr(uint32(10)), Total: uptr(uint32(100))}
}

func sampleGift() sources.Gift {
	return sources.Gift{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "telegram", Provider: "telegram", ObservedAt: observed},
		GiftID: "5000000000000000001", Slug: "FixtureBloom-1", Num: 1,
		Attributes: sources.Attributes{
			Model:    sources.Attribute{Name: "Alpha", Rarity: sources.Rarity{Permille: uptr(uint16(15))}, DocumentID: "6000000000000000001"},
			Pattern:  sources.Attribute{Name: "Orbit", Rarity: sources.Rarity{Tier: "rare"}, DocumentID: "6000000000000000002"},
			Backdrop: sources.Attribute{Name: "Charcoal", Rarity: sources.Rarity{Tier: "uncommon"}, BackdropID: uptr(uint32(77)), Colors: &sources.Colors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
		},
	}
}

func sampleTransfer(finality events.Finality, provider string) sources.Transfer {
	return sources.Transfer{
		Meta:   sources.Meta{SchemaVersion: 1, Source: "ton", Provider: provider, ObservedAt: observed},
		TxHash: strings.Repeat("a", 64), LT: "18446744073709551615", MsgIndex: 0, Finality: finality,
		EventTime: observed.Add(-time.Second), NFTAddress: rawAddr("1"), CollectionAddress: rawAddr("c"),
		FromWallet: uptr(rawAddr("2")), ToWallet: uptr(rawAddr("3")),
	}
}

func decode[T any](t *testing.T, payload json.RawMessage) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(payload, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCollectionAddedAndSupplyChanged(t *testing.T) {
	collection := sampleCollection()
	event, err := CollectionAdded(collection, observed, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if event.EventType != "catalog.collection_added" || event.Source != "telegram" || event.Finality != events.Final {
		t.Fatalf("unexpected envelope: %+v", event.Envelope)
	}
	payload := decode[events.CollectionAddedPayload](t, event.Payload)
	if payload.GiftID != collection.GiftID || payload.Title == nil || *payload.Title != "Fixture Bloom" {
		t.Fatalf("unexpected payload: %+v", payload)
	}
	// Re-observation is the same event; sequencing deduplicates it.
	again, err := CollectionAdded(collection, observed.Add(time.Hour), testNow.Add(2*time.Hour))
	if err != nil || again.EventID != event.EventID {
		t.Fatalf("re-observation changed identity: same=%v err=%v", again.EventID == event.EventID, err)
	}

	if _, err := SupplyChanged(collection, collection, observed, testNow); !errors.Is(err, ErrNoEvent) {
		t.Fatalf("unchanged supply err=%v, want ErrNoEvent", err)
	}
	next := collection
	next.Issued = uptr(uint32(11))
	supply, err := SupplyChanged(collection, next, observed, testNow)
	if err != nil {
		t.Fatal(err)
	}
	sp := decode[events.SupplyChangedPayload](t, supply.Payload)
	if sp.OldIssued == nil || *sp.OldIssued != 10 || sp.NewIssued == nil || *sp.NewIssued != 11 || sp.NewTotal == nil || *sp.NewTotal != 100 {
		t.Fatalf("unexpected supply payload: %+v", sp)
	}
	// Null issued becoming available is a change, not a fabricated zero.
	unknown := collection
	unknown.Issued = nil
	firstKnown := collection
	if _, err := SupplyChanged(unknown, firstKnown, observed, testNow); err != nil {
		t.Fatalf("null-to-known supply rejected: %v", err)
	}
	if _, err := SupplyChanged(unknown, unknown, observed, testNow); !errors.Is(err, ErrNoEvent) {
		t.Fatalf("null-to-null supply err=%v, want ErrNoEvent", err)
	}
	other := collection
	other.GiftID = "5000000000000000002"
	if _, err := SupplyChanged(collection, other, observed, testNow); !errors.Is(err, sources.ErrInvalidObservation) {
		t.Fatalf("gift id mismatch err=%v", err)
	}
}

func TestItemMinted(t *testing.T) {
	gift := sampleGift()
	event, err := ItemMinted(gift, events.OriginUpgrade, testNow)
	if err != nil {
		t.Fatal(err)
	}
	payload := decode[events.ItemMintedPayload](t, event.Payload)
	if payload.Slug != "FixtureBloom-1" || payload.Num != 1 || payload.Origin != "upgrade" ||
		payload.Attributes.Model.RarityPermille == nil || *payload.Attributes.Model.RarityPermille != 15 ||
		payload.Attributes.Backdrop.Colors == nil || payload.Attributes.Backdrop.Colors.Center != "#2c2c2c" {
		t.Fatalf("unexpected minted payload: %+v", payload)
	}
	if strings.Contains(string(event.Payload), "owner") {
		t.Fatal("owner facts leaked into minted payload")
	}
	if _, err := ItemMinted(gift, "theft", testNow); err == nil {
		t.Fatal("unknown origin accepted")
	}
	burned := gift
	burned.Burned = true
	burned.Custody = sources.CustodyBurned
	burnedEvent, err := ItemMinted(burned, events.OriginCraft, testNow)
	if err != nil {
		t.Fatalf("burned gift must project as known-burned, got %v", err)
	}
	burnedPayload := decode[events.ItemMintedPayload](t, burnedEvent.Payload)
	if !burnedPayload.Burned || burnedPayload.Custody != events.CustodyBurned {
		t.Fatalf("burned payload flags lost: %+v", burnedPayload)
	}
	// Inconsistent custody/flag pairs fail closed at the DTO boundary.
	bad := gift
	bad.Custody = sources.CustodyOnChain // no NFT address
	if _, err := ItemMinted(bad, events.OriginUpgrade, testNow); !errors.Is(err, sources.ErrInvalidObservation) {
		t.Fatalf("on_chain without NFT err=%v, want ErrInvalidObservation", err)
	}
	if _, err := ItemMinted(gift, events.OriginUpgrade, observed.Add(-time.Second)); !errors.Is(err, sources.ErrInvalidObservation) {
		t.Fatalf("future-dated gift observation err=%v", err)
	}
}

func TestOwnerChangedPendingFinalAndProviderFailover(t *testing.T) {
	pending := sampleTransfer(events.Pending, "tonapi")
	pendingEvent, err := OwnerChanged(pending, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if pendingEvent.Supersedes != "" || pendingEvent.EventTime != pending.EventTime || pendingEvent.IngestedAt != pending.ObservedAt {
		t.Fatalf("unexpected pending envelope: %+v", pendingEvent.Envelope)
	}
	payload := decode[events.OwnerChangedPayload](t, pendingEvent.Payload)
	if payload.Slug != nil || payload.TxHash != pending.TxHash || payload.LT != pending.LT ||
		payload.ToWallet == nil || *payload.ToWallet != rawAddr("3") {
		t.Fatalf("unexpected owner-changed payload: %+v", payload)
	}
	// Provider failover must not manufacture a second event.
	failover := sampleTransfer(events.Pending, "toncenter")
	failoverEvent, err := OwnerChanged(failover, testNow)
	if err != nil || failoverEvent.EventID != pendingEvent.EventID {
		t.Fatalf("provider change altered identity: err=%v", err)
	}
	final := sampleTransfer(events.Final, "toncenter")
	finalEvent, err := OwnerChanged(final, testNow)
	if err != nil || finalEvent.EventID == pendingEvent.EventID || finalEvent.Supersedes != pendingEvent.EventID {
		t.Fatalf("final envelope wrong: %+v err=%v", finalEvent.Envelope, err)
	}

	sequencer := events.NewSequencer()
	if _, deduped, err := sequencer.Assign(pendingEvent, testNow); err != nil || deduped {
		t.Fatalf("pending assign: deduped=%v err=%v", deduped, err)
	}
	if _, deduped, err := sequencer.Assign(failoverEvent, testNow); err != nil || !deduped {
		t.Fatalf("failover redelivery not deduplicated: deduped=%v err=%v", deduped, err)
	}
	assigned, deduped, err := sequencer.Assign(finalEvent, testNow)
	if err != nil || deduped || assigned.Seq != 2 || assigned.PrevSeq != 1 {
		t.Fatalf("final assign: seq=%d deduped=%v err=%v", assigned.Seq, deduped, err)
	}
}

func TestHolderObserved(t *testing.T) {
	address := func(c string) string { return "0:" + strings.Repeat(c, 64) }
	previous := address("2")
	holder := Holder{
		Slug: "FixtureBloom-1", NFTAddress: address("1"), CollectionAddress: address("c"),
		Wallet: address("3"), ObservedAt: testNow,
	}
	held, err := HeldByTelegram(holder, testNow)
	if err != nil || held.EventType != "item.custody_changed" || held.Finality != events.Final {
		t.Fatalf("held=%+v err=%v", held, err)
	}
	if custody := decode[events.CustodyChangedPayload](t, held.Payload); custody.Custody != events.CustodyInTelegram || custody.Validate() != nil {
		t.Fatalf("custody=%+v", custody)
	}
	first, err := HolderObserved(holder, testNow)
	if err != nil || first.EventType != "item.owner_changed" || first.Finality != events.Final || first.Supersedes != "" {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	payload := decode[events.OwnerChangedPayload](t, first.Payload)
	if payload.Basis != events.BasisState || payload.TxHash != "" || *payload.ToWallet != holder.Wallet || payload.FromWallet != nil {
		t.Fatalf("payload=%+v", payload)
	}
	again, err := HolderObserved(holder, testNow)
	if err != nil || again.EventID != first.EventID {
		t.Fatalf("same observation changed its id: %v", err)
	}
	// Coming back to a wallet later is a new fact.
	holder.Previous, holder.ObservedAt = &previous, testNow.Add(-time.Hour)
	later, err := HolderObserved(holder, testNow)
	if err != nil || later.EventID == first.EventID {
		t.Fatalf("returning holder deduplicated: %v", err)
	}
}

func TestHistory(t *testing.T) {
	address := func(c string) string { return "0:" + strings.Repeat(c, 64) }
	transfer := PastTransfer{
		Slug: "FixtureBloom-1", NFTAddress: address("1"), CollectionAddress: address("c"),
		From: address("2"), To: address("3"), TxHash: strings.Repeat("a", 64), LT: "105",
		TraceID: strings.Repeat("b", 64), At: testNow.Add(-24 * time.Hour),
	}
	event, err := History(transfer, testNow)
	if err != nil || event.EventType != "item.owner_changed" || event.Finality != events.Final || event.Supersedes != "" || !event.EventTime.Equal(transfer.At) {
		t.Fatalf("event=%+v err=%v", event, err)
	}
	// The transaction's own identity, as any other observation of it would have.
	want, _ := sources.TONObservationID(transfer.TxHash, transfer.LT, 0, events.Final)
	if event.EventID != want {
		t.Fatalf("id=%s want %s", event.EventID, want)
	}
	payload := decode[events.OwnerChangedPayload](t, event.Payload)
	if payload.Validate() != nil || payload.Basis != events.BasisHistory || *payload.FromWallet != transfer.From || payload.TraceID != transfer.TraceID {
		t.Fatalf("payload=%+v", payload)
	}
	// Reading it again later is the same event with the same facts.
	again, err := History(transfer, testNow.Add(time.Hour))
	if err != nil || again.EventID != event.EventID || string(again.Payload) != string(event.Payload) {
		t.Fatalf("redelivery differs: %v", err)
	}
	mint := transfer
	mint.From = ""
	minted, err := History(mint, testNow)
	if err != nil || decode[events.OwnerChangedPayload](t, minted.Payload).FromWallet != nil {
		t.Fatalf("mint=%+v err=%v", minted, err)
	}
	// A clock slightly ahead of ours is not a future event.
	ahead := transfer
	ahead.At = testNow.Add(3 * time.Second)
	if clamped, err := History(ahead, testNow); err != nil || !clamped.EventTime.Equal(testNow) {
		t.Fatalf("clamped=%+v err=%v", clamped, err)
	}
	for name, broken := range map[string]func(*PastTransfer){
		"no slug": func(p *PastTransfer) { p.Slug = "" }, "no recipient": func(p *PastTransfer) { p.To = "" },
		"no trace": func(p *PastTransfer) { p.TraceID = "" }, "no time": func(p *PastTransfer) { p.At = time.Time{} },
		"bad hash": func(p *PastTransfer) { p.TxHash = "x" },
	} {
		bad := transfer
		broken(&bad)
		if _, err := History(bad, testNow); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
