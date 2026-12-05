package toncenter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

// BoundAuctionGetter retains numeric slots and the provider's returned block,
// never bidder cells, raw stack, storage or transaction identity.
type BoundAuctionGetter struct {
	Block CodeBlock          `json:"block"`
	State AuctionGetterState `json:"state"`
}

type AuctionCaptureSnapshot struct {
	Code   CodeBundle          `json:"code"`
	Getter *BoundAuctionGetter `json:"getter"`
	Calls  []Call              `json:"calls"` // Additional getter call only.
}

type AuctionCaptureFacts struct {
	Status             string `json:"status"`
	Reason             string `json:"reason"`
	DeploymentVerified bool   `json:"deployment_verified"`
	Outcome            string `json:"outcome"`
}

type AuctionCaptureBundle struct {
	SchemaVersion uint16                 `json:"schema_version"`
	Dataset       string                 `json:"dataset"`
	Privacy       string                 `json:"privacy"`
	Snapshot      AuctionCaptureSnapshot `json:"snapshot"`
	SnapshotHash  string                 `json:"snapshot_sha256"`
	Facts         AuctionCaptureFacts    `json:"facts"`
}

func auctionCaptureFacts(s AuctionCaptureSnapshot) (AuctionCaptureFacts, error) {
	if s.Code.Validate() != nil || s.Calls == nil {
		return AuctionCaptureFacts{}, ErrInvalid
	}
	facts := AuctionCaptureFacts{Status: "unavailable", Reason: s.Code.Facts.Reason, Outcome: "unavailable"}
	if s.Code.Facts.Status != "catalog_matched" {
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
	getter := auctionGetterFacts(s.Getter.State)
	facts.Status, facts.Reason = getter.Status, getter.Reason
	return facts, nil
}

func auctionCaptureHash(s AuctionCaptureSnapshot) string {
	data, _ := json.Marshal(s)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func NewAuctionCaptureBundle(s AuctionCaptureSnapshot) (AuctionCaptureBundle, error) {
	facts, err := auctionCaptureFacts(s)
	if err != nil {
		return AuctionCaptureBundle{}, err
	}
	dataset := "synthetic-ton-auction-capture-v1"
	if s.Code.Dataset == "recorded-toncenter-code-v1" {
		dataset = "recorded-ton-auction-capture-v1"
	}
	b := AuctionCaptureBundle{1, dataset, "block-bound-auction-numeric-facts-only-v1", s, auctionCaptureHash(s), facts}
	return b, b.Validate()
}

func (b AuctionCaptureBundle) Validate() error {
	dataset := "synthetic-ton-auction-capture-v1"
	if b.Snapshot.Code.Dataset == "recorded-toncenter-code-v1" {
		dataset = "recorded-ton-auction-capture-v1"
	}
	facts, err := auctionCaptureFacts(b.Snapshot)
	if err != nil || b.SchemaVersion != 1 || b.Dataset != dataset || b.Privacy != "block-bound-auction-numeric-facts-only-v1" || b.SnapshotHash != auctionCaptureHash(b.Snapshot) || b.Facts != facts {
		return ErrInvalid
	}
	return nil
}

func (g *BoundAuctionGetter) UnmarshalJSON(data []byte) error {
	type plain BoundAuctionGetter
	var v plain
	if sources.DecodeObject(data, &v, []string{"block", "state"}, nil) != nil {
		return ErrInvalid
	}
	*g = BoundAuctionGetter(v)
	return nil
}

func (s *AuctionCaptureSnapshot) UnmarshalJSON(data []byte) error {
	type plain AuctionCaptureSnapshot
	var v plain
	if sources.DecodeObject(data, &v, []string{"code", "getter", "calls"}, []string{"getter"}) != nil {
		return ErrInvalid
	}
	*s = AuctionCaptureSnapshot(v)
	return nil
}

func (f *AuctionCaptureFacts) UnmarshalJSON(data []byte) error {
	type plain AuctionCaptureFacts
	var v plain
	if sources.DecodeObject(data, &v, []string{"status", "reason", "deployment_verified", "outcome"}, nil) != nil {
		return ErrInvalid
	}
	*f = AuctionCaptureFacts(v)
	return nil
}

func (b *AuctionCaptureBundle) UnmarshalJSON(data []byte) error {
	type plain AuctionCaptureBundle
	var v plain
	if sources.DecodeObject(data, &v, []string{"schema_version", "dataset", "privacy", "snapshot", "snapshot_sha256", "facts"}, nil) != nil {
		return ErrInvalid
	}
	*b = AuctionCaptureBundle(v)
	return b.Validate()
}
