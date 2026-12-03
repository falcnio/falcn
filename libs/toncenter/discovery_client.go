package toncenter

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
	"strconv"
)

func normalizedOptionalHash(value *string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	normalized, err := normalizeHash(*value)
	if err != nil {
		return nil, err
	}
	return &normalized, nil
}

// DecodeNFTItem selects only typed public asset fields. The content name is
// compared in memory and discarded; owners, URLs and enriched metadata stay out.
func DecodeNFTItem(data []byte, ref GiftReference) (*NFTItem, error) {
	var root struct {
		Rows []json.RawMessage `json:"nft_items"`
	}
	if ref.Validate() != nil || ref.NFTAddress == nil || selectFields(data, &root, "nft_items") != nil || root.Rows == nil || len(root.Rows) > 1 {
		return nil, ErrInvalid
	}
	if len(root.Rows) == 0 {
		return nil, nil
	}
	var row struct {
		Address           string          `json:"address"`
		Init              *bool           `json:"init"`
		Index             *string         `json:"index"`
		CollectionAddress *string         `json:"collection_address"`
		CodeHash          *string         `json:"code_hash"`
		DataHash          *string         `json:"data_hash"`
		LastLT            *string         `json:"last_transaction_lt"`
		Content           json.RawMessage `json:"content"`
		Collection        json.RawMessage `json:"collection"`
	}
	if selectFields(root.Rows[0], &row, "address init index collection_address code_hash data_hash last_transaction_lt content collection") != nil {
		return nil, ErrInvalid
	}
	nft, err := address(row.Address)
	if err != nil || nft != *ref.NFTAddress {
		return nil, ErrInvalid
	}
	item := &NFTItem{Address: nft, Initialized: row.Init, Index: row.Index, LastTransactionLT: row.LastLT}
	if row.CollectionAddress != nil {
		collection, err := address(*row.CollectionAddress)
		if err != nil {
			return nil, ErrInvalid
		}
		item.CollectionAddress = &collection
	}
	if len(row.Collection) > 0 && !bytes.Equal(bytes.TrimSpace(row.Collection), []byte("null")) {
		var nested struct {
			Address string `json:"address"`
		}
		if selectFields(row.Collection, &nested, "address") != nil {
			return nil, ErrInvalid
		}
		collection, err := address(nested.Address)
		if err != nil || item.CollectionAddress == nil || collection != *item.CollectionAddress {
			return nil, ErrInvalid
		}
	}
	item.CodeHash, err = normalizedOptionalHash(row.CodeHash)
	if err != nil {
		return nil, ErrInvalid
	}
	item.DataHash, err = normalizedOptionalHash(row.DataHash)
	if err != nil {
		return nil, ErrInvalid
	}
	if len(row.Content) > 0 && !bytes.Equal(bytes.TrimSpace(row.Content), []byte("null")) {
		var content struct {
			Name *string `json:"name"`
		}
		if selectFields(row.Content, &content, "name") != nil {
			return nil, ErrInvalid
		}
		if content.Name != nil {
			matches := *content.Name == ref.Title+" #"+strconv.FormatUint(uint64(ref.Num), 10)
			item.NameMatches = &matches
		}
	}
	return item, item.Validate()
}

func DecodeNFTCollection(data []byte, expectedAddress string) (*NFTCollection, error) {
	var root struct {
		Rows []json.RawMessage `json:"nft_collections"`
	}
	if !canonicalAddress(expectedAddress) || selectFields(data, &root, "nft_collections") != nil || root.Rows == nil || len(root.Rows) > 1 {
		return nil, ErrInvalid
	}
	if len(root.Rows) == 0 {
		return nil, nil
	}
	var row struct {
		Address       string  `json:"address"`
		CodeHash      *string `json:"code_hash"`
		DataHash      *string `json:"data_hash"`
		NextItemIndex *string `json:"next_item_index"`
		LastLT        *string `json:"last_transaction_lt"`
	}
	if selectFields(root.Rows[0], &row, "address code_hash data_hash next_item_index last_transaction_lt") != nil {
		return nil, ErrInvalid
	}
	parent, err := address(row.Address)
	if err != nil || parent != expectedAddress {
		return nil, ErrInvalid
	}
	collection := &NFTCollection{Address: parent, NextItemIndex: row.NextItemIndex, LastTransactionLT: row.LastLT}
	collection.CodeHash, err = normalizedOptionalHash(row.CodeHash)
	if err != nil {
		return nil, ErrInvalid
	}
	collection.DataHash, err = normalizedOptionalHash(row.DataHash)
	if err != nil {
		return nil, ErrInvalid
	}
	return collection, collection.Validate()
}

// DiscoverGift performs at most two fixed-provider reads. It does not fetch
// content URIs, run contracts, publish events or establish chain inclusion.
func (c *Client) DiscoverGift(ctx context.Context, ref GiftReference) (DiscoveryBundle, error) {
	if err := ctx.Err(); err != nil {
		return DiscoveryBundle{}, err
	}
	if ref.Validate() != nil {
		return DiscoveryBundle{}, ErrInvalid
	}
	snapshot := DiscoverySnapshot{Reference: ref}
	calls := []Call{}
	dataset := "recorded-toncenter-gift-discovery-v1"
	if ref.Dataset == "synthetic-telegram-gift-reference-v1" {
		dataset = "synthetic-toncenter-gift-discovery-v1"
	}
	if ref.NFTAddress == nil {
		return NewDiscoveryBundle(snapshot, calls, dataset)
	}
	data, call, err := c.get(ctx, "/api/v3/nft/items", url.Values{"address": {*ref.NFTAddress}, "limit": {"1"}, "offset": {"0"}})
	if err != nil {
		return DiscoveryBundle{}, err
	}
	calls = append(calls, call)
	snapshot.Item, err = DecodeNFTItem(data, ref)
	if err != nil {
		return DiscoveryBundle{}, &APIError{Code: "NFT_ITEM_DECODE_UNAVAILABLE"}
	}
	item := snapshot.Item
	if item != nil && item.Initialized != nil && *item.Initialized && item.CollectionAddress != nil {
		data, call, err = c.get(ctx, "/api/v3/nft/collections", url.Values{"collection_address": {*item.CollectionAddress}, "limit": {"1"}, "offset": {"0"}})
		if err != nil {
			return DiscoveryBundle{}, err
		}
		calls = append(calls, call)
		snapshot.Collection, err = DecodeNFTCollection(data, *item.CollectionAddress)
		if err != nil {
			return DiscoveryBundle{}, &APIError{Code: "NFT_COLLECTION_DECODE_UNAVAILABLE"}
		}
	}
	return NewDiscoveryBundle(snapshot, calls, dataset)
}
