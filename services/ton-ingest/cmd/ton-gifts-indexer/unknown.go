package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
)

const (
	kindModel    = 1
	kindPattern  = 2
	kindBackdrop = 3
)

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

// collectionRecord is what is stored about one collection: its observed slug
// prefix, which numbers are on record (true when with a chain address) and the
// trait names seen so far.
type collectionRecord struct {
	prefix string
	nums   map[uint32]bool
	traits map[trait]bool
}

func loadCollectionRecord(ctx context.Context, db *sql.DB, giftID string) (collectionRecord, error) {
	record := collectionRecord{nums: map[uint32]bool{}, traits: map[trait]bool{}}
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(slug_prefix,'') FROM collections WHERE gift_id=$1::bigint`, giftID).Scan(&record.prefix); err != nil {
		return record, err
	}
	rows, err := db.QueryContext(ctx, `SELECT num, nft_address IS NOT NULL FROM items WHERE gift_id=$1::bigint`, giftID)
	if err != nil {
		return record, err
	}
	defer rows.Close()
	for rows.Next() {
		var num uint32
		var addressed bool
		if err := rows.Scan(&num, &addressed); err != nil {
			return record, err
		}
		record.nums[num] = addressed
	}
	if err := rows.Err(); err != nil {
		return record, err
	}
	traits, err := db.QueryContext(ctx, `SELECT kind, name FROM attributes WHERE gift_id=$1::bigint`, giftID)
	if err != nil {
		return record, err
	}
	defer traits.Close()
	for traits.Next() {
		var t trait
		if err := traits.Scan(&t.kind, &t.name); err != nil {
			return record, err
		}
		record.traits[t] = true
	}
	return record, traits.Err()
}

// unknownCounts describes the NFTs of one collection whose address is not on
// record. It holds counts only.
type unknownCounts struct {
	GiftID  string `json:"gift_id"`
	Title   string `json:"title"`
	Fetched int    `json:"fetched"`
	Unknown int    `json:"unknown"`
	// Unreadable metadata does not give this collection's number and traits.
	Unreadable int `json:"unreadable"`
	// OnRecordNoAddress is a gift already stored without a chain address;
	// OnRecordOtherAddress is one stored with a different address.
	OnRecordNoAddress    int `json:"on_record_no_address"`
	OnRecordOtherAddress int `json:"on_record_other_address"`
	// NotOnRecord gifts split by whether all three trait names are stored.
	NotOnRecord     int `json:"not_on_record"`
	TraitsStored    int `json:"traits_stored"`
	MissingModel    int `json:"missing_model"`
	MissingSymbol   int `json:"missing_symbol"`
	MissingBackdrop int `json:"missing_backdrop"`
}

func (c *unknownCounts) add(record collectionRecord, raw json.RawMessage) {
	c.Unknown++
	gift, ok := chainGiftOf(record.prefix, raw)
	if !ok {
		c.Unreadable++
		return
	}
	if addressed, onRecord := record.nums[gift.Num]; onRecord {
		if addressed {
			c.OnRecordOtherAddress++
		} else {
			c.OnRecordNoAddress++
		}
		return
	}
	c.NotOnRecord++
	complete := true
	for _, needed := range []struct {
		trait   trait
		missing *int
	}{
		{trait{kindModel, gift.Model}, &c.MissingModel},
		{trait{kindPattern, gift.Pattern}, &c.MissingSymbol},
		{trait{kindBackdrop, gift.Backdrop}, &c.MissingBackdrop},
	} {
		if !record.traits[needed.trait] {
			*needed.missing++
			complete = false
		}
	}
	if complete {
		c.TraitsStored++
	}
}
