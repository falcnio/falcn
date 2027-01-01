// Package normalize converts validated source observations into canonical
// events (§5.3 normalizer, §7.7 event catalog). It consumes the closed
// sources DTOs only: observations that fail validation are rejected, never
// repaired, and no raw source payload is copied into an event.
package normalize

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/sources"
)

var (
	// ErrNoEvent means the observation changed nothing (for example an
	// unchanged supply pair); callers must not sequence anything for it.
	ErrNoEvent = errors.New("observation produces no event")
	// ErrUnsupported means the observation cannot become this event family
	// yet (for example a burned gift presented as a mint).
	ErrUnsupported = errors.New("observation is not this event family")
)

func build(envelope events.Envelope, payload any) (events.Event, error) {
	if err := envelopeFields(envelope); err != nil {
		return events.Event{}, err
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return events.Event{}, events.ErrInvalidPayload
	}
	event := events.Event{Envelope: envelope, Payload: data}
	if err := events.ValidatePayload(event.Payload); err != nil {
		return events.Event{}, err
	}
	return event, nil
}

// envelopeFields checks the pre-sequence fields that Envelope.Validate cannot
// check until a Sequencer assigns Seq/PrevSeq.
func envelopeFields(e events.Envelope) error {
	if e.EventID == "" || !events.KnownType(e.EventType) {
		return events.ErrInvalidPayload
	}
	if e.AssetType != events.Gift && e.AssetType != events.Username && e.AssetType != events.Number {
		return events.ErrInvalidPayload
	}
	if e.Finality != events.Pending && e.Finality != events.Final {
		return events.ErrInvalidPayload
	}
	if e.SchemaVersion != 1 || e.Source == "" {
		return events.ErrInvalidPayload
	}
	if e.EventTime.IsZero() || e.IngestedAt.IsZero() || e.EventTime.After(e.IngestedAt) {
		return errors.New("invalid event timestamps")
	}
	return nil
}

func telegramEnvelope(eventType, key string, observedAt time.Time) (events.Envelope, error) {
	id, err := events.ID("telegram", key)
	if err != nil {
		return events.Envelope{}, events.ErrInvalidPayload
	}
	return events.Envelope{
		EventID: id, EventType: eventType, AssetType: events.Gift,
		EventTime: observedAt, IngestedAt: observedAt,
		Source: "telegram", Finality: events.Final, SchemaVersion: 1,
	}, nil
}

// CollectionAdded builds catalog.collection_added from one observed collection.
// Re-observing the same collection yields the same event_id, so sequencing is
// idempotent. observedAt is the catalog observation time.
func CollectionAdded(c sources.Collection, observedAt, now time.Time) (events.Event, error) {
	if c.Validate() != nil || observedAt.IsZero() || observedAt.After(now) {
		return events.Event{}, sources.ErrInvalidObservation
	}
	envelope, err := telegramEnvelope("catalog.collection_added", "catalog.collection_added:"+c.GiftID, observedAt)
	if err != nil {
		return events.Event{}, err
	}
	payload := events.CollectionAddedPayload{GiftID: c.GiftID, Title: c.Title}
	if payload.Validate() != nil {
		return events.Event{}, events.ErrInvalidPayload
	}
	return build(envelope, payload)
}

// OriginalObserved is keyed by the catalog capture, so replaying a bundle
// is idempotent and a later change back to a previous sticker is observable.
func OriginalObserved(c sources.Collection, observedAt, now time.Time) (events.Event, error) {
	if c.Validate() != nil || c.Original == nil || observedAt.IsZero() || observedAt.After(now) {
		return events.Event{}, sources.ErrInvalidObservation
	}
	const kind = "catalog.original_observed"
	key := kind + ":" + c.GiftID + ":" + observedAt.UTC().Format(time.RFC3339Nano)
	envelope, err := telegramEnvelope(kind, key, observedAt)
	if err != nil {
		return events.Event{}, err
	}
	return build(envelope, events.OriginalObservedPayload{GiftID: c.GiftID, Title: c.Title, Original: *c.Original})
}

// SupplyChanged builds catalog.supply_changed from the previous and current
// observations of one collection. It returns ErrNoEvent when issued and total
// are unchanged (including null-to-null), so polls that observe no change
// append nothing to the log.
func SupplyChanged(previous, current sources.Collection, observedAt, now time.Time) (events.Event, error) {
	if previous.Validate() != nil || current.Validate() != nil || previous.GiftID != current.GiftID ||
		observedAt.IsZero() || observedAt.After(now) {
		return events.Event{}, sources.ErrInvalidObservation
	}
	payload := events.SupplyChangedPayload{
		GiftID:    current.GiftID,
		OldIssued: previous.Issued, NewIssued: current.Issued,
		OldTotal: previous.Total, NewTotal: current.Total,
	}
	if equalUint32Ptr(payload.OldIssued, payload.NewIssued) && equalUint32Ptr(payload.OldTotal, payload.NewTotal) {
		return events.Event{}, ErrNoEvent
	}
	if err := payload.Validate(); err != nil {
		return events.Event{}, err
	}
	key := fmt.Sprintf("catalog.supply_changed:%s:%s:%s:%s:%s", payload.GiftID,
		optUint32(payload.OldIssued), optUint32(payload.NewIssued), optUint32(payload.OldTotal), optUint32(payload.NewTotal))
	envelope, err := telegramEnvelope("catalog.supply_changed", key, observedAt)
	if err != nil {
		return events.Event{}, err
	}
	return build(envelope, payload)
}

func equalUint32Ptr(a, b *uint32) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func optUint32(value *uint32) string {
	if value == nil {
		return "-"
	}
	return fmt.Sprint(*value)
}

// ItemMinted builds item.minted from one observed gift, including a burned
// one (payload Burned/Custody=burned; the projector stores state=burned so
// the number counts as known for coverage, per plan 6.9). The gift DTO
// carries no owner identity facts, so the payload carries none either.
func ItemMinted(g sources.Gift, origin string, now time.Time) (events.Event, error) {
	if g.Validate(now) != nil {
		return events.Event{}, sources.ErrInvalidObservation
	}
	envelope, err := telegramEnvelope("item.minted", "item.minted:"+g.Slug, g.ObservedAt)
	if err != nil {
		return events.Event{}, err
	}
	payload := events.ItemMintedPayload{
		GiftID: g.GiftID, Slug: g.Slug, Num: g.Num, NFTAddress: g.NFTAddress, Origin: origin,
		Custody: g.Custody, Burned: g.Burned,
		Attributes: events.MintedAttributes{
			Model:    mintAttribute(g.Attributes.Model),
			Pattern:  mintAttribute(g.Attributes.Pattern),
			Backdrop: mintAttribute(g.Attributes.Backdrop),
		},
	}
	if payload.Validate() != nil {
		return events.Event{}, events.ErrInvalidPayload
	}
	return build(envelope, payload)
}

func mintAttribute(a sources.Attribute) events.MintedAttribute {
	out := events.MintedAttribute{
		Name: a.Name, RarityPermille: a.Rarity.Permille, RarityTier: a.Rarity.Tier,
		DocumentID: a.DocumentID, BackdropID: a.BackdropID,
	}
	if a.Colors != nil {
		out.Colors = &events.MintedColors{Center: a.Colors.Center, Edge: a.Colors.Edge, Pattern: a.Colors.Pattern, Text: a.Colors.Text}
	}
	return out
}

// ChainGift is a gift read from its NFT rather than from Telegram. Num and the
// trait names come from the NFT's metadata; Slug uses the collection's observed
// prefix, and the traits' rarity and art are what Telegram gave for those names.
type ChainGift struct {
	GiftID     string
	Slug       string
	Num        uint32
	NFTAddress string
	Origin     string
	Attributes events.MintedAttributes
	ObservedAt time.Time
}

// ChainMinted builds item.minted for a gift first seen on chain, or found there
// after being stored without an address. Its identity is the NFT and the gift,
// so reading it again is a redelivery.
func ChainMinted(g ChainGift, now time.Time) (events.Event, error) {
	id, err := events.ID("ton", "item.minted:"+g.NFTAddress+":"+g.Slug)
	if err != nil || g.ObservedAt.IsZero() || g.ObservedAt.After(now) {
		return events.Event{}, sources.ErrInvalidObservation
	}
	envelope := events.Envelope{
		EventID: id, EventType: "item.minted", AssetType: events.Gift,
		EventTime: g.ObservedAt, IngestedAt: now,
		Source: "ton", Finality: events.Final, SchemaVersion: 1,
	}
	payload := events.ItemMintedPayload{
		GiftID: g.GiftID, Slug: g.Slug, Num: g.Num, NFTAddress: &g.NFTAddress, Origin: g.Origin,
		Custody: events.CustodyOnChain, Attributes: g.Attributes,
	}
	if payload.Validate() != nil {
		return events.Event{}, events.ErrInvalidPayload
	}
	return build(envelope, payload)
}

// Holder is who the chain says owns one gift NFT at ObservedAt. For a gift on
// sale that is the seller, not the sale contract that holds it.
type Holder struct {
	Slug              string
	NFTAddress        string
	CollectionAddress string
	Previous          *string
	Wallet            string
	Label             *string
	// IsWallet is nil when the source did not say, as for a sale's seller.
	IsWallet   *bool
	ObservedAt time.Time
}

// HeldByTelegram builds item.custody_changed for a gift whose NFT is held for a
// Telegram profile rather than a wallet.
func HeldByTelegram(h Holder, now time.Time) (events.Event, error) {
	id, err := events.ID("ton", fmt.Sprintf("custody:%s:%s:%d", h.NFTAddress, events.CustodyInTelegram, h.ObservedAt.Unix()))
	if err != nil {
		return events.Event{}, sources.ErrInvalidObservation
	}
	envelope := events.Envelope{
		EventID: id, EventType: "item.custody_changed", AssetType: events.Gift,
		EventTime: h.ObservedAt, IngestedAt: now,
		Source: "ton", Finality: events.Final, SchemaVersion: 1,
	}
	payload := events.CustodyChangedPayload{
		Slug: h.Slug, NFTAddress: h.NFTAddress, CollectionAddress: h.CollectionAddress,
		Custody: events.CustodyInTelegram, Basis: events.BasisState,
	}
	if payload.Validate() != nil {
		return events.Event{}, events.ErrInvalidPayload
	}
	return build(envelope, payload)
}

// HolderObserved builds item.owner_changed for a holder that differs from the
// stored one. The id includes the observation time, so a gift that returns to
// an earlier wallet is a new event.
func HolderObserved(h Holder, now time.Time) (events.Event, error) {
	previous := ""
	if h.Previous != nil {
		previous = *h.Previous
	}
	id, err := events.ID("ton", fmt.Sprintf("holder:%s:%s:%s:%d", h.NFTAddress, previous, h.Wallet, h.ObservedAt.Unix()))
	if err != nil {
		return events.Event{}, sources.ErrInvalidObservation
	}
	envelope := events.Envelope{
		EventID: id, EventType: "item.owner_changed", AssetType: events.Gift,
		EventTime: h.ObservedAt, IngestedAt: now,
		Source: "ton", Finality: events.Final, SchemaVersion: 1,
	}
	payload := events.OwnerChangedPayload{
		Slug: &h.Slug, NFTAddress: h.NFTAddress, CollectionAddress: h.CollectionAddress,
		FromWallet: h.Previous, ToWallet: &h.Wallet, Basis: events.BasisState,
		ToLabel: h.Label, ToIsWallet: h.IsWallet,
	}
	if payload.Validate() != nil {
		return events.Event{}, events.ErrInvalidPayload
	}
	return build(envelope, payload)
}

// PastTransfer is a transfer of a gift's NFT, or its mint, read from the chain
// after the fact. The mint has no From.
type PastTransfer struct {
	Slug              string
	NFTAddress        string
	CollectionAddress string
	From              string
	To                string
	TxHash            string
	LT                string
	TraceID           string
	At                time.Time
}

// History builds item.owner_changed for a past transfer. It has the identity of
// that transaction, and holds only facts that cannot change, so that reading it
// again is a redelivery of the same event.
func History(t PastTransfer, now time.Time) (events.Event, error) {
	id, err := sources.TONObservationID(t.TxHash, t.LT, 0, events.Final)
	if err != nil || t.At.IsZero() {
		return events.Event{}, sources.ErrInvalidObservation
	}
	at := t.At
	if at.After(now) { // a block clock slightly ahead of ours
		at = now
	}
	envelope := events.Envelope{
		EventID: id, EventType: "item.owner_changed", AssetType: events.Gift,
		EventTime: at, IngestedAt: now,
		Source: "ton", Finality: events.Final, SchemaVersion: 1,
	}
	payload := events.OwnerChangedPayload{
		Slug: &t.Slug, NFTAddress: t.NFTAddress, CollectionAddress: t.CollectionAddress,
		ToWallet: &t.To, TxHash: t.TxHash, LT: t.LT, TraceID: t.TraceID, Basis: events.BasisHistory,
	}
	if t.From != "" {
		payload.FromWallet = &t.From
	}
	if payload.Validate() != nil {
		return events.Event{}, events.ErrInvalidPayload
	}
	return build(envelope, payload)
}

// OwnerChanged builds item.owner_changed from one chain transfer observation.
// The event_id is the provider-independent transfer observation id, so a
// TonAPI/Toncenter failover redelivery deduplicates and the pending/final pair
// stays distinct, with the final event superseding the pending one. Slug is
// null until a general NFT-to-slug mapping exists.
func OwnerChanged(t sources.Transfer, now time.Time) (events.Event, error) {
	if t.Validate(now) != nil {
		return events.Event{}, sources.ErrInvalidObservation
	}
	id, err := t.ObservationID()
	if err != nil {
		return events.Event{}, sources.ErrInvalidObservation
	}
	envelope := events.Envelope{
		EventID: id, EventType: "item.owner_changed", AssetType: events.Gift,
		EventTime: t.EventTime, IngestedAt: t.ObservedAt,
		Source: "ton", Finality: t.Finality, SchemaVersion: 1,
	}
	if t.Finality == events.Final {
		supersedes, err := t.SupersedesID()
		if err != nil || supersedes == "" {
			return events.Event{}, sources.ErrInvalidObservation
		}
		envelope.Supersedes = supersedes
	}
	payload := events.OwnerChangedPayload{
		NFTAddress: t.NFTAddress, CollectionAddress: t.CollectionAddress,
		FromWallet: t.FromWallet, ToWallet: t.ToWallet,
		TxHash: t.TxHash, LT: t.LT, MsgIndex: t.MsgIndex,
	}
	if payload.Validate() != nil {
		return events.Event{}, events.ErrInvalidPayload
	}
	return build(envelope, payload)
}
