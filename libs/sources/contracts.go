// Package sources defines the first privacy-filtered adapter contracts.
// These are Lochin observations, not Telegram TL objects or TON provider JSON.
// Adapters must discard personal fields before constructing these values.
package sources

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/ids"
)

const MaxPageSize = 200

var ErrInvalidObservation = errors.New("invalid or unsupported source observation")

type Meta struct {
	SchemaVersion uint16    `json:"schema_version"`
	Source        string    `json:"source"`
	Provider      string    `json:"provider"`
	ObservedAt    time.Time `json:"observed_at"`
}

func (m Meta) Validate(now time.Time, source string) error {
	validProvider := source == "telegram" && m.Provider == "telegram" || source == "ton" && (m.Provider == "tonapi" || m.Provider == "toncenter")
	if m.SchemaVersion != 1 || m.Source != source || !validProvider || m.ObservedAt.IsZero() || m.ObservedAt.After(now) {
		return ErrInvalidObservation
	}
	return nil
}

// Collection does not contain a guessed slug prefix. A prefix can only be
// learned when a Gift observation supplies an actual case-sensitive slug.
// Null is unavailable, including catalog methods that do not expose issued
// collectible supply. Remaining base-gift stock must not be used as issued.
type Collection struct {
	Original *events.OriginalGift `json:"original,omitempty"`
	GiftID   string               `json:"gift_id"`
	Title    *string              `json:"title"`
	Issued   *uint32              `json:"issued"`
	Total    *uint32              `json:"total"`
	// AvailabilityResale/ResellMinStars are catalog resale-stock facts
	// (flags.4?long; nil = field absent, never rewritten to zero). They
	// order the listing-only backfill queue; they are never supply
	// denominators.
	AvailabilityResale *int64 `json:"availability_resale,omitempty"`
	ResellMinStars     *int64 `json:"resell_min_stars,omitempty"`
}

func (c Collection) Validate() error {
	if !positiveID(c.GiftID) || c.Title != nil && !validName(*c.Title) || c.Issued != nil && *c.Issued > 2147483647 || c.Total != nil && *c.Total > 2147483647 || c.Total != nil && c.Issued != nil && *c.Total < *c.Issued {
		return ErrInvalidObservation
	}
	if c.Original != nil && c.Original.Validate() != nil {
		return ErrInvalidObservation
	}
	if c.AvailabilityResale != nil && *c.AvailabilityResale < 0 ||
		c.ResellMinStars != nil && *c.ResellMinStars < 0 {
		return ErrInvalidObservation
	}
	return nil
}

type Catalog struct {
	Meta
	Hash        string       `json:"hash"`
	NotModified bool         `json:"not_modified"`
	Collections []Collection `json:"collections"`
}

func (c Catalog) Validate(now time.Time) error {
	if c.Meta.Validate(now, "telegram") != nil || c.Hash == "" || len(c.Hash) > 128 || c.Collections == nil || len(c.Collections) > 10000 || c.NotModified && len(c.Collections) != 0 {
		return ErrInvalidObservation
	}
	seen := make(map[string]bool, len(c.Collections))
	for _, collection := range c.Collections {
		if collection.Validate() != nil || seen[collection.GiftID] {
			return ErrInvalidObservation
		}
		seen[collection.GiftID] = true
	}
	return nil
}

type Rarity struct {
	Permille *uint16 `json:"permille,omitempty"`
	Tier     string  `json:"tier,omitempty"`
}

func (r Rarity) Validate() error {
	if r.Permille != nil {
		if r.Tier != "" || *r.Permille > 1000 {
			return ErrInvalidObservation
		}
		return nil
	}
	switch r.Tier {
	case "uncommon", "rare", "epic", "legendary":
		return nil
	}
	return ErrInvalidObservation
}

type Colors struct {
	Center  string `json:"center"`
	Edge    string `json:"edge"`
	Pattern string `json:"pattern"`
	Text    string `json:"text"`
}

type Attribute struct {
	Name       string  `json:"name"`
	Rarity     Rarity  `json:"rarity"`
	DocumentID string  `json:"document_id,omitempty"`
	BackdropID *uint32 `json:"backdrop_id,omitempty"`
	Colors     *Colors `json:"colors,omitempty"`
}

func (a Attribute) Validate(backdrop bool) error {
	if !validName(a.Name) || a.Rarity.Validate() != nil {
		return ErrInvalidObservation
	}
	if !backdrop {
		if !positiveID(a.DocumentID) || a.BackdropID != nil || a.Colors != nil {
			return ErrInvalidObservation
		}
		return nil
	}
	if a.DocumentID != "" || a.BackdropID == nil || *a.BackdropID > 2147483647 || a.Colors == nil {
		return ErrInvalidObservation
	}
	for _, color := range []string{a.Colors.Center, a.Colors.Edge, a.Colors.Pattern, a.Colors.Text} {
		if len(color) != 7 || color[0] != '#' || !lowerHex(color[1:], 6) {
			return ErrInvalidObservation
		}
	}
	return nil
}

type Attributes struct {
	Model    Attribute `json:"model"`
	Pattern  Attribute `json:"pattern"`
	Backdrop Attribute `json:"backdrop"`
}

// Gift custody states (plan 3.2 lifecycle). The Telegram adapter derives
// custody from field presence only (burned flag, gift_address, host_id);
// identity values are never carried. Legacy observations predate the field
// and validate with Custody == "" (unknown, never guessed downstream beyond
// the projector's documented legacy nft-presence fallback).
const (
	CustodyInTelegram = "in_telegram"
	CustodyHosted     = "hosted"
	CustodyOnChain    = "on_chain"
	CustodyBurned     = "burned"
)

// Gift deliberately omits all Telegram owner, host, original-details and bidder
// fields. Owner encryption and a broader typed schema are prerequisites for
// adding them; omitted identity is not evidence that an upstream owner is hidden.
// Issued/Total are the collection supply denominator observed on the unique
// gift object (plan 6.9); nil stays unavailable, distinct from observed zero.
type Gift struct {
	Meta
	GiftID     string     `json:"gift_id"`
	Slug       string     `json:"slug"`
	Num        uint32     `json:"num"`
	NFTAddress *string    `json:"nft_address"`
	Attributes Attributes `json:"attributes"`
	Crafted    bool       `json:"crafted"`
	Burned     bool       `json:"burned"`
	Custody    string     `json:"custody,omitempty"`
	Issued     *uint32    `json:"issued,omitempty"`
	Total      *uint32    `json:"total,omitempty"`
}

func (g Gift) Validate(now time.Time) error {
	slug, err := ids.ParseGiftSlug(g.Slug)
	if g.Meta.Validate(now, "telegram") != nil || !positiveID(g.GiftID) || err != nil || slug.Num != g.Num || g.NFTAddress != nil && !rawAddress(*g.NFTAddress) || g.Attributes.Model.Validate(false) != nil || g.Attributes.Pattern.Validate(false) != nil || g.Attributes.Backdrop.Validate(true) != nil {
		return ErrInvalidObservation
	}
	if g.Issued != nil && *g.Issued > 2147483647 || g.Total != nil && *g.Total > 2147483647 ||
		g.Issued != nil && g.Total != nil && *g.Total < *g.Issued {
		return ErrInvalidObservation
	}
	switch g.Custody {
	case "":
		// Legacy observation: custody unknown (the burned flag alone still
		// describes it). Downstream legacy fallback is documented at the
		// projector, never a guessed hosted/on-chain split.
	case CustodyInTelegram:
		if g.Burned || g.NFTAddress != nil {
			return ErrInvalidObservation
		}
	case CustodyHosted, CustodyOnChain:
		if g.Burned || g.NFTAddress == nil {
			return ErrInvalidObservation
		}
	case CustodyBurned:
		if !g.Burned {
			return ErrInvalidObservation
		}
	default:
		return ErrInvalidObservation
	}
	return nil
}

type Transfer struct {
	Meta
	TxHash            string          `json:"tx_hash"`
	LT                string          `json:"lt"`
	MsgIndex          uint32          `json:"msg_index"`
	Finality          events.Finality `json:"finality"`
	EventTime         time.Time       `json:"event_time"`
	NFTAddress        string          `json:"nft_address"`
	CollectionAddress string          `json:"collection_address"`
	FromWallet        *string         `json:"from_wallet"`
	ToWallet          *string         `json:"to_wallet"`
}

func (t Transfer) Validate(now time.Time) error {
	if t.Meta.Validate(now, "ton") != nil || !lowerHex(t.TxHash, 64) || !unsignedDecimal(t.LT, 64) || t.LT == "0" || t.EventTime.IsZero() || t.EventTime.After(t.ObservedAt) || !rawAddress(t.NFTAddress) || !rawAddress(t.CollectionAddress) || t.FromWallet == nil && t.ToWallet == nil {
		return ErrInvalidObservation
	}
	if t.Finality != events.Pending && t.Finality != events.Final {
		return ErrInvalidObservation
	}
	for _, wallet := range []*string{t.FromWallet, t.ToWallet} {
		if wallet != nil && !rawAddress(*wallet) {
			return ErrInvalidObservation
		}
	}
	return nil
}

// ObservationID excludes the provider, so failover between TonAPI and Toncenter
// does not manufacture a second event. Finality transitions remain distinct.
func (t Transfer) ObservationID() (string, error) {
	if t.Validate(t.ObservedAt) != nil {
		return "", ErrInvalidObservation
	}
	return TONObservationID(t.TxHash, t.LT, t.MsgIndex, t.Finality)
}

// TONObservationID is shared by provider adapters after verifying coordinates.
// It does not certify an ownership payload or publish a durable event.
func TONObservationID(txHash, lt string, msgIndex uint32, finality events.Finality) (string, error) {
	if !lowerHex(txHash, 64) || !unsignedDecimal(lt, 64) || lt == "0" || finality != events.Pending && finality != events.Final {
		return "", ErrInvalidObservation
	}
	key := txHash + ":" + lt + ":" + strconv.FormatUint(uint64(msgIndex), 10) + ":" + string(finality)
	return events.ID("ton", key)
}

// SupersedesID returns a candidate predecessor. A normalizer must check that the
// pending observation was committed before adding a supersedes link to its log.
func (t Transfer) SupersedesID() (string, error) {
	if t.Validate(t.ObservedAt) != nil {
		return "", ErrInvalidObservation
	}
	if t.Finality == events.Pending {
		return "", nil
	}
	t.Finality = events.Pending
	return t.ObservationID()
}

type TransferPage struct {
	Transfers  []Transfer `json:"transfers"`
	NextCursor *string    `json:"next_cursor"`
}

func (p TransferPage) Validate(now time.Time) error {
	if p.Transfers == nil || len(p.Transfers) > MaxPageSize || p.NextCursor != nil && (*p.NextCursor == "" || len(*p.NextCursor) > 512 || len(p.Transfers) == 0) {
		return ErrInvalidObservation
	}
	for _, transfer := range p.Transfers {
		if transfer.Validate(now) != nil {
			return ErrInvalidObservation
		}
	}
	return nil
}

type TelegramSource interface {
	Catalog(context.Context, string) (Catalog, error)
	Gift(context.Context, string) (Gift, error)
}

type ChainSource interface {
	Transfers(context.Context, string, int) (TransferPage, error)
}

func positiveID(value string) bool {
	n, err := strconv.ParseInt(value, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == value
}

func unsignedDecimal(value string, bits int) bool {
	n, err := strconv.ParseUint(value, 10, bits)
	return err == nil && strconv.FormatUint(n, 10) == value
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

// Only canonical standard raw addresses are accepted at this boundary.
// User-friendly address conversion belongs to a reviewed live adapter.
func rawAddress(value string) bool {
	parts := strings.Split(value, ":")
	if len(parts) != 2 || !lowerHex(parts[1], 64) {
		return false
	}
	wc, err := strconv.ParseInt(parts[0], 10, 8)
	return err == nil && strconv.FormatInt(wc, 10) == parts[0]
}

func validName(value string) bool {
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
