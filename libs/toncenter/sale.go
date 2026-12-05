package toncenter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"strconv"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

const saleEndpoint = "/api/v3/nft/sales"

// SaleBinding is independent request context. It supplies no claim that a
// contract is active, ABI-approved, finalized or owned by a particular person.
type SaleBinding struct {
	ContractAddress string `json:"contract_address"`
	NFTAddress      string `json:"nft_address"`
}

func (b SaleBinding) Validate() error {
	if !canonicalAddress(b.ContractAddress) || !canonicalAddress(b.NFTAddress) || b.ContractAddress == b.NFTAddress {
		return ErrInvalid
	}
	return nil
}

// IndexedSale preserves selected provider facts only. FullPrice is the exact
// source integer string; this slice does not assert its unit/scale, convert it
// to GRAM/USD, or interpret fees. Complete includes cancelled contracts too;
// it must never directly generate sale.completed. No seller/bidder is retained.
type IndexedSale struct {
	Binding           SaleBinding `json:"binding"`
	ProviderKind      string      `json:"provider_kind"`
	CodeHash          *string     `json:"code_hash"`
	DataHash          *string     `json:"data_hash"`
	CreatedAtUnix     *uint32     `json:"created_at_unix"`
	LastTransactionLT *string     `json:"last_transaction_lt"`
	IsComplete        *bool       `json:"is_complete"`
	FullPrice         *string     `json:"full_price"`
}

func sourcePrice(value string) bool {
	if len(value) == 0 || len(value) > 38 || len(value) > 1 && value[0] == '0' {
		return false
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func sourceLT(value string) bool {
	n, err := strconv.ParseUint(value, 10, 64)
	return err == nil && strconv.FormatUint(n, 10) == value
}

func (s IndexedSale) Validate() error {
	if s.Binding.Validate() != nil || s.ProviderKind != "getgems_sale" || s.CodeHash != nil && !canonicalHash(*s.CodeHash) || s.DataHash != nil && !canonicalHash(*s.DataHash) || s.LastTransactionLT != nil && !sourceLT(*s.LastTransactionLT) || s.FullPrice != nil && !sourcePrice(*s.FullPrice) {
		return ErrInvalid
	}
	return nil
}

type SaleSnapshot struct {
	Requested SaleBinding  `json:"requested"`
	Sale      *IndexedSale `json:"sale"`
}

type SaleFacts struct {
	IndexedRecord bool   `json:"indexed_record"`
	Completion    string `json:"completion"`
	Reason        string `json:"reason"`
}

type SaleBundle struct {
	SchemaVersion uint16       `json:"schema_version"`
	Dataset       string       `json:"dataset"`
	Privacy       string       `json:"privacy"`
	Snapshot      SaleSnapshot `json:"snapshot"`
	SnapshotHash  string       `json:"snapshot_sha256"`
	Call          Call         `json:"call"`
	Facts         SaleFacts    `json:"facts"`
}

func saleFacts(snapshot SaleSnapshot) (SaleFacts, error) {
	if snapshot.Requested.Validate() != nil {
		return SaleFacts{}, ErrInvalid
	}
	facts := SaleFacts{Completion: "unavailable", Reason: "indexed_record_unavailable"}
	if snapshot.Sale == nil {
		return facts, nil
	}
	sale := snapshot.Sale
	if sale.Validate() != nil || sale.Binding != snapshot.Requested {
		return SaleFacts{}, ErrInvalid
	}
	facts.IndexedRecord, facts.Reason = true, "completion_unavailable"
	if sale.IsComplete != nil {
		facts.Reason = "provider_contract_state_only"
		facts.Completion = "not_complete"
		if *sale.IsComplete {
			facts.Completion = "complete_outcome_unavailable"
		}
	}
	return facts, nil
}

func saleSnapshotHash(snapshot SaleSnapshot) string {
	data, _ := json.Marshal(snapshot)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func NewSaleBundle(snapshot SaleSnapshot, call Call, dataset string) (SaleBundle, error) {
	facts, err := saleFacts(snapshot)
	if err != nil {
		return SaleBundle{}, err
	}
	value := SaleBundle{1, dataset, "sale-asset-facts-only-v1", snapshot, saleSnapshotHash(snapshot), call, facts}
	return value, value.Validate()
}

func (b SaleBundle) Validate() error {
	if b.SchemaVersion != 1 || b.Dataset != "synthetic-toncenter-sale-v1" && b.Dataset != "recorded-toncenter-sale-v1" || b.Privacy != "sale-asset-facts-only-v1" || b.SnapshotHash != saleSnapshotHash(b.Snapshot) || b.Call.Endpoint != saleEndpoint || b.Call.ObservedAt.IsZero() || b.Call.ObservedAt.Location() != time.UTC {
		return ErrInvalid
	}
	if math.IsNaN(b.Call.ElapsedMS) || math.IsInf(b.Call.ElapsedMS, 0) || b.Call.ElapsedMS < 0 || b.Call.ElapsedMS > 30000 {
		return ErrInvalid
	}
	facts, err := saleFacts(b.Snapshot)
	if err != nil || b.Facts != facts || b.Snapshot.Sale != nil && b.Snapshot.Sale.CreatedAtUnix != nil && int64(*b.Snapshot.Sale.CreatedAtUnix) > b.Call.ObservedAt.Unix() {
		return ErrInvalid
	}
	return nil
}

func (b *SaleBinding) UnmarshalJSON(data []byte) error {
	type plain SaleBinding
	var value plain
	if sources.DecodeObject(data, &value, []string{"contract_address", "nft_address"}, nil) != nil {
		return ErrInvalid
	}
	*b = SaleBinding(value)
	return b.Validate()
}

func (s *IndexedSale) UnmarshalJSON(data []byte) error {
	type plain IndexedSale
	var value plain
	if sources.DecodeObject(data, &value, []string{"binding", "provider_kind", "code_hash", "data_hash", "created_at_unix", "last_transaction_lt", "is_complete", "full_price"}, []string{"code_hash", "data_hash", "created_at_unix", "last_transaction_lt", "is_complete", "full_price"}) != nil {
		return ErrInvalid
	}
	*s = IndexedSale(value)
	return s.Validate()
}

func (s *SaleSnapshot) UnmarshalJSON(data []byte) error {
	type plain SaleSnapshot
	var value plain
	if sources.DecodeObject(data, &value, []string{"requested", "sale"}, []string{"sale"}) != nil {
		return ErrInvalid
	}
	*s = SaleSnapshot(value)
	return nil
}

func (f *SaleFacts) UnmarshalJSON(data []byte) error {
	type plain SaleFacts
	var value plain
	if sources.DecodeObject(data, &value, []string{"indexed_record", "completion", "reason"}, nil) != nil {
		return ErrInvalid
	}
	*f = SaleFacts(value)
	return nil
}

func (b *SaleBundle) UnmarshalJSON(data []byte) error {
	type plain SaleBundle
	var value plain
	if sources.DecodeObject(data, &value, []string{"schema_version", "dataset", "privacy", "snapshot", "snapshot_sha256", "call", "facts"}, nil) != nil {
		return ErrInvalid
	}
	*b = SaleBundle(value)
	return b.Validate()
}
