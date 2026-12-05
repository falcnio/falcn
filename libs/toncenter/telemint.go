package toncenter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"
	"time"

	"github.com/lochin-app/lochin/libs/ids"
	"github.com/lochin-app/lochin/libs/sources"
)

// TelemintBinding is independent request context, not ownership, collection
// membership or issuance proof. The auction contract is the NFT itself.
type TelemintBinding struct {
	NFTAddress string `json:"nft_address"`
	AssetType  string `json:"asset_type"`
	Value      string `json:"value"`
}

func telemintName(kind, value string) (string, error) {
	switch kind {
	case "username":
		return ids.Username(value)
	case "number":
		return ids.Number(value)
	}
	return "", ErrInvalid
}

func (b TelemintBinding) Validate() error {
	name, err := telemintName(b.AssetType, b.Value)
	if err != nil || name != b.Value || !canonicalAddress(b.NFTAddress) {
		return ErrInvalid
	}
	return nil
}

// IndexedTelemint keeps asset-name and auction-amount facts only. In particular,
// neither a deadline nor a positive/zero bid proves a winner or settlement.
// BidTS retains the provider's exact uint32-seconds string representation.
type IndexedTelemint struct {
	Binding           TelemintBinding `json:"binding"`
	ProviderKind      string          `json:"provider_kind"`
	CodeHash          *string         `json:"code_hash"`
	DataHash          *string         `json:"data_hash"`
	CreatedAtUnix     *uint32         `json:"created_at_unix"`
	LastTransactionLT *string         `json:"last_transaction_lt"`
	TokenName         *string         `json:"token_name"`
	Bid               *string         `json:"bid"`
	MinBid            *string         `json:"min_bid"`
	MaxBid            *string         `json:"max_bid"`
	InitialMinBid     *string         `json:"initial_min_bid"`
	BidTS             *string         `json:"bid_ts"`
	EndTimeUnix       *uint32         `json:"end_time_unix"`
}

func (t IndexedTelemint) Validate() error {
	if t.Binding.Validate() != nil || t.ProviderKind != "telemint" || t.CodeHash != nil && !canonicalHash(*t.CodeHash) || t.DataHash != nil && !canonicalHash(*t.DataHash) || t.LastTransactionLT != nil && !sourceLT(*t.LastTransactionLT) || t.TokenName != nil && *t.TokenName != t.Binding.Value || t.EndTimeUnix != nil && *t.EndTimeUnix > 2147483647 {
		return ErrInvalid
	}
	for _, amount := range []*string{t.Bid, t.MinBid, t.MaxBid, t.InitialMinBid} {
		if amount != nil && !sourcePrice(*amount) {
			return ErrInvalid
		}
	}
	if t.BidTS != nil {
		seconds, err := strconv.ParseUint(*t.BidTS, 10, 32)
		if err != nil || strconv.FormatUint(seconds, 10) != *t.BidTS {
			return ErrInvalid
		}
	}
	return nil
}

type TelemintSnapshot struct {
	Requested TelemintBinding  `json:"requested"`
	Telemint  *IndexedTelemint `json:"telemint"`
}

type TelemintFacts struct {
	IndexedRecord bool   `json:"indexed_record"`
	NameBinding   string `json:"name_binding"`
	Outcome       string `json:"outcome"`
	Reason        string `json:"reason"`
}

type TelemintBundle struct {
	SchemaVersion uint16           `json:"schema_version"`
	Dataset       string           `json:"dataset"`
	Privacy       string           `json:"privacy"`
	Snapshot      TelemintSnapshot `json:"snapshot"`
	SnapshotHash  string           `json:"snapshot_sha256"`
	Call          Call             `json:"call"`
	Facts         TelemintFacts    `json:"facts"`
}

func telemintFacts(s TelemintSnapshot) (TelemintFacts, error) {
	if s.Requested.Validate() != nil {
		return TelemintFacts{}, ErrInvalid
	}
	facts := TelemintFacts{NameBinding: "unavailable", Outcome: "unavailable", Reason: "indexed_record_unavailable"}
	if s.Telemint == nil {
		return facts, nil
	}
	if s.Telemint.Validate() != nil || s.Telemint.Binding != s.Requested {
		return TelemintFacts{}, ErrInvalid
	}
	facts.IndexedRecord, facts.Reason = true, "token_name_unavailable"
	if s.Telemint.TokenName != nil {
		facts.NameBinding, facts.Reason = "matched", "provider_token_name_only"
	}
	return facts, nil
}

func telemintSnapshotHash(snapshot TelemintSnapshot) string {
	data, _ := json.Marshal(snapshot)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func NewTelemintBundle(snapshot TelemintSnapshot, call Call, dataset string) (TelemintBundle, error) {
	facts, err := telemintFacts(snapshot)
	if err != nil {
		return TelemintBundle{}, err
	}
	b := TelemintBundle{1, dataset, "telemint-asset-facts-only-v1", snapshot, telemintSnapshotHash(snapshot), call, facts}
	return b, b.Validate()
}

func (b TelemintBundle) Validate() error {
	if b.SchemaVersion != 1 || b.Dataset != "synthetic-toncenter-telemint-v1" && b.Dataset != "recorded-toncenter-telemint-v1" || b.Privacy != "telemint-asset-facts-only-v1" || b.SnapshotHash != telemintSnapshotHash(b.Snapshot) || b.Call.Endpoint != saleEndpoint || b.Call.ObservedAt.IsZero() || b.Call.ObservedAt.Location() != time.UTC || math.IsNaN(b.Call.ElapsedMS) || math.IsInf(b.Call.ElapsedMS, 0) || b.Call.ElapsedMS < 0 || b.Call.ElapsedMS > 30000 {
		return ErrInvalid
	}
	facts, err := telemintFacts(b.Snapshot)
	if err != nil || b.Facts != facts {
		return ErrInvalid
	}
	if t := b.Snapshot.Telemint; t != nil {
		if t.CreatedAtUnix != nil && int64(*t.CreatedAtUnix) > b.Call.ObservedAt.Unix() {
			return ErrInvalid
		}
		if t.BidTS != nil {
			seconds, _ := strconv.ParseUint(*t.BidTS, 10, 32) // validated above
			if int64(seconds) > b.Call.ObservedAt.Unix() {
				return ErrInvalid
			}
		}
	}
	return nil
}

func (b *TelemintBinding) UnmarshalJSON(data []byte) error {
	type plain TelemintBinding
	var value plain
	if sources.DecodeObject(data, &value, []string{"nft_address", "asset_type", "value"}, nil) != nil {
		return ErrInvalid
	}
	*b = TelemintBinding(value)
	return b.Validate()
}

func (t *IndexedTelemint) UnmarshalJSON(data []byte) error {
	type plain IndexedTelemint
	var value plain
	if sources.DecodeObject(data, &value, []string{"binding", "provider_kind", "code_hash", "data_hash", "created_at_unix", "last_transaction_lt", "token_name", "bid", "min_bid", "max_bid", "initial_min_bid", "bid_ts", "end_time_unix"}, []string{"code_hash", "data_hash", "created_at_unix", "last_transaction_lt", "token_name", "bid", "min_bid", "max_bid", "initial_min_bid", "bid_ts", "end_time_unix"}) != nil {
		return ErrInvalid
	}
	*t = IndexedTelemint(value)
	return t.Validate()
}

func (s *TelemintSnapshot) UnmarshalJSON(data []byte) error {
	type plain TelemintSnapshot
	var value plain
	if sources.DecodeObject(data, &value, []string{"requested", "telemint"}, []string{"telemint"}) != nil {
		return ErrInvalid
	}
	*s = TelemintSnapshot(value)
	return nil
}

func (f *TelemintFacts) UnmarshalJSON(data []byte) error {
	type plain TelemintFacts
	var value plain
	if sources.DecodeObject(data, &value, []string{"indexed_record", "name_binding", "outcome", "reason"}, nil) != nil {
		return ErrInvalid
	}
	*f = TelemintFacts(value)
	return nil
}

func (b *TelemintBundle) UnmarshalJSON(data []byte) error {
	type plain TelemintBundle
	var value plain
	if sources.DecodeObject(data, &value, []string{"schema_version", "dataset", "privacy", "snapshot", "snapshot_sha256", "call", "facts"}, nil) != nil {
		return ErrInvalid
	}
	*b = TelemintBundle(value)
	return b.Validate()
}
