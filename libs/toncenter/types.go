// Package toncenter decodes public NFT transfer facts, not ownership payloads.
// No owner wallets, message bodies, metadata or raw provider responses persist.
package toncenter

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/sources"
)

var ErrInvalid = errors.New("invalid or unsupported Toncenter observation")

const TransferOpcode uint32 = 0x5fcc3d14

type Transfer struct {
	TxHash            string  `json:"tx_hash"`
	LT                string  `json:"lt"`
	NFTAddress        string  `json:"nft_address"`
	CollectionAddress *string `json:"collection_address"`
	EventTimeUnix     int64   `json:"event_time_unix"`
	Aborted           *bool   `json:"aborted"`
}

type Incoming struct {
	Hash                      *string `json:"hash"`
	DestinationMatchesAccount *bool   `json:"destination_matches_account"`
	Opcode                    *uint32 `json:"opcode"`
	Bounced                   *bool   `json:"bounced"`
}

type Transaction struct {
	TxHash        string    `json:"tx_hash"`
	LT            string    `json:"lt"`
	NFTAddress    string    `json:"nft_address"`
	EventTimeUnix int64     `json:"event_time_unix"`
	Aborted       *bool     `json:"aborted"`
	Emulated      *bool     `json:"emulated"`
	MCSeqno       *uint32   `json:"mc_seqno"`
	Incoming      *Incoming `json:"incoming"`
}

type Head struct {
	Workchain int32  `json:"workchain"`
	Seqno     uint32 `json:"seqno"`
	RootHash  string `json:"root_hash"`
}

// Snapshot is an allow-listed wire projection. It cannot hold owner identities
// or opaque raw JSON. Null enrichment fields remain unavailable, never pending.
type Snapshot struct {
	Transfer    Transfer     `json:"transfer"`
	Transaction *Transaction `json:"transaction"`
	Head        *Head        `json:"head"`
}

type Facts struct {
	MsgIndex      *uint32          `json:"msg_index"`
	Finality      *events.Finality `json:"finality"`
	ObservationID *string          `json:"observation_id"`
	Reason        string           `json:"reason"`
}

type Call struct {
	Endpoint   string    `json:"endpoint"`
	ObservedAt time.Time `json:"observed_at"`
	ElapsedMS  float64   `json:"elapsed_ms"`
}

type Bundle struct {
	SchemaVersion uint16   `json:"schema_version"`
	Dataset       string   `json:"dataset"`
	Privacy       string   `json:"privacy"`
	Calls         []Call   `json:"calls"`
	Snapshot      Snapshot `json:"snapshot"`
	SnapshotHash  string   `json:"snapshot_sha256"`
	Facts         Facts    `json:"facts"`
}

func snapshotHash(snapshot Snapshot) string {
	data, _ := json.Marshal(snapshot)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func Enrich(snapshot Snapshot) (Facts, error) {
	facts := Facts{Reason: "transaction_unavailable"}
	t := snapshot.Transfer
	if validateTransfer(t) != nil {
		return facts, ErrInvalid
	}
	if snapshot.Head != nil && (snapshot.Head.Workchain != -1 || snapshot.Head.Seqno == 0 || !canonicalHash(snapshot.Head.RootHash)) {
		return facts, ErrInvalid
	}
	tx := snapshot.Transaction
	if tx == nil {
		return facts, nil
	}
	if validateTransaction(*tx) != nil || t.TxHash != tx.TxHash || t.LT != tx.LT || t.NFTAddress != tx.NFTAddress || t.EventTimeUnix != tx.EventTimeUnix {
		return facts, ErrInvalid
	}
	facts.Reason = "execution_or_message_unavailable"
	if t.Aborted == nil || tx.Aborted == nil || *t.Aborted || *tx.Aborted || tx.Emulated == nil || *tx.Emulated || tx.Incoming == nil {
		return facts, nil
	}
	in := tx.Incoming
	if in.Hash == nil || in.DestinationMatchesAccount == nil || !*in.DestinationMatchesAccount || in.Bounced == nil || *in.Bounced || in.Opcode == nil || *in.Opcode != TransferOpcode {
		return facts, nil
	}
	// Canonical convention: index 0 identifies the one verified inbound message.
	// Never infer it from a transfer list row number or a missing numeric field.
	zero := uint32(0)
	facts.MsgIndex = &zero
	facts.Reason = "masterchain_inclusion_unavailable"
	if snapshot.Head == nil || tx.MCSeqno == nil || *tx.MCSeqno == 0 || *tx.MCSeqno > snapshot.Head.Seqno {
		return facts, nil
	}
	final := events.Final
	id, err := sources.TONObservationID(t.TxHash, t.LT, zero, final)
	if err != nil {
		return Facts{}, ErrInvalid
	}
	facts.Finality, facts.ObservationID = &final, &id
	facts.Reason = "provider_masterchain_inclusion"
	return facts, nil
}

func NewBundle(snapshot Snapshot, calls []Call, dataset string) (Bundle, error) {
	facts, err := Enrich(snapshot)
	if err != nil {
		return Bundle{}, err
	}
	bundle := Bundle{1, dataset, "asset-facts-only-v1", calls, snapshot, snapshotHash(snapshot), facts}
	return bundle, bundle.Validate()
}

func (b Bundle) Validate() error {
	if b.SchemaVersion != 1 || b.Dataset != "recorded-toncenter-v1" && b.Dataset != "synthetic-toncenter-v1" || b.Privacy != "asset-facts-only-v1" || b.SnapshotHash != snapshotHash(b.Snapshot) || len(b.Calls) != 3 {
		return ErrInvalid
	}
	endpoints := []string{"/api/v3/nft/transfers", "/api/v3/transactions", "/api/v3/masterchainInfo"}
	for index, call := range b.Calls {
		if call.Endpoint != endpoints[index] || call.ObservedAt.IsZero() || call.ObservedAt.Location() != time.UTC || math.IsNaN(call.ElapsedMS) || math.IsInf(call.ElapsedMS, 0) || call.ElapsedMS < 0 || call.ElapsedMS > 30000 {
			return ErrInvalid
		}
		if index > 0 && call.ObservedAt.Before(b.Calls[index-1].ObservedAt) {
			return ErrInvalid
		}
	}
	if time.Unix(b.Snapshot.Transfer.EventTimeUnix, 0).After(b.Calls[0].ObservedAt) {
		return ErrInvalid
	}
	facts, err := Enrich(b.Snapshot)
	want, _ := json.Marshal(facts)
	got, _ := json.Marshal(b.Facts)
	if err != nil || string(want) != string(got) {
		return ErrInvalid
	}
	return nil
}

func (b *Bundle) UnmarshalJSON(data []byte) error {
	type plain Bundle
	var value plain
	if sources.DecodeObject(data, &value, []string{"schema_version", "dataset", "privacy", "calls", "snapshot", "snapshot_sha256", "facts"}, nil) != nil {
		return ErrInvalid
	}
	*b = Bundle(value)
	return b.Validate()
}
