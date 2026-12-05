package toncenter

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
)

// DecodeBoundAuctionGetter checks the returned block before selecting numeric
// slots. Neither a provider block assertion nor a catalog match is a proof.
func DecodeBoundAuctionGetter(data []byte, code CodeBundle) (BoundAuctionGetter, error) {
	if code.Validate() != nil || code.Facts.Status != "catalog_matched" {
		return BoundAuctionGetter{}, ErrInvalid
	}
	var root struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	var result struct {
		Block json.RawMessage `json:"block_id"`
	}
	if selectFields(data, &root, "ok result") != nil || !root.OK || selectFields(root.Result, &result, "block_id") != nil {
		return BoundAuctionGetter{}, ErrInvalid
	}
	block, err := decodeCodeBlock(result.Block, code.Snapshot.Head)
	if err != nil {
		return BoundAuctionGetter{}, ErrInvalid
	}
	a := code.Snapshot.AccountCode.Block.FileHash
	if a != nil && block.FileHash != nil && *a != *block.FileHash {
		return BoundAuctionGetter{}, ErrInvalid
	}
	sample, err := DecodeAuctionGetter(data, code.Snapshot.AccountCode.Code.CodeHash)
	if err != nil {
		return BoundAuctionGetter{}, ErrInvalid
	}
	return BoundAuctionGetter{Block: block, State: sample.State}, nil
}

// CaptureAuctionGetter performs two code reads, then at most one read-only getter
// at that exact height. Missing/unknown code skips the getter; no retry/fallback.
func (c *Client) CaptureAuctionGetter(ctx context.Context, account string) (AuctionCaptureBundle, error) {
	code, err := c.CaptureCode(ctx, account)
	if err != nil {
		return AuctionCaptureBundle{}, err
	}
	snapshot := AuctionCaptureSnapshot{Code: code, Calls: []Call{}}
	if code.Facts.Status != "catalog_matched" {
		return NewAuctionCaptureBundle(snapshot)
	}
	payload, _ := json.Marshal(struct {
		Address string      `json:"address"`
		Method  string      `json:"method"`
		Stack   [][2]string `json:"stack"`
		Seqno   uint32      `json:"seqno"`
	}{account, code.Snapshot.AccountCode.Reference.Method, [][2]string{}, code.Snapshot.Head.Seqno})
	data, call, err := c.request(ctx, http.MethodPost, getterEndpoint, getterEndpoint, bytes.NewReader(payload))
	if err != nil {
		return AuctionCaptureBundle{}, err
	}
	getter, err := DecodeBoundAuctionGetter(data, code)
	if ctx.Err() != nil {
		return AuctionCaptureBundle{}, ctx.Err()
	}
	if err != nil {
		return AuctionCaptureBundle{}, &APIError{Code: "AUCTION_GETTER_DECODE_UNAVAILABLE"}
	}
	snapshot.Getter, snapshot.Calls = &getter, append(snapshot.Calls, call)
	return NewAuctionCaptureBundle(snapshot)
}
