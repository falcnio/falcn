package toncenter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/lochin-app/lochin/libs/ids"
	"github.com/lochin-app/lochin/libs/sources"
)

// GiftReference is exported only after Python replays the public Telegram bundle.
// Its hashes identify that input; they are not Telegram signatures or chain proofs.
type GiftReference struct {
	SchemaVersion         uint16    `json:"schema_version"`
	Dataset               string    `json:"dataset"`
	SourceBundleSHA256    string    `json:"source_bundle_sha256"`
	SourceRecordsSHA256   string    `json:"source_records_sha256"`
	SchemaSelectionSHA256 string    `json:"schema_selection_sha256"`
	ClientLayer           uint16    `json:"client_layer"`
	ObservedAt            time.Time `json:"observed_at"`
	GiftID                string    `json:"gift_id"`
	Title                 string    `json:"title"`
	Slug                  string    `json:"slug"`
	Num                   uint32    `json:"num"`
	NFTAddress            *string   `json:"nft_address"`
}

func (r GiftReference) Validate() error {
	slug, err := ids.ParseGiftSlug(r.Slug)
	identifier, idErr := strconv.ParseInt(r.GiftID, 10, 64)
	if r.SchemaVersion != 1 || r.Dataset != "recorded-telegram-gift-reference-v1" && r.Dataset != "synthetic-telegram-gift-reference-v1" ||
		!canonicalHash(r.SourceBundleSHA256) || !canonicalHash(r.SourceRecordsSHA256) || !canonicalHash(r.SchemaSelectionSHA256) ||
		r.ClientLayer == 0 || r.ObservedAt.IsZero() || r.ObservedAt.Location() != time.UTC || idErr != nil || identifier <= 0 || strconv.FormatInt(identifier, 10) != r.GiftID ||
		err != nil || slug.Num != r.Num || r.Num > 2147483647 || r.NFTAddress != nil && !canonicalAddress(*r.NFTAddress) ||
		!utf8.ValidString(r.Title) || strings.TrimSpace(r.Title) == "" || len(r.Title) > 256 {
		return ErrInvalid
	}
	for _, char := range r.Title {
		if unicode.IsControl(char) {
			return ErrInvalid
		}
	}
	return nil
}

// NFT indexes are uint256, not Telegram serial numbers or JavaScript numbers.
type NFTItem struct {
	Address           string  `json:"address"`
	Initialized       *bool   `json:"initialized"`
	Index             *string `json:"index"`
	CollectionAddress *string `json:"collection_address"`
	CodeHash          *string `json:"code_hash"`
	DataHash          *string `json:"data_hash"`
	LastTransactionLT *string `json:"last_transaction_lt"`
	NameMatches       *bool   `json:"name_matches"`
}

type NFTCollection struct {
	Address           string  `json:"address"`
	CodeHash          *string `json:"code_hash"`
	DataHash          *string `json:"data_hash"`
	NextItemIndex     *string `json:"next_item_index"`
	LastTransactionLT *string `json:"last_transaction_lt"`
}

type DiscoverySnapshot struct {
	Reference  GiftReference  `json:"reference"`
	Item       *NFTItem       `json:"item"`
	Collection *NFTCollection `json:"collection"`
}

type DiscoveryFacts struct {
	NFTBinding        string `json:"nft_binding"`
	CollectionBinding string `json:"collection_binding"`
	NameMatches       *bool  `json:"name_matches"`
	Reason            string `json:"reason"`
}

type DiscoveryBundle struct {
	SchemaVersion uint16            `json:"schema_version"`
	Dataset       string            `json:"dataset"`
	Privacy       string            `json:"privacy"`
	Calls         []Call            `json:"calls"`
	Snapshot      DiscoverySnapshot `json:"snapshot"`
	SnapshotHash  string            `json:"snapshot_sha256"`
	Facts         DiscoveryFacts    `json:"facts"`
}

func uintDecimal(value string, bits int) bool {
	if len(value) == 0 || len(value) > 78 {
		return false
	}
	integer, ok := new(big.Int).SetString(value, 10)
	return ok && integer.Sign() >= 0 && integer.BitLen() <= bits && integer.String() == value
}

func validOptionalHash(value *string) bool { return value == nil || canonicalHash(*value) }
func validOptionalDecimal(value *string, bits int) bool {
	return value == nil || uintDecimal(*value, bits)
}

func (i NFTItem) Validate() error {
	if !canonicalAddress(i.Address) || i.CollectionAddress != nil && !canonicalAddress(*i.CollectionAddress) ||
		!validOptionalHash(i.CodeHash) || !validOptionalHash(i.DataHash) || !validOptionalDecimal(i.Index, 256) || !validOptionalDecimal(i.LastTransactionLT, 64) {
		return ErrInvalid
	}
	return nil
}

func (c NFTCollection) Validate() error {
	if !canonicalAddress(c.Address) || !validOptionalHash(c.CodeHash) || !validOptionalHash(c.DataHash) ||
		c.NextItemIndex != nil && *c.NextItemIndex != "-1" && !uintDecimal(*c.NextItemIndex, 256) || !validOptionalDecimal(c.LastTransactionLT, 64) {
		return ErrInvalid
	}
	return nil
}

// DiscoverFacts reports indexed address relationships only. Independent parent
// verification with get_nft_address_by_index and proof validation remain open.
func DiscoverFacts(snapshot DiscoverySnapshot) (DiscoveryFacts, error) {
	facts := DiscoveryFacts{NFTBinding: "unavailable", CollectionBinding: "unavailable", Reason: "telegram_nft_unavailable"}
	if snapshot.Reference.Validate() != nil {
		return facts, ErrInvalid
	}
	ref, item, collection := snapshot.Reference, snapshot.Item, snapshot.Collection
	if ref.NFTAddress == nil {
		if item != nil || collection != nil {
			return facts, ErrInvalid
		}
		return facts, nil
	}
	facts.Reason = "provider_nft_unavailable"
	if item == nil {
		if collection != nil {
			return facts, ErrInvalid
		}
		return facts, nil
	}
	if item.Validate() != nil || item.Address != *ref.NFTAddress {
		return facts, ErrInvalid
	}
	facts.NameMatches = item.NameMatches
	facts.Reason = "nft_initialization_unavailable"
	if item.Initialized == nil || !*item.Initialized {
		if collection != nil {
			return facts, ErrInvalid
		}
		if item.Initialized != nil {
			facts.Reason = "nft_uninitialized"
		}
		return facts, nil
	}
	facts.NFTBinding = "provider_reported"
	facts.Reason = "parent_collection_unavailable"
	if item.CollectionAddress == nil {
		if collection != nil {
			return facts, ErrInvalid
		}
		return facts, nil
	}
	facts.Reason = "collection_lookup_unavailable"
	if collection == nil {
		return facts, nil
	}
	if collection.Validate() != nil || collection.Address != *item.CollectionAddress {
		return facts, ErrInvalid
	}
	facts.CollectionBinding, facts.Reason = "provider_reported", "provider_item_and_collection_binding"
	return facts, nil
}

func discoveryHash(snapshot DiscoverySnapshot) string {
	data, _ := json.Marshal(snapshot)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func NewDiscoveryBundle(snapshot DiscoverySnapshot, calls []Call, dataset string) (DiscoveryBundle, error) {
	facts, err := DiscoverFacts(snapshot)
	if err != nil {
		return DiscoveryBundle{}, err
	}
	if calls == nil {
		calls = []Call{}
	}
	bundle := DiscoveryBundle{1, dataset, "asset-binding-facts-only-v1", calls, snapshot, discoveryHash(snapshot), facts}
	return bundle, bundle.Validate()
}

func (b DiscoveryBundle) Validate() error {
	if b.SchemaVersion != 1 || b.Dataset != "recorded-toncenter-gift-discovery-v1" && b.Dataset != "synthetic-toncenter-gift-discovery-v1" ||
		b.Privacy != "asset-binding-facts-only-v1" || b.SnapshotHash != discoveryHash(b.Snapshot) || b.Calls == nil {
		return ErrInvalid
	}
	if (b.Dataset == "recorded-toncenter-gift-discovery-v1") != (b.Snapshot.Reference.Dataset == "recorded-telegram-gift-reference-v1") {
		return ErrInvalid
	}
	facts, err := DiscoverFacts(b.Snapshot)
	want, _ := json.Marshal(facts)
	got, _ := json.Marshal(b.Facts)
	if err != nil || string(want) != string(got) {
		return ErrInvalid
	}
	count := 0
	if b.Snapshot.Reference.NFTAddress != nil {
		count = 1
		item := b.Snapshot.Item
		if item != nil && item.Initialized != nil && *item.Initialized && item.CollectionAddress != nil {
			count = 2
		}
	}
	if len(b.Calls) != count {
		return ErrInvalid
	}
	endpoints := []string{"/api/v3/nft/items", "/api/v3/nft/collections"}
	for index, call := range b.Calls {
		if call.Endpoint != endpoints[index] || call.ObservedAt.IsZero() || call.ObservedAt.Location() != time.UTC ||
			math.IsNaN(call.ElapsedMS) || math.IsInf(call.ElapsedMS, 0) || call.ElapsedMS < 0 || call.ElapsedMS > 30000 ||
			call.ObservedAt.Before(b.Snapshot.Reference.ObservedAt) || index > 0 && call.ObservedAt.Before(b.Calls[index-1].ObservedAt) {
			return ErrInvalid
		}
	}
	return nil
}

func (r *GiftReference) UnmarshalJSON(data []byte) error {
	type plain GiftReference
	var value plain
	if strict(data, &value, "schema_version dataset source_bundle_sha256 source_records_sha256 schema_selection_sha256 client_layer observed_at gift_id title slug num nft_address", "nft_address") != nil {
		return ErrInvalid
	}
	*r = GiftReference(value)
	return r.Validate()
}
func (i *NFTItem) UnmarshalJSON(data []byte) error {
	type plain NFTItem
	var value plain
	if strict(data, &value, "address initialized index collection_address code_hash data_hash last_transaction_lt name_matches", "initialized index collection_address code_hash data_hash last_transaction_lt name_matches") != nil {
		return ErrInvalid
	}
	*i = NFTItem(value)
	return i.Validate()
}
func (c *NFTCollection) UnmarshalJSON(data []byte) error {
	type plain NFTCollection
	var value plain
	if strict(data, &value, "address code_hash data_hash next_item_index last_transaction_lt", "code_hash data_hash next_item_index last_transaction_lt") != nil {
		return ErrInvalid
	}
	*c = NFTCollection(value)
	return c.Validate()
}
func (s *DiscoverySnapshot) UnmarshalJSON(data []byte) error {
	type plain DiscoverySnapshot
	var value plain
	if strict(data, &value, "reference item collection", "item collection") != nil {
		return ErrInvalid
	}
	*s = DiscoverySnapshot(value)
	_, err := DiscoverFacts(*s)
	return err
}
func (f *DiscoveryFacts) UnmarshalJSON(data []byte) error {
	type plain DiscoveryFacts
	var value plain
	if sources.DecodeObject(data, &value, []string{"nft_binding", "collection_binding", "name_matches", "reason"}, []string{"name_matches"}) != nil {
		return ErrInvalid
	}
	*f = DiscoveryFacts(value)
	return nil // The containing bundle recomputes and compares every derived fact.
}
func (b *DiscoveryBundle) UnmarshalJSON(data []byte) error {
	type plain DiscoveryBundle
	var value plain
	if strict(data, &value, "schema_version dataset privacy calls snapshot snapshot_sha256 facts", "") != nil {
		return ErrInvalid
	}
	*b = DiscoveryBundle(value)
	return b.Validate()
}
