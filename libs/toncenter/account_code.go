package toncenter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
)

const accountCodeEndpoint = "/api/v2/getAddressInformation"

type CodeBlock struct {
	Workchain int32   `json:"workchain"`
	Shard     string  `json:"shard"`
	Seqno     uint32  `json:"seqno"`
	RootHash  string  `json:"root_hash"`
	FileHash  *string `json:"file_hash"`
}

func (b CodeBlock) matches(head Head) bool {
	return b.Workchain == -1 && b.Shard == "-9223372036854775808" && b.Seqno == head.Seqno && b.RootHash == head.RootHash && validOptionalHash(b.FileHash)
}

// AccountCode excludes raw code, data/storage, balances and transaction bodies.
// A matching provider block/code hash is not an account-state or consensus proof.
type AccountCode struct {
	Block     CodeBlock            `json:"block"`
	State     *string              `json:"state"`
	Suspended *bool                `json:"suspended"`
	Code      *CodeBOCInfo         `json:"code"`
	Reference *AuctionABIReference `json:"reference"`
}

func (a AccountCode) Validate() error {
	if a.State != nil && *a.State != "active" && *a.State != "frozen" && *a.State != "uninitialized" {
		return ErrInvalid
	}
	if a.Code == nil {
		if a.Reference != nil {
			return ErrInvalid
		}
		return nil
	}
	if a.State == nil || *a.State != "active" || a.Suspended == nil || *a.Suspended || a.Code.Validate() != nil {
		return ErrInvalid
	}
	ref, err := AuctionABIForCodeHash(a.Code.CodeHash)
	if err != nil || (ref == nil) != (a.Reference == nil) || ref != nil && *ref != *a.Reference {
		return ErrInvalid
	}
	return nil
}

type CodeSnapshot struct {
	Account     string      `json:"account"`
	Head        Head        `json:"head"`
	AccountCode AccountCode `json:"account_code"`
	Calls       []Call      `json:"calls"`
}

type CodeFacts struct {
	Status             string `json:"status"`
	Reason             string `json:"reason"`
	DeploymentVerified bool   `json:"deployment_verified"`
	Outcome            string `json:"outcome"`
}

type CodeBundle struct {
	SchemaVersion uint16       `json:"schema_version"`
	Dataset       string       `json:"dataset"`
	Privacy       string       `json:"privacy"`
	Snapshot      CodeSnapshot `json:"snapshot"`
	SnapshotHash  string       `json:"snapshot_sha256"`
	Facts         CodeFacts    `json:"facts"`
}

func codeFacts(s CodeSnapshot) (CodeFacts, error) {
	if !canonicalAddress(s.Account) || s.Head.Workchain != -1 || s.Head.Seqno == 0 || s.Head.Seqno > math.MaxInt32 || !canonicalHash(s.Head.RootHash) || !s.AccountCode.Block.matches(s.Head) || s.AccountCode.Validate() != nil || len(s.Calls) != 2 {
		return CodeFacts{}, ErrInvalid
	}
	previous := time.Time{}
	for i, endpoint := range []string{membershipHeadEndpoint, accountCodeEndpoint} {
		call := s.Calls[i]
		if call.Endpoint != endpoint || call.ObservedAt.IsZero() || call.ObservedAt.Location() != time.UTC || call.ObservedAt.Before(previous) || math.IsNaN(call.ElapsedMS) || math.IsInf(call.ElapsedMS, 0) || call.ElapsedMS < 0 || call.ElapsedMS > 30000 {
			return CodeFacts{}, ErrInvalid
		}
		previous = call.ObservedAt
	}
	a := s.AccountCode
	facts := CodeFacts{Status: "unavailable", Reason: "account_state_unavailable", Outcome: "unavailable"}
	switch {
	case a.State == nil:
	case a.Suspended == nil:
		facts.Reason = "suspension_unavailable"
	case *a.Suspended:
		facts.Reason = "account_suspended"
	case *a.State != "active":
		facts.Reason = "account_not_active"
	case a.Code == nil:
		facts.Reason = "code_unavailable"
	case a.Reference == nil:
		facts.Status, facts.Reason = "unrecognized", "catalog_unrecognized"
	default:
		facts.Status, facts.Reason = "catalog_matched", "provider_code_hash_matches_reference"
	}
	return facts, nil
}

func codeSnapshotHash(s CodeSnapshot) string {
	data, _ := json.Marshal(s)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func NewCodeBundle(s CodeSnapshot, dataset string) (CodeBundle, error) {
	facts, err := codeFacts(s)
	if err != nil {
		return CodeBundle{}, err
	}
	b := CodeBundle{1, dataset, "account-code-facts-only-v1", s, codeSnapshotHash(s), facts}
	return b, b.Validate()
}

func (b CodeBundle) Validate() error {
	if b.SchemaVersion != 1 || b.Dataset != "synthetic-toncenter-code-v1" && b.Dataset != "recorded-toncenter-code-v1" || b.Privacy != "account-code-facts-only-v1" || b.SnapshotHash != codeSnapshotHash(b.Snapshot) {
		return ErrInvalid
	}
	facts, err := codeFacts(b.Snapshot)
	if err != nil || facts != b.Facts {
		return ErrInvalid
	}
	return nil
}

func (b *CodeBlock) UnmarshalJSON(data []byte) error {
	type plain CodeBlock
	var v plain
	if sources.DecodeObject(data, &v, []string{"workchain", "shard", "seqno", "root_hash", "file_hash"}, []string{"file_hash"}) != nil {
		return ErrInvalid
	}
	*b = CodeBlock(v)
	return nil
}
func (i *CodeBOCInfo) UnmarshalJSON(data []byte) error {
	type plain CodeBOCInfo
	var v plain
	if sources.DecodeObject(data, &v, []string{"code_hash", "cell_count", "byte_length", "depth", "library_references", "root_library_hash"}, []string{"root_library_hash"}) != nil {
		return ErrInvalid
	}
	*i = CodeBOCInfo(v)
	return i.Validate()
}
func (a *AccountCode) UnmarshalJSON(data []byte) error {
	type plain AccountCode
	var v plain
	if sources.DecodeObject(data, &v, []string{"block", "state", "suspended", "code", "reference"}, []string{"state", "suspended", "code", "reference"}) != nil {
		return ErrInvalid
	}
	*a = AccountCode(v)
	return a.Validate()
}
func (s *CodeSnapshot) UnmarshalJSON(data []byte) error {
	type plain CodeSnapshot
	var v plain
	if sources.DecodeObject(data, &v, []string{"account", "head", "account_code", "calls"}, nil) != nil {
		return ErrInvalid
	}
	*s = CodeSnapshot(v)
	return nil
}
func (f *CodeFacts) UnmarshalJSON(data []byte) error {
	type plain CodeFacts
	var v plain
	if sources.DecodeObject(data, &v, []string{"status", "reason", "deployment_verified", "outcome"}, nil) != nil {
		return ErrInvalid
	}
	*f = CodeFacts(v)
	return nil
}
func (b *CodeBundle) UnmarshalJSON(data []byte) error {
	type plain CodeBundle
	var v plain
	if sources.DecodeObject(data, &v, []string{"schema_version", "dataset", "privacy", "snapshot", "snapshot_sha256", "facts"}, nil) != nil {
		return ErrInvalid
	}
	*b = CodeBundle(v)
	return b.Validate()
}
