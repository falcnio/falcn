package toncenter

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
)

// DecodeIndexedAuction selects one requested Getgems auction's public contract
// facts. last_member and all other bidder/owner/beneficiary identities, metadata,
// fee recipients and nested NFT content are discarded before serialization.
func DecodeIndexedAuction(data []byte, expected AuctionBinding) (*IndexedAuction, error) {
	var root struct {
		Rows []json.RawMessage `json:"nft_sales"`
	}
	if expected.Validate() != nil || selectFields(data, &root, "nft_sales") != nil || root.Rows == nil || len(root.Rows) > 1 {
		return nil, ErrInvalid
	}
	if len(root.Rows) == 0 {
		return nil, nil
	}
	var row struct {
		Address   string          `json:"address"`
		NFT       string          `json:"nft_address"`
		Kind      string          `json:"type"`
		CodeHash  *string         `json:"code_hash"`
		DataHash  *string         `json:"data_hash"`
		CreatedAt *uint32         `json:"created_at"`
		LT        *string         `json:"last_transaction_lt"`
		Details   json.RawMessage `json:"details"`
	}
	if selectFields(root.Rows[0], &row, "address nft_address type code_hash data_hash created_at last_transaction_lt details") != nil || row.Kind != "getgems_auction" {
		return nil, ErrInvalid
	}
	contract, err := address(row.Address)
	if err != nil || contract != expected.ContractAddress {
		return nil, ErrInvalid
	}
	nft, err := address(row.NFT)
	if err != nil || nft != expected.NFTAddress {
		return nil, ErrInvalid
	}
	a := &IndexedAuction{Binding: expected, ProviderKind: row.Kind, CreatedAtUnix: row.CreatedAt, LastTransactionLT: row.LT}
	a.CodeHash, err = normalizedOptionalHash(row.CodeHash)
	if err != nil {
		return nil, ErrInvalid
	}
	a.DataHash, err = normalizedOptionalHash(row.DataHash)
	if err != nil {
		return nil, ErrInvalid
	}
	if len(row.Details) > 0 && !bytes.Equal(bytes.TrimSpace(row.Details), []byte("null")) {
		var details struct {
			EndFlag    *bool   `json:"end_flag"`
			EndTime    *uint32 `json:"end_time"`
			LastBid    *string `json:"last_bid"`
			MinBid     *string `json:"min_bid"`
			MaxBid     *string `json:"max_bid"`
			LastBidAt  *uint32 `json:"last_bid_at"`
			IsCanceled *bool   `json:"is_canceled"`
		}
		if selectFields(row.Details, &details, "end_flag end_time last_bid min_bid max_bid last_bid_at is_canceled") != nil {
			return nil, ErrInvalid
		}
		a.EndFlag, a.EndTimeUnix, a.LastBid, a.MinBid, a.MaxBid, a.LastBidAtUnix, a.IsCanceled = details.EndFlag, details.EndTime, details.LastBid, details.MinBid, details.MaxBid, details.LastBidAt, details.IsCanceled
	}
	return a, a.Validate()
}

// CaptureAuction performs one contract-address lookup. It neither fetches
// bidder/metadata URLs nor publishes events, places bids, retries or polls.
func (c *Client) CaptureAuction(ctx context.Context, expected AuctionBinding) (AuctionBundle, error) {
	if expected.Validate() != nil {
		return AuctionBundle{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return AuctionBundle{}, err
	}
	data, call, err := c.get(ctx, saleEndpoint, url.Values{"address": {expected.ContractAddress}})
	if err != nil {
		return AuctionBundle{}, err
	}
	auction, err := DecodeIndexedAuction(data, expected)
	if ctx.Err() != nil {
		return AuctionBundle{}, ctx.Err()
	}
	if err != nil {
		return AuctionBundle{}, &APIError{Code: "AUCTION_DECODE_UNAVAILABLE"}
	}
	return NewAuctionBundle(AuctionSnapshot{expected, auction}, call, "recorded-toncenter-auction-v1")
}
