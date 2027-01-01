package events

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/falcnio/falcn/libs/ids"
)

// MaxPayloadBytes bounds one canonical event payload. Payloads are small typed
// facts, never raw source responses.
const MaxPayloadBytes = 64 * 1024

var ErrInvalidPayload = errors.New("invalid canonical event payload")

// Event is a sequenced envelope plus its typed payload. Producers build events
// with Seq left zero and let a Sequencer assign the global sequence.
type Event struct {
	Envelope
	Payload json.RawMessage `json:"payload"`
}

func (e Event) Validate(now time.Time) error {
	if err := e.Envelope.Validate(now); err != nil {
		return err
	}
	return ValidatePayload(e.Payload)
}

// ValidatePayload requires one bounded JSON object.
func ValidatePayload(payload json.RawMessage) error {
	if len(payload) == 0 || len(payload) > MaxPayloadBytes || !json.Valid(payload) {
		return ErrInvalidPayload
	}
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return ErrInvalidPayload
	}
	return nil
}

func ClonePayload(payload json.RawMessage) json.RawMessage {
	if payload == nil {
		return nil
	}
	clone := make(json.RawMessage, len(payload))
	copy(clone, payload)
	return clone
}

// OriginalGift contains public catalog facts only. Telegram file references,
// access hashes and document bytes stay outside the event log.
type OriginalGift struct {
	DocumentID string `json:"document_id"`
	MIMEType   string `json:"mime_type"`
	Stars      string `json:"stars"`
}

func (g OriginalGift) Validate() error {
	if !positiveDecimal(g.DocumentID) || !positiveDecimal(g.Stars) {
		return ErrInvalidPayload
	}
	switch g.MIMEType {
	case "application/x-tgsticker", "image/webp", "video/webm":
		return nil
	}
	return ErrInvalidPayload
}

type OriginalObservedPayload struct {
	Title    *string      `json:"title"`
	GiftID   string       `json:"gift_id"`
	Original OriginalGift `json:"original"`
}

func (p OriginalObservedPayload) Validate() error {
	if (CollectionAddedPayload{GiftID: p.GiftID, Title: p.Title}).Validate() != nil {
		return ErrInvalidPayload
	}
	return p.Original.Validate()
}

// CollectionAddedPayload is the catalog.collection_added payload (§7.7).
// A null Title records unavailable, never an invented title.
type CollectionAddedPayload struct {
	GiftID string  `json:"gift_id"`
	Title  *string `json:"title"`
}

func (p CollectionAddedPayload) Validate() error {
	if !positiveDecimal(p.GiftID) || p.Title != nil && !validText(*p.Title) {
		return ErrInvalidPayload
	}
	return nil
}

// SupplyChangedPayload is the catalog.supply_changed payload (§7.7). Null
// fields stay unavailable and distinct from observed zero; at least one of
// issued/total must actually change.
type SupplyChangedPayload struct {
	GiftID    string  `json:"gift_id"`
	OldIssued *uint32 `json:"old_issued"`
	NewIssued *uint32 `json:"new_issued"`
	OldTotal  *uint32 `json:"old_total"`
	NewTotal  *uint32 `json:"new_total"`
}

func (p SupplyChangedPayload) Validate() error {
	if !positiveDecimal(p.GiftID) || !supplyPair(p.OldIssued, p.OldTotal) || !supplyPair(p.NewIssued, p.NewTotal) {
		return ErrInvalidPayload
	}
	if equalUint32Ptr(p.OldIssued, p.NewIssued) && equalUint32Ptr(p.OldTotal, p.NewTotal) {
		return ErrInvalidPayload
	}
	return nil
}

func supplyPair(issued, total *uint32) bool {
	for _, value := range []*uint32{issued, total} {
		if value != nil && *value > 2147483647 {
			return false
		}
	}
	return issued == nil || total == nil || *total >= *issued
}

func equalUint32Ptr(a, b *uint32) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Mint origins (§7.7 item.minted).
const (
	OriginAuction = "auction"
	OriginUpgrade = "upgrade"
	OriginCraft   = "craft"
)

// MintedColors are backdrop colors as observed upstream.
type MintedColors struct {
	Center  string `json:"center"`
	Edge    string `json:"edge"`
	Pattern string `json:"pattern"`
	Text    string `json:"text"`
}

// MintedAttribute mirrors the public attribute shape of a sources observation
// without importing that package (which already imports this one).
type MintedAttribute struct {
	Name           string        `json:"name"`
	RarityPermille *uint16       `json:"rarity_permille"`
	RarityTier     string        `json:"rarity_tier"`
	DocumentID     string        `json:"document_id,omitempty"`
	BackdropID     *uint32       `json:"backdrop_id,omitempty"`
	Colors         *MintedColors `json:"colors,omitempty"`
}

func (a MintedAttribute) validate(backdrop bool) error {
	if !validText(a.Name) {
		return ErrInvalidPayload
	}
	if a.RarityPermille != nil {
		if a.RarityTier != "" || *a.RarityPermille > 1000 {
			return ErrInvalidPayload
		}
	} else {
		switch a.RarityTier {
		case "uncommon", "rare", "epic", "legendary":
		default:
			return ErrInvalidPayload
		}
	}
	if !backdrop {
		if !positiveDecimal(a.DocumentID) || a.BackdropID != nil || a.Colors != nil {
			return ErrInvalidPayload
		}
		return nil
	}
	if a.DocumentID != "" || a.BackdropID == nil || *a.BackdropID > 2147483647 || a.Colors == nil {
		return ErrInvalidPayload
	}
	for _, color := range []string{a.Colors.Center, a.Colors.Edge, a.Colors.Pattern, a.Colors.Text} {
		if len(color) != 7 || color[0] != '#' || !lowerHex(color[1:], 6) {
			return ErrInvalidPayload
		}
	}
	return nil
}

type MintedAttributes struct {
	Model    MintedAttribute `json:"model"`
	Pattern  MintedAttribute `json:"pattern"`
	Backdrop MintedAttribute `json:"backdrop"`
}

// Item custody states carried on item.minted (plan 3.2). Derived by the
// adapter from upstream field presence only; "" is the legacy unknown.
const (
	CustodyInTelegram = "in_telegram"
	CustodyHosted     = "hosted"
	CustodyOnChain    = "on_chain"
	CustodyBurned     = "burned"
)

// ItemMintedPayload is the item.minted payload (§7.7). It deliberately has no
// owner field: observations carry no Telegram owner identity into events here.
// Custody records where the item lives at first observation (presence-derived
// public facts only); Burned mirrors the upstream burned flag for legacy
// payloads that predate Custody. Supply (issued/total) deliberately travels
// on catalog.supply_changed, not here, so one supply event serves a collection.
type ItemMintedPayload struct {
	GiftID     string           `json:"gift_id"`
	Slug       string           `json:"slug"`
	Num        uint32           `json:"num"`
	NFTAddress *string          `json:"nft_address"`
	Origin     string           `json:"origin"`
	Custody    string           `json:"custody,omitempty"`
	Burned     bool             `json:"burned,omitempty"`
	Attributes MintedAttributes `json:"attributes"`
}

func (p ItemMintedPayload) Validate() error {
	slug, err := ids.ParseGiftSlug(p.Slug)
	if !positiveDecimal(p.GiftID) || err != nil || slug.Num != p.Num {
		return ErrInvalidPayload
	}
	if p.NFTAddress != nil && !rawAddress(*p.NFTAddress) {
		return ErrInvalidPayload
	}
	switch p.Custody {
	case "":
		// Legacy payload: custody unknown, Burned flag may stand alone.
	case CustodyInTelegram:
		if p.Burned || p.NFTAddress != nil {
			return ErrInvalidPayload
		}
	case CustodyHosted, CustodyOnChain:
		if p.Burned || p.NFTAddress == nil {
			return ErrInvalidPayload
		}
	case CustodyBurned:
		if !p.Burned {
			return ErrInvalidPayload
		}
	default:
		return ErrInvalidPayload
	}
	switch p.Origin {
	case OriginAuction, OriginUpgrade, OriginCraft:
	default:
		return ErrInvalidPayload
	}
	if p.Attributes.Model.validate(false) != nil || p.Attributes.Pattern.validate(false) != nil || p.Attributes.Backdrop.validate(true) != nil {
		return ErrInvalidPayload
	}
	return nil
}

// CustodyChangedPayload is the item.custody_changed payload (§7.7) for a gift
// whose NFT is held for a Telegram profile: it has no wallet owner, and no
// Telegram identity is carried.
type CustodyChangedPayload struct {
	Slug              string `json:"slug"`
	NFTAddress        string `json:"nft_address"`
	CollectionAddress string `json:"collection_address"`
	Custody           string `json:"custody"`
	Basis             string `json:"basis"`
}

func (p CustodyChangedPayload) Validate() error {
	if _, err := ids.ParseGiftSlug(p.Slug); err != nil {
		return ErrInvalidPayload
	}
	if !rawAddress(p.NFTAddress) || !rawAddress(p.CollectionAddress) || p.Custody != CustodyInTelegram || p.Basis != BasisState {
		return ErrInvalidPayload
	}
	return nil
}

// BasisState marks an owner change read from the chain's current state: the
// holder differs from what was stored, and no transaction is known.
const BasisState = "state"

// BasisHistory marks a past transfer, or the mint, read from the chain after
// the fact (ADR 0046). It records what happened and never says who owns the
// gift now.
const BasisHistory = "history"

// OwnerChangedPayload is the item.owner_changed payload (§7.7), built from a
// chain transfer observation, with Basis "state" from the current holder, or
// with Basis "history" from a past transaction, where the mint has no sender.
// Slug stays null on transfers until a general NFT-address-to-slug mapping is
// proven; wallet addresses are public chain facts, never Telegram peer
// identities.
type OwnerChangedPayload struct {
	Slug              *string `json:"slug"`
	NFTAddress        string  `json:"nft_address"`
	CollectionAddress string  `json:"collection_address"`
	FromWallet        *string `json:"from_wallet"`
	ToWallet          *string `json:"to_wallet"`
	TxHash            string  `json:"tx_hash"`
	LT                string  `json:"lt"`
	MsgIndex          uint32  `json:"msg_index"`
	Basis             string  `json:"basis,omitempty"`
	// ToLabel and ToIsWallet describe the new holder; state basis only.
	ToLabel    *string `json:"to_label,omitempty"`
	ToIsWallet *bool   `json:"to_is_wallet,omitempty"`
	// TraceID joins the transfers that happened together; history basis only.
	TraceID string `json:"trace_id,omitempty"`
}

// maxWalletLabel bounds a provider's public name for an address.
const maxWalletLabel = 128

func (p OwnerChangedPayload) Validate() error {
	if p.Slug != nil {
		if _, err := ids.ParseGiftSlug(*p.Slug); err != nil {
			return ErrInvalidPayload
		}
	}
	if !rawAddress(p.NFTAddress) || !rawAddress(p.CollectionAddress) {
		return ErrInvalidPayload
	}
	if p.TraceID != "" && p.Basis != BasisHistory {
		return ErrInvalidPayload
	}
	switch p.Basis {
	case BasisHistory:
		if p.Slug == nil || p.ToWallet == nil || p.MsgIndex != 0 || !lowerHex(p.TxHash, 64) ||
			!canonicalUint64(p.LT) || !lowerHex(p.TraceID, 64) || p.ToLabel != nil || p.ToIsWallet != nil {
			return ErrInvalidPayload
		}
	case BasisState:
		if p.TxHash != "" || p.LT != "" || p.MsgIndex != 0 || p.ToWallet == nil {
			return ErrInvalidPayload
		}
		if p.ToLabel != nil && (*p.ToLabel == "" || utf8.RuneCountInString(*p.ToLabel) > maxWalletLabel) {
			return ErrInvalidPayload
		}
	case "":
		if !lowerHex(p.TxHash, 64) || !canonicalUint64(p.LT) || p.ToLabel != nil || p.ToIsWallet != nil {
			return ErrInvalidPayload
		}
	default:
		return ErrInvalidPayload
	}
	if p.FromWallet == nil && p.ToWallet == nil {
		return ErrInvalidPayload
	}
	for _, wallet := range []*string{p.FromWallet, p.ToWallet} {
		if wallet != nil && !rawAddress(*wallet) {
			return ErrInvalidPayload
		}
	}
	return nil
}

func positiveDecimal(value string) bool {
	n, err := strconv.ParseInt(value, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == value
}

func canonicalUint64(value string) bool {
	n, err := strconv.ParseUint(value, 10, 64)
	return err == nil && n != 0 && strconv.FormatUint(n, 10) == value
}

func rawAddress(value string) bool {
	parts := strings.Split(value, ":")
	if len(parts) != 2 || !lowerHex(parts[1], 64) {
		return false
	}
	wc, err := strconv.ParseInt(parts[0], 10, 8)
	return err == nil && strconv.FormatInt(wc, 10) == parts[0]
}

func lowerHex(value string, size int) bool {
	if len(value) != size {
		return false
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Listing markets and currencies (adapter-facing names).
var KnownListingMarkets = map[string]bool{
	"telegram": true, "fragment": true, "getgems": true,
	"mrkt": true, "portals": true, "tonnel": true,
}

func validPriceNative(v string) bool {
	if len(v) == 0 || len(v) > 38 {
		return false
	}
	for _, c := range v {
		if c < '0' || c > '9' {
			return false
		}
	}
	if len(v) > 1 && v[0] == '0' {
		return false
	}
	return v != "0"
}

func validListingBase(slug, giftID string, num uint32, market, currency string, listedAt, priceChangedAt time.Time) bool {
	parsed, err := ids.ParseGiftSlug(slug)
	return err == nil && parsed.Num == num && positiveDecimal(giftID) &&
		KnownListingMarkets[market] && (currency == "STARS" || currency == "GRAM") &&
		!listedAt.IsZero() && !priceChangedAt.IsZero() && !priceChangedAt.Before(listedAt)
}

// validSecondaryPair checks the optional second price of a dual-currency
// listing: both fields present with a distinct valid currency and an
// exact positive price, or both absent.
func validSecondaryPair(primary string, currency2, price2 *string) bool {
	if (currency2 == nil) != (price2 == nil) {
		return false
	}
	if currency2 == nil {
		return true
	}
	return (*currency2 == "STARS" || *currency2 == "GRAM") && *currency2 != primary && validPriceNative(*price2)
}

// ListingCreatedPayload is the listing.created payload (§7.7). Currency2/
// PriceNative2 carry the second observed price of the same listing
// (ADR 0042 follow-up); both null for single-currency listings.
type ListingCreatedPayload struct {
	GiftID       string  `json:"gift_id"`
	Slug         string  `json:"slug"`
	Num          uint32  `json:"num"`
	Market       string  `json:"market"`
	Currency     string  `json:"currency"`
	PriceNative  string  `json:"price_native"`
	Currency2    *string `json:"currency_2"`
	PriceNative2 *string `json:"price_native_2"`
	// MissedCount carries the absolute consecutive-miss count for
	// refresh events emitted by sweep diffing; null = keep DB value
	// (creations default to 0 in the projector).
	MissedCount    *int      `json:"missed_count"`
	ListedAt       time.Time `json:"listed_at"`
	PriceChangedAt time.Time `json:"price_changed_at"`
}

func validMissedCount(v *int) bool {
	return v == nil || (*v >= 0 && *v < 100)
}

func (p ListingCreatedPayload) Validate() error {
	if !validListingBase(p.Slug, p.GiftID, p.Num, p.Market, p.Currency, p.ListedAt, p.PriceChangedAt) || !validPriceNative(p.PriceNative) {
		return ErrInvalidPayload
	}
	if !validSecondaryPair(p.Currency, p.Currency2, p.PriceNative2) || !validMissedCount(p.MissedCount) {
		return ErrInvalidPayload
	}
	return nil
}

// ListingPriceChangedPayload is the listing.price_changed payload (§7.7).
// Currency2/PriceNative2/OldPriceNative2 carry the secondary price pair
// (new secondary, and its prior value when observed); all null for
// single-currency listings.
type ListingPriceChangedPayload struct {
	GiftID          string  `json:"gift_id"`
	Slug            string  `json:"slug"`
	Num             uint32  `json:"num"`
	Market          string  `json:"market"`
	Currency        string  `json:"currency"`
	OldPriceNative  *string `json:"old_price_native"`
	NewPriceNative  string  `json:"new_price_native"`
	Currency2       *string `json:"currency_2"`
	PriceNative2    *string `json:"price_native_2"`
	OldPriceNative2 *string `json:"old_price_native_2"`
	MissedCount     *int    `json:"missed_count"`
	// StaleMark (floor-pass only): this refresh carries no new price
	// observation; it only flags the listing stale because a cheaper
	// sort_by_price page proved it should have been visible.
	StaleMark      bool      `json:"stale_mark"`
	ListedAt       time.Time `json:"listed_at"`
	PriceChangedAt time.Time `json:"price_changed_at"`
}

func (p ListingPriceChangedPayload) Validate() error {
	if !validListingBase(p.Slug, p.GiftID, p.Num, p.Market, p.Currency, p.ListedAt, p.PriceChangedAt) || !validPriceNative(p.NewPriceNative) {
		return ErrInvalidPayload
	}
	if p.OldPriceNative != nil && !validPriceNative(*p.OldPriceNative) {
		return ErrInvalidPayload
	}
	if !validSecondaryPair(p.Currency, p.Currency2, p.PriceNative2) {
		return ErrInvalidPayload
	}
	if p.OldPriceNative2 != nil && !validPriceNative(*p.OldPriceNative2) {
		return ErrInvalidPayload
	}
	if !validMissedCount(p.MissedCount) {
		return ErrInvalidPayload
	}
	return nil
}

// Listing removal reasons.
const (
	ListingRemovedSold      = "sold"
	ListingRemovedCancelled = "cancelled"
	ListingRemovedExpired   = "expired"
	ListingRemovedDelisted  = "delisted"
)

// ListingRemovedPayload is the listing.removed payload (§7.7). The last
// observed price is carried when known and stays null when unavailable.
type ListingRemovedPayload struct {
	GiftID      string  `json:"gift_id"`
	Slug        string  `json:"slug"`
	Num         uint32  `json:"num"`
	Market      string  `json:"market"`
	Reason      string  `json:"reason"`
	PriceNative *string `json:"price_native"`
}

func (p ListingRemovedPayload) Validate() error {
	parsed, err := ids.ParseGiftSlug(p.Slug)
	if err != nil || parsed.Num != p.Num || !positiveDecimal(p.GiftID) || !KnownListingMarkets[p.Market] {
		return ErrInvalidPayload
	}
	switch p.Reason {
	case ListingRemovedSold, ListingRemovedCancelled, ListingRemovedExpired, ListingRemovedDelisted:
	default:
		return ErrInvalidPayload
	}
	if p.PriceNative != nil && !validPriceNative(*p.PriceNative) {
		return ErrInvalidPayload
	}
	return nil
}

// Name asset kinds.
const (
	NameUsername = "username"
	NameNumber   = "number"
)

// Name states (plan section 6.6 state machine; sold settles as owned).
var KnownNameStates = map[string]bool{
	"available": true, "auction": true, "for_sale": true, "owned": true, "assigned": true,
}

// NameStateChangedPayload is the name.state_changed payload (§7.7).
type NameStateChangedPayload struct {
	Kind          string     `json:"kind"`
	Value         string     `json:"value"`
	FromState     *string    `json:"from_state"`
	ToState       string     `json:"to_state"`
	PriceNative   *string    `json:"price_native"`
	Currency      *string    `json:"currency"`
	OwnerWallet   *string    `json:"owner_wallet"`
	NFTAddress    *string    `json:"nft_address"`
	AuctionEndsAt *time.Time `json:"auction_ends_at"`
}

func (p NameStateChangedPayload) Validate() error {
	switch p.Kind {
	case NameUsername:
		normalized, err := ids.Username(p.Value)
		if err != nil || normalized != p.Value || len(p.Value) == 0 || p.Value[0] < 'a' || p.Value[0] > 'z' {
			// Usernames must start with a letter for the names table shape.
			return ErrInvalidPayload
		}
	case NameNumber:
		normalized, err := ids.Number(p.Value)
		if err != nil || normalized != p.Value {
			return ErrInvalidPayload
		}
	default:
		return ErrInvalidPayload
	}
	if !KnownNameStates[p.ToState] {
		return ErrInvalidPayload
	}
	if p.FromState != nil && !KnownNameStates[*p.FromState] {
		return ErrInvalidPayload
	}
	if (p.PriceNative == nil) != (p.Currency == nil) {
		return ErrInvalidPayload
	}
	if p.PriceNative != nil && !validPriceNative(*p.PriceNative) {
		return ErrInvalidPayload
	}
	if p.Currency != nil && *p.Currency != "STARS" && *p.Currency != "GRAM" {
		return ErrInvalidPayload
	}
	if p.OwnerWallet != nil && !rawAddress(*p.OwnerWallet) {
		return ErrInvalidPayload
	}
	if p.NFTAddress != nil && !rawAddress(*p.NFTAddress) {
		return ErrInvalidPayload
	}
	return nil
}

func validText(value string) bool {
	if strings.TrimSpace(value) == "" || !utf8.ValidString(value) || utf8.RuneCountInString(value) > 256 {
		return false
	}
	for _, c := range value {
		if c < 32 || c == 127 {
			return false
		}
	}
	return true
}
