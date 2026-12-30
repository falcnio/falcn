// Package events defines event identity and the common, internal envelope (§7.7).
// Public payload DTOs and encrypted personal fields must be designed before
// enabling live ingestion or publishing history. This is not a public event API.
package events

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

type Asset string

const (
	Gift     Asset = "gift"
	Username Asset = "username"
	Number   Asset = "number"
)

type Finality string

const (
	Pending Finality = "pending"
	Final   Finality = "final"
)

// ID uses an unambiguous, versioned encoding of (source, source_event_key).
// Include the observation transition in sourceEventKey: a final confirmation
// is a new immutable event and must not deduplicate against its pending event.
func ID(source, sourceEventKey string) (string, error) {
	if strings.TrimSpace(source) == "" || strings.TrimSpace(sourceEventKey) == "" || !utf8.ValidString(source) || !utf8.ValidString(sourceEventKey) {
		return "", errors.New("source and source event key are required")
	}
	encoded, _ := json.Marshal([3]string{"lochin-event-v1", source, sourceEventKey})
	hash := sha256.Sum256(encoded)
	return hex.EncodeToString(hash[:]), nil
}

// Envelope contains metadata only. Payload schemas are added one event family
// at a time, with privacy and replay contract tests, before adapters ship.
type Envelope struct {
	Seq           uint64    `json:"seq"`
	PrevSeq       uint64    `json:"prev_seq"`
	EventID       string    `json:"event_id"`
	EventType     string    `json:"event_type"`
	AssetType     Asset     `json:"asset_type"`
	EventTime     time.Time `json:"event_time"`
	IngestedAt    time.Time `json:"ingested_at"`
	Source        string    `json:"source"`
	Finality      Finality  `json:"finality"`
	SchemaVersion uint16    `json:"schema_version"`
	Supersedes    string    `json:"supersedes,omitempty"`
}

func (e Envelope) Validate(now time.Time) error {
	if e.Seq == 0 || e.PrevSeq >= e.Seq {
		return errors.New("seq must be positive and greater than prev_seq")
	}
	if !validHash(e.EventID) || (e.Supersedes != "" && (!validHash(e.Supersedes) || e.Supersedes == e.EventID)) {
		return errors.New("invalid event id or supersedes reference")
	}
	if e.AssetType != Gift && e.AssetType != Username && e.AssetType != Number {
		return errors.New("unknown asset type")
	}
	if e.Finality != Pending && e.Finality != Final {
		return errors.New("unknown finality")
	}
	if e.Supersedes != "" && e.Finality != Final {
		return errors.New("only final observations can supersede pending observations")
	}
	if e.SchemaVersion != 1 || strings.TrimSpace(e.Source) == "" {
		return errors.New("schema version 1 and source are required")
	}
	if e.EventTime.IsZero() || e.IngestedAt.IsZero() || e.EventTime.After(e.IngestedAt) || e.IngestedAt.After(now) {
		return errors.New("invalid or future event timestamps")
	}
	if !KnownType(e.EventType) {
		return fmt.Errorf("unknown event type %q; quarantine instead of dropping it", e.EventType)
	}
	return nil
}

func validHash(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32 && value == strings.ToLower(value)
}

func KnownType(value string) bool {
	switch value {
	case "catalog.original_observed", "catalog.collection_added", "catalog.supply_changed", "catalog.attributes_changed",
		"item.minted", "item.owner_changed", "item.custody_changed", "item.crafted", "item.burned", "item.fields_changed",
		"listing.created", "listing.price_changed", "listing.removed", "sale.completed",
		"offer.created", "offer.cancelled", "offer.expired", "offer.accepted",
		"auction.updated", "auction.round_completed", "auction.finished", "name.state_changed",
		"media.updated", "media.failed", "system.coverage_gap_opened", "system.coverage_gap_closed":
		return true
	}
	return false
}

func (e Envelope) PartnerVisible() bool {
	return KnownType(e.EventType) && !strings.HasPrefix(e.EventType, "system.")
}
