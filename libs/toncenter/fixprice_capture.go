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

const fixPriceV4R1Contract = "GetgemsNftFixpriceSaleV4R1"

// BoundFixPriceGetter retains numeric slots and the provider block only.
type BoundFixPriceGetter struct {
	Block CodeBlock           `json:"block"`
	State FixPriceGetterState `json:"state"`
}

type FixPriceCaptureSnapshot struct {
	Code   CodeBundle           `json:"code"`
	Getter *BoundFixPriceGetter `json:"getter"`
	Calls  []Call               `json:"calls"`
}

type FixPriceCaptureBundle struct {
	SchemaVersion uint16                  `json:"schema_version"`
	Dataset       string                  `json:"dataset"`
	Privacy       string                  `json:"privacy"`
	Snapshot      FixPriceCaptureSnapshot `json:"snapshot"`
	SnapshotHash  string                  `json:"snapshot_sha256"`
	Facts         AuctionCaptureFacts     `json:"facts"`
}

func fixPriceMatched(code CodeBundle) bool {
	account := code.Snapshot.AccountCode
	if account.Code == nil {
		return false
	}
	ref, err := GetgemsReferenceForCodeHash(account.Code.CodeHash)
	return err == nil && ref != nil && ref.Contract == fixPriceV4R1Contract
}

func fixPriceCaptureFacts(s FixPriceCaptureSnapshot) (AuctionCaptureFacts, error) {
	if s.Code.Validate() != nil || s.Calls == nil {
		return AuctionCaptureFacts{}, ErrInvalid
	}
	facts := AuctionCaptureFacts{Status: "unavailable", Reason: "fixprice_v4r1_not_matched", Outcome: "unavailable"}
	if !fixPriceMatched(s.Code) {
		if s.Getter != nil || len(s.Calls) != 0 {
			return AuctionCaptureFacts{}, ErrInvalid
		}
		return facts, nil
	}
	if s.Getter == nil || len(s.Calls) != 1 || !s.Getter.Block.matches(s.Code.Snapshot.Head) || s.Getter.State.Validate() != nil {
		return AuctionCaptureFacts{}, ErrInvalid
	}
	a, b := s.Code.Snapshot.AccountCode.Block.FileHash, s.Getter.Block.FileHash
	if a != nil && b != nil && *a != *b {
		return AuctionCaptureFacts{}, ErrInvalid
	}
	call := s.Calls[0]
	if call.Endpoint != getterEndpoint || call.ObservedAt.IsZero() || call.ObservedAt.Location() != time.UTC || call.ObservedAt.Before(s.Code.Snapshot.Calls[1].ObservedAt) || math.IsNaN(call.ElapsedMS) || math.IsInf(call.ElapsedMS, 0) || call.ElapsedMS < 0 || call.ElapsedMS > 30000 {
		return AuctionCaptureFacts{}, ErrInvalid
	}
	getter := fixPriceGetterFacts(s.Getter.State)
	facts.Status, facts.Reason, facts.Outcome = getter.Status, getter.Reason, getter.Outcome
	return facts, nil
}

func fixPriceCaptureHash(s FixPriceCaptureSnapshot) string {
	data, _ := json.Marshal(s)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func NewFixPriceCaptureBundle(s FixPriceCaptureSnapshot) (FixPriceCaptureBundle, error) {
	facts, err := fixPriceCaptureFacts(s)
	if err != nil {
		return FixPriceCaptureBundle{}, err
	}
	dataset := "synthetic-ton-fixprice-capture-v1"
	if s.Code.Dataset == "recorded-toncenter-code-v1" {
		dataset = "recorded-ton-fixprice-capture-v1"
	}
	b := FixPriceCaptureBundle{1, dataset, "block-bound-fixprice-numeric-facts-only-v1", s, fixPriceCaptureHash(s), facts}
	return b, b.Validate()
}

func (b FixPriceCaptureBundle) Validate() error {
	dataset := "synthetic-ton-fixprice-capture-v1"
	if b.Snapshot.Code.Dataset == "recorded-toncenter-code-v1" {
		dataset = "recorded-ton-fixprice-capture-v1"
	}
	facts, err := fixPriceCaptureFacts(b.Snapshot)
	if err != nil || b.SchemaVersion != 1 || b.Dataset != dataset || b.Privacy != "block-bound-fixprice-numeric-facts-only-v1" || b.SnapshotHash != fixPriceCaptureHash(b.Snapshot) || b.Facts != facts {
		return ErrInvalid
	}
	return nil
}

// DecodeBoundFixPriceGetter checks the returned block before selecting
// numeric slots. Neither block agreement nor catalog match is proof.
func DecodeBoundFixPriceGetter(data []byte, code CodeBundle) (BoundFixPriceGetter, error) {
	if code.Validate() != nil || !fixPriceMatched(code) {
		return BoundFixPriceGetter{}, ErrInvalid
	}
	var root struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	var result struct {
		Block json.RawMessage `json:"block_id"`
	}
	if selectFields(data, &root, "ok result") != nil || !root.OK || selectFields(root.Result, &result, "block_id") != nil {
		return BoundFixPriceGetter{}, ErrInvalid
	}
	block, err := decodeCodeBlock(result.Block, code.Snapshot.Head)
	if err != nil {
		return BoundFixPriceGetter{}, ErrInvalid
	}
	a := code.Snapshot.AccountCode.Block.FileHash
	if a != nil && block.FileHash != nil && *a != *block.FileHash {
		return BoundFixPriceGetter{}, ErrInvalid
	}
	sample, err := DecodeFixPriceGetter(data, code.Snapshot.AccountCode.Code.CodeHash)
	if err != nil {
		return BoundFixPriceGetter{}, ErrInvalid
	}
	return BoundFixPriceGetter{Block: block, State: sample.State}, nil
}

// CaptureFixPriceGetter performs two code reads, then at most one read-only
// getter at that exact height when the pinned V4R1 hash matches.
func (c *Client) CaptureFixPriceGetter(ctx context.Context, account string) (FixPriceCaptureBundle, error) {
	code, err := c.CaptureCode(ctx, account)
	if err != nil {
		return FixPriceCaptureBundle{}, err
	}
	snapshot := FixPriceCaptureSnapshot{Code: code, Calls: []Call{}}
	if !fixPriceMatched(code) {
		return NewFixPriceCaptureBundle(snapshot)
	}
	payload, _ := json.Marshal(struct {
		Address string      `json:"address"`
		Method  string      `json:"method"`
		Stack   [][2]string `json:"stack"`
		Seqno   uint32      `json:"seqno"`
	}{account, "get_fix_price_data_v4", [][2]string{}, code.Snapshot.Head.Seqno})
	data, call, err := c.request(ctx, http.MethodPost, getterEndpoint, getterEndpoint, bytes.NewReader(payload))
	if err != nil {
		return FixPriceCaptureBundle{}, err
	}
	getter, err := DecodeBoundFixPriceGetter(data, code)
	if ctx.Err() != nil {
		return FixPriceCaptureBundle{}, ctx.Err()
	}
	if err != nil {
		return FixPriceCaptureBundle{}, &APIError{Code: "FIXPRICE_GETTER_DECODE_UNAVAILABLE"}
	}
	snapshot.Getter, snapshot.Calls = &getter, append(snapshot.Calls, call)
	return NewFixPriceCaptureBundle(snapshot)
}

func (g *BoundFixPriceGetter) UnmarshalJSON(data []byte) error {
	type plain BoundFixPriceGetter
	var v plain
	if sources.DecodeObject(data, &v, []string{"block", "state"}, nil) != nil {
		return ErrInvalid
	}
	*g = BoundFixPriceGetter(v)
	return nil
}

func (s *FixPriceCaptureSnapshot) UnmarshalJSON(data []byte) error {
	type plain FixPriceCaptureSnapshot
	var v plain
	if sources.DecodeObject(data, &v, []string{"code", "getter", "calls"}, []string{"getter"}) != nil {
		return ErrInvalid
	}
	*s = FixPriceCaptureSnapshot(v)
	return nil
}

func (b *FixPriceCaptureBundle) UnmarshalJSON(data []byte) error {
	type plain FixPriceCaptureBundle
	var v plain
	if sources.DecodeObject(data, &v, []string{"schema_version", "dataset", "privacy", "snapshot", "snapshot_sha256", "facts"}, nil) != nil {
		return ErrInvalid
	}
	*b = FixPriceCaptureBundle(v)
	return b.Validate()
}
