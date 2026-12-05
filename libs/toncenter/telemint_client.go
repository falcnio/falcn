package toncenter

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
)

// DecodeIndexedTelemint accepts the requested NFT as both auction contract and
// asset. Public token names must match independent name/type context. Bidder,
// beneficiary, royalty and owner identities are never projected.
func DecodeIndexedTelemint(data []byte, expected TelemintBinding) (*IndexedTelemint, error) {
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
	if selectFields(root.Rows[0], &row, "address nft_address type code_hash data_hash created_at last_transaction_lt details") != nil || row.Kind != "telemint" {
		return nil, ErrInvalid
	}
	contract, err := address(row.Address)
	if err != nil || contract != expected.NFTAddress {
		return nil, ErrInvalid
	}
	nft, err := address(row.NFT)
	if err != nil || nft != expected.NFTAddress {
		return nil, ErrInvalid
	}
	t := &IndexedTelemint{Binding: expected, ProviderKind: row.Kind, CreatedAtUnix: row.CreatedAt, LastTransactionLT: row.LT}
	t.CodeHash, err = normalizedOptionalHash(row.CodeHash)
	if err != nil {
		return nil, ErrInvalid
	}
	t.DataHash, err = normalizedOptionalHash(row.DataHash)
	if err != nil {
		return nil, ErrInvalid
	}
	if len(row.Details) > 0 && !bytes.Equal(bytes.TrimSpace(row.Details), []byte("null")) {
		var details struct {
			TokenName     *string `json:"token_name"`
			Bid           *string `json:"bid"`
			MinBid        *string `json:"min_bid"`
			MaxBid        *string `json:"max_bid"`
			InitialMinBid *string `json:"initial_min_bid"`
			BidTS         *string `json:"bid_ts"`
			EndTime       *uint32 `json:"end_time"`
		}
		if selectFields(row.Details, &details, "token_name bid min_bid max_bid initial_min_bid bid_ts end_time") != nil {
			return nil, ErrInvalid
		}
		if details.TokenName != nil {
			name, err := telemintName(expected.AssetType, *details.TokenName)
			if err != nil || name != expected.Value {
				return nil, ErrInvalid
			}
			t.TokenName = &name
		}
		t.Bid, t.MinBid, t.MaxBid, t.InitialMinBid, t.BidTS, t.EndTimeUnix = details.Bid, details.MinBid, details.MaxBid, details.InitialMinBid, details.BidTS, details.EndTime
	}
	return t, t.Validate()
}

// CaptureTelemint performs one indexed source read. No assignment/owner lookup,
// retries, metadata fetches, bids or canonical event writes are performed.
func (c *Client) CaptureTelemint(ctx context.Context, expected TelemintBinding) (TelemintBundle, error) {
	if expected.Validate() != nil {
		return TelemintBundle{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return TelemintBundle{}, err
	}
	data, call, err := c.get(ctx, saleEndpoint, url.Values{"address": {expected.NFTAddress}})
	if err != nil {
		return TelemintBundle{}, err
	}
	t, err := DecodeIndexedTelemint(data, expected)
	if ctx.Err() != nil {
		return TelemintBundle{}, ctx.Err()
	}
	if err != nil {
		return TelemintBundle{}, &APIError{Code: "TELEMINT_DECODE_UNAVAILABLE"}
	}
	return NewTelemintBundle(TelemintSnapshot{expected, t}, call, "recorded-toncenter-telemint-v1")
}
