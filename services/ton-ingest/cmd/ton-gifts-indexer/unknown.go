package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/falcnio/falcn/libs/events"
	"github.com/falcnio/falcn/libs/ids"
	"github.com/falcnio/falcn/libs/normalize"
)

const (
	kindModel    = 1
	kindPattern  = 2
	kindBackdrop = 3

	itemOnChain = 3
)

var tierNames = map[int64]string{1: "uncommon", 2: "rare", 3: "epic", 4: "legendary"}

// chainGift is what a gift NFT's public metadata says about the gift.
type chainGift struct {
	Num                      uint32
	Model, Pattern, Backdrop string
}

// chainGiftOf reads the number and the three trait names from a gift NFT's
// metadata. The number must agree with the gift's media address, which carries
// the collection's observed prefix in lower case. The metadata also holds the
// original sender, recipient and message: they are never decoded.
func chainGiftOf(prefix string, raw json.RawMessage) (chainGift, bool) {
	var meta struct {
		Name       string `json:"name"`
		Image      string `json:"image"`
		Attributes []struct {
			Trait string `json:"trait_type"`
			Value string `json:"value"`
		} `json:"attributes"`
	}
	if prefix == "" || json.Unmarshal(raw, &meta) != nil {
		return chainGift{}, false
	}
	mark := strings.LastIndex(meta.Name, " #")
	if mark < 0 {
		return chainGift{}, false
	}
	text := meta.Name[mark+2:]
	num, err := strconv.ParseUint(text, 10, 31)
	if err != nil || num == 0 || strconv.FormatUint(num, 10) != text {
		return chainGift{}, false
	}
	stem := "https://nft.fragment.com/gift/" + strings.ToLower(prefix) + "-" + text + "."
	if !strings.HasPrefix(meta.Image, stem) {
		return chainGift{}, false
	}
	gift := chainGift{Num: uint32(num)}
	fields := map[string]*string{"Model": &gift.Model, "Symbol": &gift.Pattern, "Backdrop": &gift.Backdrop}
	for _, attribute := range meta.Attributes {
		if field := fields[attribute.Trait]; field != nil {
			if *field != "" {
				return chainGift{}, false
			}
			*field = attribute.Value
		}
	}
	return gift, gift.Model != "" && gift.Pattern != "" && gift.Backdrop != ""
}

type trait struct {
	kind int
	name string
}

// storedTrait is a trait as Telegram described it for this collection.
type storedTrait struct {
	id    int64
	facts events.MintedAttribute
}

type storedItem struct {
	model, pattern, backdrop int64
	addressed                bool
	state                    int
	owner                    *string
}

// collectionRecord is what is stored about one collection: its observed slug
// prefix, its gifts by number and the traits seen so far.
type collectionRecord struct {
	prefix string
	items  map[uint32]storedItem
	traits map[trait]storedTrait
	// absent collects the trait names the chain has and we do not.
	absent map[trait]bool
}

func loadCollectionRecord(ctx context.Context, db *sql.DB, giftID string) (*collectionRecord, error) {
	record := &collectionRecord{items: map[uint32]storedItem{}, traits: map[trait]storedTrait{}, absent: map[trait]bool{}}
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(slug_prefix,'') FROM collections WHERE gift_id=$1::bigint`, giftID).Scan(&record.prefix); err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
		SELECT attr_id, kind, name, rarity_permille, rarity_tier, doc_id, backdrop_id, colors
		FROM attributes WHERE gift_id=$1::bigint`, giftID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var stored storedTrait
		var kind int
		var permille, tier, document, backdrop sql.NullInt64
		var colors []byte
		if err := rows.Scan(&stored.id, &kind, &stored.facts.Name, &permille, &tier, &document, &backdrop, &colors); err != nil {
			return nil, err
		}
		if permille.Valid {
			value := uint16(permille.Int64)
			stored.facts.RarityPermille = &value
		} else {
			stored.facts.RarityTier = tierNames[tier.Int64]
		}
		if document.Valid {
			stored.facts.DocumentID = strconv.FormatInt(document.Int64, 10)
		}
		if backdrop.Valid {
			value := uint32(backdrop.Int64)
			stored.facts.BackdropID = &value
		}
		if len(colors) > 0 {
			if err := json.Unmarshal(colors, &stored.facts.Colors); err != nil {
				return nil, err
			}
		}
		record.traits[trait{kind, stored.facts.Name}] = stored
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	items, err := db.QueryContext(ctx, `
		SELECT num, model_id, pattern_id, backdrop_id, nft_address IS NOT NULL, state,
		       CASE WHEN owner_kind=2 THEN owner_wallet END
		FROM items WHERE gift_id=$1::bigint`, giftID)
	if err != nil {
		return nil, err
	}
	defer items.Close()
	for items.Next() {
		var num uint32
		var item storedItem
		if err := items.Scan(&num, &item.model, &item.pattern, &item.backdrop, &item.addressed, &item.state, &item.owner); err != nil {
			return nil, err
		}
		record.items[num] = item
	}
	return record, items.Err()
}

// unknownCounts compares one collection's NFTs with what is stored. It holds
// counts only.
type unknownCounts struct {
	GiftID  string `json:"gift_id"`
	Title   string `json:"title"`
	Fetched int    `json:"fetched"`
	// Checked NFTs are on record by address; Differs is those whose metadata
	// disagrees with the stored number or traits.
	Checked int `json:"checked"`
	Differs int `json:"differs"`
	Unknown int `json:"unknown"`
	// Unreadable metadata does not give this collection's number and traits.
	Unreadable int `json:"unreadable"`
	// OnRecordNoAddress is a gift already stored without a chain address;
	// OnRecordOtherAddress is one stored with a different address.
	OnRecordNoAddress    int `json:"on_record_no_address"`
	OnRecordOtherAddress int `json:"on_record_other_address"`
	OnRecordTraitsDiffer int `json:"on_record_traits_differ"`
	// NotOnRecord gifts split by whether all three trait names are stored.
	NotOnRecord     int `json:"not_on_record"`
	TraitsStored    int `json:"traits_stored"`
	Crafted         int `json:"crafted"`
	MissingModel    int `json:"missing_model"`
	MissingSymbol   int `json:"missing_symbol"`
	MissingBackdrop int `json:"missing_backdrop"`
	MissingNames    int `json:"missing_names"`
}

// foundGift is an NFT that can be stored: a gift not on record, or one on
// record without its address.
type foundGift struct {
	num        uint32
	slug       string
	origin     string
	attributes events.MintedAttributes
	linked     bool
	state      int
	owner      *string
}

func (f foundGift) event(giftID, address string, now time.Time) (events.Event, error) {
	return normalize.ChainMinted(normalize.ChainGift{
		GiftID: giftID, Slug: f.slug, Num: f.num, NFTAddress: address,
		Origin: f.origin, Attributes: f.attributes, ObservedAt: now,
	}, now)
}

type appender interface {
	Append(context.Context, events.Event, time.Time) (events.Event, bool, error)
}

// collectionSweep is one collection's walk of its NFTs.
type collectionSweep struct {
	giftID string
	// known holds the gifts on record by chain address.
	known map[string]knownItem
	// stored is nil unless the run counts or records unknown NFTs.
	stored       *collectionRecord
	counts       *unknownCounts
	summary      *runSummary
	store        appender
	mint, dryRun bool
	limit        int
}

// giftOf returns the gift an NFT belongs to, for its holder and listing to be
// recorded. With -mint an NFT that is not on record is stored first. ok is
// false when there is nothing to record against.
func (s *collectionSweep) giftOf(ctx context.Context, address string, raw json.RawMessage, now time.Time) (knownItem, bool) {
	if item, ok := s.known[address]; ok {
		s.summary.Matched++
		if s.dryRun {
			s.stored.check(item.Num, raw, s.counts)
		}
		return item, true
	}
	if s.stored == nil {
		return knownItem{}, false
	}
	found, usable := s.stored.find(raw, s.counts)
	if !usable || !s.mint {
		return knownItem{}, false
	}
	if s.limit > 0 && s.summary.GiftsRecorded+s.summary.AddressesLinked >= s.limit {
		s.summary.OverLimit++
		return knownItem{}, false
	}
	event, err := found.event(s.giftID, address, now)
	deduped := false
	if err == nil && !s.dryRun {
		_, deduped, err = s.store.Append(ctx, event, now)
	}
	switch {
	case err != nil:
		s.summary.Skipped++
		return knownItem{}, false
	case deduped:
		// An earlier run stored it and recorded its holder; the projector has
		// not applied it yet.
		s.summary.RecordsDeduped++
		return knownItem{}, false
	case found.linked:
		s.summary.AddressesLinked++
	default:
		s.summary.GiftsRecorded++
	}
	s.stored.markAddressed(found.num)
	return knownItem{GiftID: s.giftID, Slug: found.slug, Num: found.num, NFTAddress: address, Owner: found.owner, State: found.state}, true
}

// find says what an NFT with an unrecorded address is, and counts it. ok is
// false when it must be left alone.
func (r *collectionRecord) find(raw json.RawMessage, counts *unknownCounts) (foundGift, bool) {
	counts.Unknown++
	gift, ok := chainGiftOf(r.prefix, raw)
	if !ok {
		counts.Unreadable++
		return foundGift{}, false
	}
	item, onRecord := r.items[gift.Num]
	if onRecord && item.addressed {
		counts.OnRecordOtherAddress++
		return foundGift{}, false
	}
	model, hasModel := r.traits[trait{kindModel, gift.Model}]
	pattern, hasPattern := r.traits[trait{kindPattern, gift.Pattern}]
	backdrop, hasBackdrop := r.traits[trait{kindBackdrop, gift.Backdrop}]
	if onRecord {
		counts.OnRecordNoAddress++
		if !hasModel || !hasPattern || !hasBackdrop || item.model != model.id || item.pattern != pattern.id || item.backdrop != backdrop.id {
			counts.OnRecordTraitsDiffer++
			return foundGift{}, false
		}
	} else {
		counts.NotOnRecord++
		for _, needed := range []struct {
			trait   trait
			stored  bool
			missing *int
		}{
			{trait{kindModel, gift.Model}, hasModel, &counts.MissingModel},
			{trait{kindPattern, gift.Pattern}, hasPattern, &counts.MissingSymbol},
			{trait{kindBackdrop, gift.Backdrop}, hasBackdrop, &counts.MissingBackdrop},
		} {
			if !needed.stored {
				*needed.missing++
				if !r.absent[needed.trait] {
					r.absent[needed.trait] = true
					counts.MissingNames++
				}
			}
		}
		if !hasModel || !hasPattern || !hasBackdrop {
			return foundGift{}, false
		}
		counts.TraitsStored++
		item.state = itemOnChain
	}
	slug, err := ids.GiftSlugFor(r.prefix, gift.Num)
	if err != nil {
		return foundGift{}, false
	}
	// Only crafted gifts have a model whose rarity is a tier.
	origin := events.OriginUpgrade
	if model.facts.RarityTier != "" {
		origin = events.OriginCraft
		if !onRecord {
			counts.Crafted++
		}
	}
	return foundGift{
		num: gift.Num, slug: slug, origin: origin, linked: onRecord, state: item.state, owner: item.owner,
		attributes: events.MintedAttributes{Model: model.facts, Pattern: pattern.facts, Backdrop: backdrop.facts},
	}, true
}

// markAddressed notes that a gift is now on record with an address, so a second
// NFT claiming its number is left alone.
func (r *collectionRecord) markAddressed(num uint32) {
	item := r.items[num]
	item.addressed = true
	r.items[num] = item
}

// check compares the metadata of an NFT on record with the stored gift.
func (r *collectionRecord) check(num uint32, raw json.RawMessage, counts *unknownCounts) {
	counts.Checked++
	gift, ok := chainGiftOf(r.prefix, raw)
	item := r.items[num]
	if !ok || gift.Num != num ||
		r.traits[trait{kindModel, gift.Model}].id != item.model ||
		r.traits[trait{kindPattern, gift.Pattern}].id != item.pattern ||
		r.traits[trait{kindBackdrop, gift.Backdrop}].id != item.backdrop {
		counts.Differs++
	}
}
