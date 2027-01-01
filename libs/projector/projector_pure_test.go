package projector

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/lib/pq"

	"github.com/falcnio/falcn/libs/events"
)

// DB-free decision / classification tests. DB-gated behaviour (actual
// quarantine rows, pending columns, checkpoint advance) lives in
// projector_test.go and needs LOCHIN_TEST_DATABASE_URL plus migration
// 005 (Lane 4); these tests pin the pure logic that decides them.

func validMintedPayload(t *testing.T) []byte {
	t.Helper()
	permille, backdrop := uint16(15), uint32(77)
	p := events.ItemMintedPayload{
		GiftID: "5000000000000000099", Slug: "PureBloom-1", Num: 1,
		Origin: events.OriginUpgrade,
		Attributes: events.MintedAttributes{
			Model:    events.MintedAttribute{Name: "Alpha", RarityPermille: &permille, DocumentID: "6000000000000000001"},
			Pattern:  events.MintedAttribute{Name: "Orbit", RarityTier: "rare", DocumentID: "6000000000000000002"},
			Backdrop: events.MintedAttribute{Name: "Charcoal", RarityTier: "uncommon", BackdropID: &backdrop, Colors: &events.MintedColors{Center: "#2c2c2c", Edge: "#0b0b0b", Pattern: "#4a4a4a", Text: "#ffffff"}},
		},
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// itemStateForMinted is the custody -> items.state mapping (plan 7.5):
// explicit custody wins, burned always wins, legacy payloads fall back to
// NFT presence and never to hosted.
func TestItemStateForMinted(t *testing.T) {
	nft := "0:" + strings.Repeat("1", 64)
	cases := []struct {
		name    string
		payload events.ItemMintedPayload
		want    int
	}{
		{"explicit in_telegram", events.ItemMintedPayload{Custody: events.CustodyInTelegram}, 1},
		{"explicit hosted", events.ItemMintedPayload{Custody: events.CustodyHosted, NFTAddress: &nft}, 2},
		{"explicit on_chain", events.ItemMintedPayload{Custody: events.CustodyOnChain, NFTAddress: &nft}, 3},
		{"explicit burned", events.ItemMintedPayload{Custody: events.CustodyBurned, Burned: true}, 5},
		{"legacy burned flag", events.ItemMintedPayload{Burned: true}, 5},
		{"legacy with nft", events.ItemMintedPayload{NFTAddress: &nft}, 3},
		{"legacy plain", events.ItemMintedPayload{}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := itemStateForMinted(tc.payload); got != tc.want {
				t.Fatalf("state=%d, want %d", got, tc.want)
			}
		})
	}
}

func validOwnerPayload(t *testing.T) []byte {
	t.Helper()
	wallet := "0:" + strings.Repeat("3", 64)
	p := events.OwnerChangedPayload{
		NFTAddress: "0:" + strings.Repeat("1", 64), CollectionAddress: "0:" + strings.Repeat("c", 64),
		ToWallet: &wallet, TxHash: strings.Repeat("a", 64), LT: "99",
	}
	data, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDecideEventPoisonPill(t *testing.T) {
	// The HIGH-2 reproducer: a sequenced item.minted={} passes ingress
	// ValidatePayload (any JSON object) but fails typed Validate.
	for _, typ := range []string{
		"item.minted", "catalog.collection_added", "catalog.supply_changed",
		"listing.created", "listing.price_changed", "listing.removed",
		"name.state_changed", "item.owner_changed",
	} {
		dec := decideEvent(typ, []byte(`{}`), "final")
		if dec.kind != decisionQuarantine || dec.reason != reasonInvalidPayload {
			t.Fatalf("%s {}: kind=%v reason=%q, want quarantine/%s", typ, dec.kind, dec.reason, reasonInvalidPayload)
		}
	}
	// Malformed JSON classifies distinctly, with no payload content.
	dec := decideEvent("item.minted", []byte(`{"slug":`), "final")
	if dec.kind != decisionQuarantine || dec.reason != reasonPayloadUnmarshal {
		t.Fatalf("malformed minted: kind=%v reason=%q, want quarantine/%s", dec.kind, dec.reason, reasonPayloadUnmarshal)
	}
	// Valid typed payloads apply.
	if dec := decideEvent("item.minted", validMintedPayload(t), "final"); dec.kind != decisionApply {
		t.Fatalf("valid minted: kind=%v reason=%q, want apply", dec.kind, dec.reason)
	}
}

func TestDecideEventUnprojectedAndUnknown(t *testing.T) {
	// Known-but-unprojected families (16 of the 25 KnownType values):
	// explicit counted skip, never quarantined, payload not typed-checked.
	unprojected := []string{
		"catalog.attributes_changed", "item.crafted",
		"item.burned", "item.fields_changed", "sale.completed",
		"offer.created", "offer.cancelled", "offer.expired", "offer.accepted",
		"auction.updated", "auction.round_completed", "auction.finished",
		"media.updated", "media.failed",
		"system.coverage_gap_opened", "system.coverage_gap_closed",
	}
	if len(unprojected) != 16 {
		t.Fatalf("test fixture drifted: %d unprojected", len(unprojected))
	}
	for _, typ := range unprojected {
		if !events.KnownType(typ) || isProjectedType(typ) {
			t.Fatalf("%s fixture inconsistent with KnownType/projected sets", typ)
		}
		if dec := decideEvent(typ, []byte(`{}`), "final"); dec.kind != decisionSkipUnprojected {
			t.Fatalf("%s: kind=%v, want skipUnprojected", typ, dec.kind)
		}
	}
	// Every KnownType is either projected (9) or unprojected (16): 25 total.
	projected := 0
	for _, typ := range []string{
		"catalog.collection_added", "catalog.supply_changed", "catalog.attributes_changed",
		"item.minted", "item.owner_changed", "item.custody_changed", "item.crafted", "item.burned", "item.fields_changed",
		"listing.created", "listing.price_changed", "listing.removed", "sale.completed",
		"offer.created", "offer.cancelled", "offer.expired", "offer.accepted",
		"auction.updated", "auction.round_completed", "auction.finished", "name.state_changed",
		"media.updated", "media.failed", "system.coverage_gap_opened", "system.coverage_gap_closed",
	} {
		if isProjectedType(typ) {
			projected++
		}
	}
	if projected != 9 {
		t.Fatalf("projected=%d, want 9 (9+16=25 known types)", projected)
	}
	// A type the catalog does not know at all: explicit unknown-type skip.
	if dec := decideEvent("future.family_added", []byte(`{}`), "final"); dec.kind != decisionSkipUnknownType {
		t.Fatalf("unknown type: kind=%v, want skipUnknownType", dec.kind)
	}
	if dec := decideEvent("", []byte(`{}`), "final"); dec.kind != decisionSkipUnknownType {
		t.Fatalf("empty type: kind=%v, want skipUnknownType", dec.kind)
	}
}

func TestDecideEventOwnerFinality(t *testing.T) {
	payload := validOwnerPayload(t)
	pending := decideEvent("item.owner_changed", payload, string(events.Pending))
	if pending.kind != decisionApply || pending.mode != ownerModePending {
		t.Fatalf("pending owner: kind=%v mode=%v, want apply/pending", pending.kind, pending.mode)
	}
	final := decideEvent("item.owner_changed", payload, string(events.Final))
	if final.kind != decisionApply || final.mode != ownerModeFinal {
		t.Fatalf("final owner: kind=%v mode=%v, want apply/final", final.kind, final.mode)
	}
	// Unknown/empty finality on an owner event is quarantined, never
	// guessed as final (that guess was HIGH-5).
	for _, f := range []string{"", "confirmed", "PENDING"} {
		dec := decideEvent("item.owner_changed", payload, f)
		if dec.kind != decisionQuarantine || dec.reason != reasonInvalidFinality {
			t.Fatalf("finality %q: kind=%v reason=%q, want quarantine/%s", f, dec.kind, dec.reason, reasonInvalidFinality)
		}
	}
	// Finality does not gate non-owner families (their normalizers emit final).
	if dec := decideEvent("item.minted", validMintedPayload(t), ""); dec.kind != decisionApply {
		t.Fatalf("minted empty finality: kind=%v, want apply", dec.kind)
	}
	// Payload validation precedes finality: {} owner quarantines as invalid_payload.
	if dec := decideEvent("item.owner_changed", []byte(`{}`), ""); dec.reason != reasonInvalidPayload {
		t.Fatalf("owner {} empty finality: reason=%q, want %s", dec.reason, reasonInvalidPayload)
	}
}

func TestSlugPrefixMismatch(t *testing.T) {
	cases := []struct {
		name          string
		item, payload string
		want          bool
	}{
		{"exact", "FixtureBloom-1", "FixtureBloom-1", false},
		{"wrong case lower", "FixtureBloom-1", "fixturebloom-1", true},
		{"wrong case upper", "FixtureBloom-1", "FIXTUREBLOOM-1", true},
		{"different prefix", "FixtureBloom-1", "OtherBloom-1", true},
		{"absent payload slug carries no evidence", "FixtureBloom-1", "", false},
		{"unparseable payload slug", "FixtureBloom-1", "FixtureBloom", true},
		{"unparseable item slug", "FixtureBloom", "FixtureBloom-1", true},
	}
	for _, tc := range cases {
		if got := slugPrefixMismatch(tc.item, tc.payload); got != tc.want {
			t.Fatalf("%s: slugPrefixMismatch(%q,%q)=%v, want %v", tc.name, tc.item, tc.payload, got, tc.want)
		}
	}
}

func TestResultTallyInvariant(t *testing.T) {
	var r Result
	r.record(applyResult{kind: outcomeApplied})
	r.record(applyResult{kind: outcomeUnprojected})
	r.record(applyResult{kind: outcomeUnknownType})
	r.record(applyResult{kind: outcomeUnknownItem})
	r.record(applyResult{kind: outcomeNoop})
	r.Quarantined++
	if r.Applied != 1 || r.Skipped != 4 || r.Quarantined != 1 {
		t.Fatalf("tally applied=%d skipped=%d quarantined=%d, want 1/4/1", r.Applied, r.Skipped, r.Quarantined)
	}
	if r.Unprojected != 1 || r.UnknownType != 1 || r.UnknownItem != 1 {
		t.Fatalf("subcounts unprojected=%d unknownType=%d unknownItem=%d, want 1/1/1", r.Unprojected, r.UnknownType, r.UnknownItem)
	}
	if total := r.Applied + r.Skipped + r.Quarantined; total != 6 {
		t.Fatalf("Applied+Skipped+Quarantined=%d, want batch 6", total)
	}
	if r.LegacySkipped() != 5 {
		t.Fatalf("LegacySkipped=%d, want 5 (skipped+quarantined)", r.LegacySkipped())
	}
}

func TestQuarantineReasonForErrorIsPayloadFree(t *testing.T) {
	qe := &quarantineError{reason: reasonSlugPrefixMismatch}
	if !errors.Is(qe, ErrInvalid) {
		t.Fatalf("quarantineError must unwrap to ErrInvalid")
	}
	if got := reasonForError(qe); got != reasonSlugPrefixMismatch {
		t.Fatalf("reasonForError(quarantine)=%q, want %q", got, reasonSlugPrefixMismatch)
	}
	if got := reasonForError(ErrInvalid); got != reasonInvalidPayload {
		t.Fatalf("reasonForError(ErrInvalid)=%q, want %q", got, reasonInvalidPayload)
	}
	// Arbitrary driver/runtime errors collapse to the class name only;
	// their text (which can embed values) never reaches quarantine.reason.
	sensitive := errors.New("boom wallet 0:secret slug FixtureBloom-1")
	if got := reasonForError(sensitive); got != reasonApplyError || strings.Contains(got, "secret") {
		t.Fatalf("reasonForError(db err)=%q, want %q without payload content", got, reasonApplyError)
	}
	if got := sanitizeReason("slug_prefix_mismatch; DROP"); got != reasonApplyError {
		t.Fatalf("sanitizeReason(unknown)=%q, want %q", got, reasonApplyError)
	}
}

func TestIsTransientApplyError(t *testing.T) {
	transient := []error{
		&pq.Error{Code: "40001"}, // serialization_failure
		&pq.Error{Code: "40P01"}, // deadlock_detected
		&pq.Error{Code: "55P03"}, // lock_not_available
		&pq.Error{Code: "08006"}, // connection_failure class
		context.Canceled,
	}
	for _, err := range transient {
		if !isTransientApplyError(err) {
			t.Fatalf("%v: want transient", err)
		}
	}
	permanent := []error{
		&pq.Error{Code: "23514"}, // check violation (slug-prefix trigger)
		&pq.Error{Code: "23505"}, // unique violation
		&pq.Error{Code: "23503"}, // foreign key violation
		&pq.Error{Code: "22P02"}, // invalid text representation
		&quarantineError{reason: reasonInvalidPayload},
		errors.New("plain failure"),
	}
	for _, err := range permanent {
		if isTransientApplyError(err) {
			t.Fatalf("%v: want permanent", err)
		}
	}
}

func TestApplyRejectsBadArgsWithoutDB(t *testing.T) {
	// A nil-DB projector exercises the guard before any SQL; this also
	// proves the pure tests never need LOCHIN_TEST_DATABASE_URL.
	var p *Projector
	if _, err := p.ApplyDetailed(context.Background(), 10); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil projector: err=%v, want ErrInvalid", err)
	}
	proj, err := New(nil)
	if proj != nil || !errors.Is(err, ErrInvalid) {
		t.Fatalf("New(nil)=%v,%v, want nil,ErrInvalid", proj, err)
	}
	dbProj := &Projector{}
	if _, _, err := dbProj.Apply(context.Background(), 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("limit 0: err=%v, want ErrInvalid", err)
	}
}

// A past transfer is a record, not a claim about who holds the gift now: it
// changes nothing, so it needs no database.
func TestHistoryTransferNeverChangesTheOwner(t *testing.T) {
	slug, to := "FixtureBloom-1", "0:"+strings.Repeat("3", 64)
	payload, err := json.Marshal(events.OwnerChangedPayload{
		Slug: &slug, NFTAddress: "0:" + strings.Repeat("1", 64), CollectionAddress: "0:" + strings.Repeat("c", 64),
		ToWallet: &to, TxHash: strings.Repeat("a", 64), LT: "105", TraceID: strings.Repeat("b", 64), Basis: events.BasisHistory,
	})
	if err != nil {
		t.Fatal(err)
	}
	var p Projector
	result, err := p.applyOwnerChanged(context.Background(), nil, pendingEvent{typ: "item.owner_changed", payload: payload}, ownerModeFinal)
	if err != nil || result.kind != outcomeNoop {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	var poisoned *quarantineError
	if _, err := p.applyOwnerChanged(context.Background(), nil, pendingEvent{payload: payload}, ownerModePending); !errors.As(err, &poisoned) {
		t.Fatalf("pending history applied: %v", err)
	}
}
