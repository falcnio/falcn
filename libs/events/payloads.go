package events

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lochin-app/lochin/libs/ids"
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

// ItemMintedPayload is the item.minted payload (§7.7). It deliberately has no
// owner field: observations carry no Telegram owner identity into events here.
type ItemMintedPayload struct {
	GiftID     string           `json:"gift_id"`
	Slug       string           `json:"slug"`
	Num        uint32           `json:"num"`
	NFTAddress *string          `json:"nft_address"`
	Origin     string           `json:"origin"`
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

// OwnerChangedPayload is the item.owner_changed payload (§7.7) built from a
// chain transfer observation. Slug stays null until a general
// NFT-address-to-slug mapping is proven; wallet addresses are public chain
// facts, never Telegram peer identities.
type OwnerChangedPayload struct {
	Slug              *string `json:"slug"`
	NFTAddress        string  `json:"nft_address"`
	CollectionAddress string  `json:"collection_address"`
	FromWallet        *string `json:"from_wallet"`
	ToWallet          *string `json:"to_wallet"`
	TxHash            string  `json:"tx_hash"`
	LT                string  `json:"lt"`
	MsgIndex          uint32  `json:"msg_index"`
}

func (p OwnerChangedPayload) Validate() error {
	if p.Slug != nil {
		if _, err := ids.ParseGiftSlug(*p.Slug); err != nil {
			return ErrInvalidPayload
		}
	}
	if !rawAddress(p.NFTAddress) || !rawAddress(p.CollectionAddress) || !lowerHex(p.TxHash, 64) || !canonicalUint64(p.LT) {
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
