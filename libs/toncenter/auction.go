package toncenter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

// AuctionBinding uses the same independent contract/NFT binding as fixed-price
// lookups. The two distinct addresses deliberately exclude telemint contracts.
type AuctionBinding = SaleBinding

// IndexedAuction is a privacy-filtered provider observation, not an ABI-decoded
// lifecycle event. Bid strings keep source units; no currency, winner, bid count,
// minimum next bid, fee calculation or sold outcome is inferred.
type IndexedAuction struct {
	Binding           AuctionBinding `json:"binding"`
	ProviderKind      string         `json:"provider_kind"`
	CodeHash          *string        `json:"code_hash"`
	DataHash          *string        `json:"data_hash"`
	CreatedAtUnix     *uint32        `json:"created_at_unix"`
	LastTransactionLT *string        `json:"last_transaction_lt"`
	EndFlag           *bool          `json:"end_flag"`
	EndTimeUnix       *uint32        `json:"end_time_unix"`
	LastBid           *string        `json:"last_bid"`
	MinBid            *string        `json:"min_bid"`
	MaxBid            *string        `json:"max_bid"`
	LastBidAtUnix     *uint32        `json:"last_bid_at_unix"`
	IsCanceled        *bool          `json:"is_canceled"`
}

func (a IndexedAuction) Validate() error {
	if a.Binding.Validate() != nil || a.ProviderKind != "getgems_auction" || a.CodeHash != nil && !canonicalHash(*a.CodeHash) || a.DataHash != nil && !canonicalHash(*a.DataHash) || a.LastTransactionLT != nil && !sourceLT(*a.LastTransactionLT) {
		return ErrInvalid
	}
	for _, amount := range []*string{a.LastBid, a.MinBid, a.MaxBid} {
		if amount != nil && !sourcePrice(*amount) {
			return ErrInvalid
		}
	}
	return nil
}

type AuctionSnapshot struct {
	Requested AuctionBinding  `json:"requested"`
	Auction   *IndexedAuction `json:"auction"`
}

type AuctionFacts struct {
	IndexedRecord bool   `json:"indexed_record"`
	EndState      string `json:"end_state"`
	Reason        string `json:"reason"`
}

type AuctionBundle struct {
	SchemaVersion uint16          `json:"schema_version"`
	Dataset       string          `json:"dataset"`
	Privacy       string          `json:"privacy"`
	Snapshot      AuctionSnapshot `json:"snapshot"`
	SnapshotHash  string          `json:"snapshot_sha256"`
	Call          Call            `json:"call"`
	Facts         AuctionFacts    `json:"facts"`
}

func auctionFacts(snapshot AuctionSnapshot) (AuctionFacts, error) {
	if snapshot.Requested.Validate() != nil {
		return AuctionFacts{}, ErrInvalid
	}
	facts := AuctionFacts{EndState: "unavailable", Reason: "indexed_record_unavailable"}
	if snapshot.Auction == nil {
		return facts, nil
	}
	auction := snapshot.Auction
	if auction.Validate() != nil || auction.Binding != snapshot.Requested {
		return AuctionFacts{}, ErrInvalid
	}
	facts.IndexedRecord, facts.Reason = true, "end_flag_unavailable"
	if auction.EndFlag != nil {
		facts.EndState, facts.Reason = "not_ended", "provider_end_flag_only"
		if *auction.EndFlag {
			facts.EndState = "ended_outcome_unavailable"
		}
	}
	return facts, nil
}

func auctionSnapshotHash(snapshot AuctionSnapshot) string {
	data, _ := json.Marshal(snapshot)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func NewAuctionBundle(snapshot AuctionSnapshot, call Call, dataset string) (AuctionBundle, error) {
	facts, err := auctionFacts(snapshot)
	if err != nil {
		return AuctionBundle{}, err
	}
	bundle := AuctionBundle{1, dataset, "auction-asset-facts-only-v1", snapshot, auctionSnapshotHash(snapshot), call, facts}
	return bundle, bundle.Validate()
}

func (b AuctionBundle) Validate() error {
	if b.SchemaVersion != 1 || b.Dataset != "synthetic-toncenter-auction-v1" && b.Dataset != "recorded-toncenter-auction-v1" || b.Privacy != "auction-asset-facts-only-v1" || b.SnapshotHash != auctionSnapshotHash(b.Snapshot) || b.Call.Endpoint != saleEndpoint || b.Call.ObservedAt.IsZero() || b.Call.ObservedAt.Location() != time.UTC || math.IsNaN(b.Call.ElapsedMS) || math.IsInf(b.Call.ElapsedMS, 0) || b.Call.ElapsedMS < 0 || b.Call.ElapsedMS > 30000 {
		return ErrInvalid
	}
	facts, err := auctionFacts(b.Snapshot)
	if err != nil || b.Facts != facts {
		return ErrInvalid
	}
	if a := b.Snapshot.Auction; a != nil {
		for _, observed := range []*uint32{a.CreatedAtUnix, a.LastBidAtUnix} {
			if observed != nil && int64(*observed) > b.Call.ObservedAt.Unix() {
				return ErrInvalid
			}
		}
		// EndTimeUnix may be future, past or zero. It never determines EndState.
	}
	return nil
}

func (a *IndexedAuction) UnmarshalJSON(data []byte) error {
	type plain IndexedAuction
	var value plain
	if sources.DecodeObject(data, &value, []string{"binding", "provider_kind", "code_hash", "data_hash", "created_at_unix", "last_transaction_lt", "end_flag", "end_time_unix", "last_bid", "min_bid", "max_bid", "last_bid_at_unix", "is_canceled"}, []string{"code_hash", "data_hash", "created_at_unix", "last_transaction_lt", "end_flag", "end_time_unix", "last_bid", "min_bid", "max_bid", "last_bid_at_unix", "is_canceled"}) != nil {
		return ErrInvalid
	}
	*a = IndexedAuction(value)
	return a.Validate()
}

func (s *AuctionSnapshot) UnmarshalJSON(data []byte) error {
	type plain AuctionSnapshot
	var value plain
	if sources.DecodeObject(data, &value, []string{"requested", "auction"}, []string{"auction"}) != nil {
		return ErrInvalid
	}
	*s = AuctionSnapshot(value)
	return nil
}

func (f *AuctionFacts) UnmarshalJSON(data []byte) error {
	type plain AuctionFacts
	var value plain
	if sources.DecodeObject(data, &value, []string{"indexed_record", "end_state", "reason"}, nil) != nil {
		return ErrInvalid
	}
	*f = AuctionFacts(value)
	return nil
}

func (b *AuctionBundle) UnmarshalJSON(data []byte) error {
	type plain AuctionBundle
	var value plain
	if sources.DecodeObject(data, &value, []string{"schema_version", "dataset", "privacy", "snapshot", "snapshot_sha256", "call", "facts"}, nil) != nil {
		return ErrInvalid
	}
	*b = AuctionBundle(value)
	return b.Validate()
}
