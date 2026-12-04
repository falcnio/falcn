package toncenter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math"
	"time"
)

const getterEndpoint = "/api/v2/runGetMethod"
const membershipHeadEndpoint = "/api/v3/masterchainInfo"

// GetterItem contains only the first three public fields of get_nft_data.
// The owner and individual content stack entries are discarded.
type GetterItem struct {
	ExitCode          int32   `json:"exit_code"`
	Initialized       *bool   `json:"initialized"`
	Index             *string `json:"index"`
	CollectionAddress *string `json:"collection_address"`
}

type GetterCollection struct {
	ExitCode   int32   `json:"exit_code"`
	NFTAddress *string `json:"nft_address"`
}

type MembershipSnapshot struct {
	Discovery  DiscoveryBundle   `json:"discovery"`
	Head       *Head             `json:"head"`
	Item       *GetterItem       `json:"item"`
	Collection *GetterCollection `json:"collection"`
	Calls      []Call            `json:"calls"`
}

type MembershipFacts struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type MembershipBundle struct {
	SchemaVersion uint16             `json:"schema_version"`
	Dataset       string             `json:"dataset"`
	Privacy       string             `json:"privacy"`
	Snapshot      MembershipSnapshot `json:"snapshot"`
	SnapshotHash  string             `json:"snapshot_sha256"`
	Facts         MembershipFacts    `json:"facts"`
}

func getterSucceeded(code int32) bool { return code == 0 || code == 1 }

func (i GetterItem) valid() bool {
	if !getterSucceeded(i.ExitCode) {
		return i.Initialized == nil && i.Index == nil && i.CollectionAddress == nil
	}
	return i.Initialized != nil && i.Index != nil && uintDecimal(*i.Index, 256) &&
		(i.CollectionAddress == nil || canonicalAddress(*i.CollectionAddress))
}

func (c GetterCollection) valid() bool {
	if !getterSucceeded(c.ExitCode) {
		return c.NFTAddress == nil
	}
	return c.NFTAddress == nil || canonicalAddress(*c.NFTAddress)
}

func hasMembershipAnchor(d DiscoveryBundle) bool {
	return d.Facts.CollectionBinding == "provider_reported" && d.Snapshot.Item != nil && d.Snapshot.Item.Index != nil
}

func itemMembership(d DiscoveryBundle, i GetterItem) MembershipFacts {
	switch {
	case !getterSucceeded(i.ExitCode):
		return MembershipFacts{"unavailable", "item_getter_failed"}
	case !*i.Initialized:
		return MembershipFacts{"unavailable", "item_not_initialized"}
	case i.CollectionAddress == nil:
		return MembershipFacts{"mismatch", "item_has_no_parent"}
	case *i.CollectionAddress != d.Snapshot.Collection.Address:
		return MembershipFacts{"mismatch", "item_parent_mismatch"}
	case *i.Index != *d.Snapshot.Item.Index:
		return MembershipFacts{"mismatch", "item_index_mismatch"}
	default:
		return MembershipFacts{"unavailable", "collection_getter_required"}
	}
}

func membershipFacts(s MembershipSnapshot) (MembershipFacts, error) {
	if s.Discovery.Validate() != nil || s.Calls == nil {
		return MembershipFacts{}, ErrInvalid
	}
	if !hasMembershipAnchor(s.Discovery) {
		if s.Head != nil || s.Item != nil || s.Collection != nil || len(s.Calls) != 0 {
			return MembershipFacts{}, ErrInvalid
		}
		return MembershipFacts{"unavailable", "indexed_anchor_unavailable"}, nil
	}
	if s.Head == nil || s.Head.Workchain != -1 || s.Head.Seqno == 0 || s.Head.Seqno > math.MaxInt32 ||
		!canonicalHash(s.Head.RootHash) || s.Item == nil || !s.Item.valid() {
		return MembershipFacts{}, ErrInvalid
	}
	facts := itemMembership(s.Discovery, *s.Item)
	endpoints := []string{membershipHeadEndpoint, getterEndpoint}
	if facts.Reason == "collection_getter_required" {
		if s.Collection == nil || !s.Collection.valid() {
			return MembershipFacts{}, ErrInvalid
		}
		endpoints = append(endpoints, getterEndpoint)
		switch {
		case !getterSucceeded(s.Collection.ExitCode):
			facts = MembershipFacts{"unavailable", "collection_getter_failed"}
		case s.Collection.NFTAddress == nil:
			facts = MembershipFacts{"mismatch", "collection_returned_no_address"}
		case *s.Collection.NFTAddress != *s.Discovery.Snapshot.Reference.NFTAddress:
			facts = MembershipFacts{"mismatch", "collection_address_mismatch"}
		default:
			facts = MembershipFacts{"matched", "provider_getters_agree"}
		}
	} else if s.Collection != nil {
		return MembershipFacts{}, ErrInvalid
	}
	if len(s.Calls) != len(endpoints) {
		return MembershipFacts{}, ErrInvalid
	}
	previous := s.Discovery.Calls[len(s.Discovery.Calls)-1].ObservedAt
	for index, call := range s.Calls {
		if call.Endpoint != endpoints[index] || call.ObservedAt.IsZero() || call.ObservedAt.Location() != time.UTC ||
			call.ObservedAt.Before(previous) || math.IsNaN(call.ElapsedMS) || math.IsInf(call.ElapsedMS, 0) || call.ElapsedMS < 0 || call.ElapsedMS > 30000 {
			return MembershipFacts{}, ErrInvalid
		}
		previous = call.ObservedAt
	}
	return facts, nil
}

func membershipDataset(d DiscoveryBundle) string {
	if d.Dataset == "recorded-toncenter-gift-discovery-v1" {
		return "recorded-toncenter-gift-membership-v1"
	}
	return "synthetic-toncenter-gift-membership-v1"
}

func membershipHash(s MembershipSnapshot) (string, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return "", ErrInvalid
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

func newMembershipBundle(s MembershipSnapshot) (MembershipBundle, error) {
	facts, err := membershipFacts(s)
	if err != nil {
		return MembershipBundle{}, err
	}
	digest, err := membershipHash(s)
	if err != nil {
		return MembershipBundle{}, err
	}
	return MembershipBundle{1, membershipDataset(s.Discovery), "asset-getter-facts-only-v1", s, digest, facts}, nil
}

func (i *GetterItem) UnmarshalJSON(data []byte) error {
	type plain GetterItem
	var value plain
	if strict(data, &value, "exit_code initialized index collection_address", "initialized index collection_address") != nil || !GetterItem(value).valid() {
		return ErrInvalid
	}
	*i = GetterItem(value)
	return nil
}

func (c *GetterCollection) UnmarshalJSON(data []byte) error {
	type plain GetterCollection
	var value plain
	if strict(data, &value, "exit_code nft_address", "nft_address") != nil || !GetterCollection(value).valid() {
		return ErrInvalid
	}
	*c = GetterCollection(value)
	return nil
}

func (s *MembershipSnapshot) UnmarshalJSON(data []byte) error {
	type plain MembershipSnapshot
	var value plain
	if strict(data, &value, "discovery head item collection calls", "head item collection") != nil {
		return ErrInvalid
	}
	*s = MembershipSnapshot(value)
	return nil
}

func (f *MembershipFacts) UnmarshalJSON(data []byte) error {
	type plain MembershipFacts
	var value plain
	if strict(data, &value, "status reason", "") != nil {
		return ErrInvalid
	}
	*f = MembershipFacts(value)
	return nil
}

func (b *MembershipBundle) UnmarshalJSON(data []byte) error {
	type plain MembershipBundle
	var value plain
	if strict(data, &value, "schema_version dataset privacy snapshot snapshot_sha256 facts", "") != nil {
		return ErrInvalid
	}
	expected, err := newMembershipBundle(value.Snapshot)
	if err != nil || expected.Facts != value.Facts || expected.SnapshotHash != value.SnapshotHash ||
		expected.Dataset != value.Dataset || expected.SchemaVersion != value.SchemaVersion || expected.Privacy != value.Privacy {
		return ErrInvalid
	}
	*b = MembershipBundle(value)
	return nil
}
