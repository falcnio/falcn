package toncenter

import (
	"bytes"
	"context"
	"encoding/json"
	"net/url"
)

// DecodeIndexedSale selects only the requested fixed-price contract's asset
// facts. Unsupported sale/auction families fail closed. Owners, fee recipients,
// bidders, NFT contents, address books and metadata are never projected.
func DecodeIndexedSale(data []byte, expected SaleBinding) (*IndexedSale, error) {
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
	if selectFields(root.Rows[0], &row, "address nft_address type code_hash data_hash created_at last_transaction_lt details") != nil || row.Kind != "getgems_sale" {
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
	value := &IndexedSale{Binding: expected, ProviderKind: row.Kind, CreatedAtUnix: row.CreatedAt, LastTransactionLT: row.LT}
	value.CodeHash, err = normalizedOptionalHash(row.CodeHash)
	if err != nil {
		return nil, ErrInvalid
	}
	value.DataHash, err = normalizedOptionalHash(row.DataHash)
	if err != nil {
		return nil, ErrInvalid
	}
	if len(row.Details) > 0 && !bytes.Equal(bytes.TrimSpace(row.Details), []byte("null")) {
		var details struct {
			IsComplete *bool   `json:"is_complete"`
			FullPrice  *string `json:"full_price"`
		}
		if selectFields(row.Details, &details, "is_complete full_price") != nil {
			return nil, ErrInvalid
		}
		value.IsComplete, value.FullPrice = details.IsComplete, details.FullPrice
	}
	return value, value.Validate()
}

// CaptureSale performs exactly one fixed-provider read, bound to one contract
// and NFT. It publishes no event and performs no implicit discovery/retry.
func (c *Client) CaptureSale(ctx context.Context, expected SaleBinding) (SaleBundle, error) {
	if expected.Validate() != nil {
		return SaleBundle{}, ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return SaleBundle{}, err
	}
	data, call, err := c.get(ctx, saleEndpoint, url.Values{"address": {expected.ContractAddress}})
	if err != nil {
		return SaleBundle{}, err
	}
	sale, err := DecodeIndexedSale(data, expected)
	if ctx.Err() != nil {
		return SaleBundle{}, ctx.Err()
	}
	if err != nil {
		return SaleBundle{}, &APIError{Code: "SALE_DECODE_UNAVAILABLE"}
	}
	return NewSaleBundle(SaleSnapshot{expected, sale}, call, "recorded-toncenter-sale-v1")
}
