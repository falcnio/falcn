package toncenter

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

// BoundGetgemsAuctionGetter retains numeric slots and the provider block only.
type BoundGetgemsAuctionGetter struct {
	Block CodeBlock                 `json:"block"`
	State GetgemsAuctionGetterState `json:"state"`
}

type GetgemsAuctionCaptureSnapshot struct {
	Code   CodeBundle                 `json:"code"`
	Getter *BoundGetgemsAuctionGetter `json:"getter"`
	Calls  []Call                     `json:"calls"`
}

type GetgemsAuctionCaptureBundle struct {
	SchemaVersion uint16                        `json:"schema_version"`
	Dataset       string                        `json:"dataset"`
	Privacy       string                        `json:"privacy"`
	Snapshot      GetgemsAuctionCaptureSnapshot `json:"snapshot"`
	SnapshotHash  string                        `json:"snapshot_sha256"`
	Facts         AuctionCaptureFacts           `json:"facts"`
}

func getgemsAuctionMethod(contract string) (string, bool) {
	switch contract {
	case GetgemsAuctionV3R3Contract:
		return "get_auction_data", true
	case GetgemsAuctionV4R1Contract:
		return "get_auction_data_v4", true
	}
	return "", false
}

func getgemsAuctionMatched(code CodeBundle) bool {
	account := code.Snapshot.AccountCode
	if account.Code == nil {
		return false
	}
	ref, err := GetgemsReferenceForCodeHash(account.Code.CodeHash)
	if err != nil || ref == nil {
		return false
	}
	_, ok := getgemsAuctionMethod(ref.Contract)
	return ok
}

func getgemsAuctionCaptureFacts(s GetgemsAuctionCaptureSnapshot) (AuctionCaptureFacts, error) {
	if s.Code.Validate() != nil || s.Calls == nil {
		return AuctionCaptureFacts{}, ErrInvalid
	}
	facts := AuctionCaptureFacts{Status: "unavailable", Reason: "getgems_auction_not_matched", Outcome: "unavailable"}
	if !getgemsAuctionMatched(s.Code) {
		if s.Getter != nil || len(s.Calls) != 0 {
			return AuctionCaptureFacts{}, ErrInvalid
		}
		return facts, nil
	}
	if s.Getter == nil || len(s.Calls) != 1 || !s.Getter.Block.matches(s.Code.Snapshot.Head) {
		return AuctionCaptureFacts{}, ErrInvalid
	}
	ref, err := GetgemsReferenceForCodeHash(s.Code.Snapshot.AccountCode.Code.CodeHash)
	if err != nil || ref == nil || s.Getter.State.ValidateFor(ref.Contract) != nil {
		return AuctionCaptureFacts{}, ErrInvalid
	}
	a, b := s.Code.Snapshot.AccountCode.Block.FileHash, s.Getter.Block.FileHash
	if a != nil && b != nil && *a != *b {
		return AuctionCaptureFacts{}, ErrInvalid
	}
	call := s.Calls[0]
	if call.Endpoint != getterEndpoint || call.ObservedAt.IsZero() || call.ObservedAt.Location() != time.UTC ||
		call.ObservedAt.Before(s.Code.Snapshot.Calls[1].ObservedAt) ||
		math.IsNaN(call.ElapsedMS) || math.IsInf(call.ElapsedMS, 0) || call.ElapsedMS < 0 || call.ElapsedMS > 30000 {
		return AuctionCaptureFacts{}, ErrInvalid
	}
	getter := getgemsAuctionFacts(s.Getter.State)
	facts.Status, facts.Reason, facts.Outcome = getter.Status, getter.Reason, getter.Outcome
	return facts, nil
}

func getgemsAuctionCaptureHash(s GetgemsAuctionCaptureSnapshot) string {
	data, _ := json.Marshal(s)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func NewGetgemsAuctionCaptureBundle(s GetgemsAuctionCaptureSnapshot) (GetgemsAuctionCaptureBundle, error) {
	facts, err := getgemsAuctionCaptureFacts(s)
	if err != nil {
		return GetgemsAuctionCaptureBundle{}, err
	}
	dataset := "synthetic-ton-getgems-auction-capture-v1"
	if s.Code.Dataset == "recorded-toncenter-code-v1" {
		dataset = "recorded-ton-getgems-auction-capture-v1"
	}
	b := GetgemsAuctionCaptureBundle{1, dataset, "block-bound-getgems-auction-numeric-facts-only-v1", s, getgemsAuctionCaptureHash(s), facts}
	return b, b.Validate()
}

func (b GetgemsAuctionCaptureBundle) Validate() error {
	dataset := "synthetic-ton-getgems-auction-capture-v1"
	if b.Snapshot.Code.Dataset == "recorded-toncenter-code-v1" {
		dataset = "recorded-ton-getgems-auction-capture-v1"
	}
	facts, err := getgemsAuctionCaptureFacts(b.Snapshot)
	if err != nil || b.SchemaVersion != 1 || b.Dataset != dataset ||
		b.Privacy != "block-bound-getgems-auction-numeric-facts-only-v1" ||
		b.SnapshotHash != getgemsAuctionCaptureHash(b.Snapshot) || b.Facts != facts {
		return ErrInvalid
	}
	return nil
}

// DecodeBoundGetgemsAuctionGetter checks the returned block before
// selecting numeric slots. Neither block agreement nor catalog match is proof.
func DecodeBoundGetgemsAuctionGetter(data []byte, code CodeBundle) (BoundGetgemsAuctionGetter, error) {
	if code.Validate() != nil || !getgemsAuctionMatched(code) {
		return BoundGetgemsAuctionGetter{}, ErrInvalid
	}
	var root struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	var result struct {
		Block json.RawMessage `json:"block_id"`
	}
	if selectFields(data, &root, "ok result") != nil || !root.OK ||
		selectFields(root.Result, &result, "block_id") != nil {
		return BoundGetgemsAuctionGetter{}, ErrInvalid
	}
	block, err := decodeCodeBlock(result.Block, code.Snapshot.Head)
	if err != nil {
		return BoundGetgemsAuctionGetter{}, ErrInvalid
	}
	a := code.Snapshot.AccountCode.Block.FileHash
	if a != nil && block.FileHash != nil && *a != *block.FileHash {
		return BoundGetgemsAuctionGetter{}, ErrInvalid
	}
	sample, err := DecodeGetgemsAuctionGetter(data, code.Snapshot.AccountCode.Code.CodeHash)
	if err != nil {
		return BoundGetgemsAuctionGetter{}, ErrInvalid
	}
	return BoundGetgemsAuctionGetter{Block: block, State: sample.State}, nil
}

// CaptureGetgemsAuctionGetter performs two code reads, then at most one
// read-only getter at that exact height when a pinned Getgems auction
// V3R3/V4R1 hash matches. Method follows the matched contract's
// pinned layout (get_auction_data / get_auction_data_v4).
func (c *Client) CaptureGetgemsAuctionGetter(ctx context.Context, account string) (GetgemsAuctionCaptureBundle, error) {
	code, err := c.CaptureCode(ctx, account)
	if err != nil {
		return GetgemsAuctionCaptureBundle{}, err
	}
	snapshot := GetgemsAuctionCaptureSnapshot{Code: code, Calls: []Call{}}
	if !getgemsAuctionMatched(code) {
		return NewGetgemsAuctionCaptureBundle(snapshot)
	}
	ref, err := GetgemsReferenceForCodeHash(code.Snapshot.AccountCode.Code.CodeHash)
	if err != nil || ref == nil {
		return GetgemsAuctionCaptureBundle{}, ErrInvalid
	}
	method, _ := getgemsAuctionMethod(ref.Contract)
	payload, _ := json.Marshal(struct {
		Address string      `json:"address"`
		Method  string      `json:"method"`
		Stack   [][2]string `json:"stack"`
		Seqno   uint32      `json:"seqno"`
	}{account, method, [][2]string{}, code.Snapshot.Head.Seqno})
	data, call, err := c.request(ctx, http.MethodPost, getterEndpoint, getterEndpoint, bytes.NewReader(payload))
	if err != nil {
		return GetgemsAuctionCaptureBundle{}, err
	}
	getter, err := DecodeBoundGetgemsAuctionGetter(data, code)
	if ctx.Err() != nil {
		return GetgemsAuctionCaptureBundle{}, ctx.Err()
	}
	if err != nil {
		return GetgemsAuctionCaptureBundle{}, &APIError{Code: "GETGEMS_AUCTION_GETTER_DECODE_UNAVAILABLE"}
	}
	snapshot.Getter, snapshot.Calls = &getter, append(snapshot.Calls, call)
	return NewGetgemsAuctionCaptureBundle(snapshot)
}

func (g *BoundGetgemsAuctionGetter) UnmarshalJSON(data []byte) error {
	type plain BoundGetgemsAuctionGetter
	var v plain
	if sources.DecodeObject(data, &v, []string{"block", "state"}, nil) != nil {
		return ErrInvalid
	}
	*g = BoundGetgemsAuctionGetter(v)
	return nil
}

func (s *GetgemsAuctionCaptureSnapshot) UnmarshalJSON(data []byte) error {
	type plain GetgemsAuctionCaptureSnapshot
	var v plain
	if sources.DecodeObject(data, &v, []string{"code", "getter", "calls"}, []string{"getter"}) != nil {
		return ErrInvalid
	}
	*s = GetgemsAuctionCaptureSnapshot(v)
	return nil
}

func (b *GetgemsAuctionCaptureBundle) UnmarshalJSON(data []byte) error {
	type plain GetgemsAuctionCaptureBundle
	var v plain
	if sources.DecodeObject(data, &v, []string{"schema_version", "dataset", "privacy", "snapshot", "snapshot_sha256", "facts"}, nil) != nil {
		return ErrInvalid
	}
	*b = GetgemsAuctionCaptureBundle(v)
	return b.Validate()
}
