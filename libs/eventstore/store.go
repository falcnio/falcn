// Package eventstore is the durable PostgreSQL event log (plan section 7.7,
// migration 003). Allocation, deduplication, conflict and supersedes rules
// live in the append_event function so the Go in-memory Sequencer and the
// database cannot drift apart; this package is a thin typed caller.
package eventstore

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/lib/pq"

	"github.com/falcnio/falcn/libs/events"
)

var (
	ErrConflict   = errors.New("event id redelivered with different facts")
	ErrSupersedes = errors.New("invalid supersedes link")
	ErrInvalid    = errors.New("invalid event for durable append")
	// ErrInvalidPayload matches (via wrapping) ErrInvalid and
	// events.ErrInvalidPayload: the payload failed the per-family typed
	// validation in validateTypedPayload before any database write.
	ErrInvalidPayload = errors.New("invalid typed event payload")
)

// Store appends canonical events through append_event in one transaction
// per call.
type Store struct {
	db *sql.DB
}

func Open(dsn string) (*Store, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

func New(db *sql.DB) (*Store, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return ErrInvalid
	}
	return s.db.Close()
}

// Append sequences e (Seq must be zero) or returns the stored event for an
// exact re-delivery. The bool reports deduplication.
func (s *Store) Append(ctx context.Context, e events.Event, now time.Time) (events.Event, bool, error) {
	if s == nil || s.db == nil || e.Seq != 0 || e.PrevSeq != 0 {
		return events.Event{}, false, ErrInvalid
	}
	if err := precheck(e, now); err != nil {
		return events.Event{}, false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return events.Event{}, false, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op after successful commit

	var supersedes any
	if e.Supersedes != "" {
		supersedes = e.Supersedes
	}
	var seq uint64
	var deduped bool
	err = tx.QueryRowContext(ctx, `SELECT seq, deduped FROM append_event($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		e.EventID, e.EventType, string(e.AssetType), e.EventTime, e.IngestedAt,
		e.Source, string(e.Finality), e.SchemaVersion, supersedes, e.Payload).Scan(&seq, &deduped)
	if err != nil {
		return events.Event{}, false, mapError(err)
	}
	// Read back the stored row so a deduplicated return is the persisted
	// event (including its original timestamps), never the caller's copy.
	stored, err := scanEvent(tx.QueryRowContext(ctx,
		`SELECT seq,event_id,event_type,asset_type,event_time,ingested_at,source,finality,schema_version,COALESCE(supersedes,''),payload FROM events WHERE seq=$1`, seq))
	if err != nil {
		return events.Event{}, false, err
	}
	if stored.Validate(now) != nil {
		return events.Event{}, false, ErrInvalid
	}
	// Defence in depth: re-check the persisted row against the typed
	// contract. Rows appended through this store already passed precheck
	// (and an exact redelivery is identical by construction), so this
	// only fires for rows inserted by bypassing the Go boundary.
	if err := validateTypedPayload(stored.EventType, stored.Payload); err != nil {
		return events.Event{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return events.Event{}, false, err
	}
	return stored, deduped, nil
}

// Lookup returns one sequenced event by id.
func (s *Store) Lookup(ctx context.Context, eventID string) (events.Event, bool, error) {
	if s == nil || s.db == nil {
		return events.Event{}, false, ErrInvalid
	}
	row := s.db.QueryRowContext(ctx,
		`SELECT seq,event_id,event_type,asset_type,event_time,ingested_at,source,finality,schema_version,COALESCE(supersedes,''),payload FROM events WHERE event_id=$1`, eventID)
	event, err := scanEvent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return events.Event{}, false, nil
	}
	if err != nil {
		return events.Event{}, false, err
	}
	return event, true, nil
}

// LastSeq returns the highest allocated sequence (0 when empty).
func (s *Store) LastSeq(ctx context.Context) (uint64, error) {
	if s == nil || s.db == nil {
		return 0, ErrInvalid
	}
	var last uint64
	err := s.db.QueryRowContext(ctx, `SELECT last_seq FROM event_sequence WHERE id`).Scan(&last)
	return last, err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanEvent(row rowScanner) (events.Event, error) {
	var e events.Event
	var asset, finality string
	var payload []byte
	err := row.Scan(&e.Seq, &e.EventID, &e.EventType, &asset, &e.EventTime, &e.IngestedAt,
		&e.Source, &finality, &e.SchemaVersion, &e.Supersedes, &payload)
	if err != nil {
		return events.Event{}, err
	}
	e.AssetType = events.Asset(asset)
	e.Finality = events.Finality(finality)
	e.Payload = events.ClonePayload(payload)
	return e, nil
}

// precheck is the pure (no database) validation Append runs before any
// write. Keep it side-effect free so unit tests can exercise the exact
// persistence-boundary rules without PostgreSQL.
func precheck(e events.Event, now time.Time) error {
	if !events.KnownType(e.EventType) {
		return fmt.Errorf("%w: unknown event type %q", ErrInvalid, e.EventType)
	}
	switch e.AssetType {
	case events.Gift, events.Username, events.Number:
	default:
		return ErrInvalid
	}
	if e.SchemaVersion != 1 || e.Source == "" || e.EventTime.IsZero() || e.IngestedAt.IsZero() ||
		e.EventTime.After(e.IngestedAt) || e.IngestedAt.After(now) {
		return ErrInvalid
	}
	if e.Finality != events.Pending && e.Finality != events.Final {
		return ErrInvalid
	}
	if e.Supersedes != "" && e.Finality != events.Final {
		return ErrInvalid
	}
	return validateTypedPayload(e.EventType, e.Payload)
}

// validateTypedPayload enforces the per-family payload contract at the
// persistence boundary (security H2): bounded JSON object first, then a
// strict decode (unknown fields rejected, so unmodeled facts -- for
// example a sender identity -- are never persisted) and the payload's own
// Validate method. Event families with no typed payload struct in
// libs/events yet fall back to the bounded-JSON check; an adapter for such
// a family must add its struct and a case here before live ingestion.
func validateTypedPayload(eventType string, payload json.RawMessage) error {
	if err := events.ValidatePayload(payload); err != nil {
		return invalidPayloadError(eventType, err)
	}
	var err error
	switch eventType {
	case "catalog.original_observed":
		err = decodeTyped[events.OriginalObservedPayload](payload)
	case "catalog.collection_added":
		err = decodeTyped[events.CollectionAddedPayload](payload)
	case "catalog.supply_changed":
		err = decodeTyped[events.SupplyChangedPayload](payload)
	case "item.minted":
		err = decodeTyped[events.ItemMintedPayload](payload)
	case "item.owner_changed":
		err = decodeTyped[events.OwnerChangedPayload](payload)
	case "item.custody_changed":
		err = decodeTyped[events.CustodyChangedPayload](payload)
	case "listing.created":
		err = decodeTyped[events.ListingCreatedPayload](payload)
	case "listing.price_changed":
		err = decodeTyped[events.ListingPriceChangedPayload](payload)
	case "listing.removed":
		err = decodeTyped[events.ListingRemovedPayload](payload)
	case "name.state_changed":
		err = decodeTyped[events.NameStateChangedPayload](payload)
	default:
		return nil // known type, no typed contract yet: bounded JSON only
	}
	if err != nil {
		return invalidPayloadError(eventType, err)
	}
	return nil
}

func invalidPayloadError(eventType string, cause error) error {
	return fmt.Errorf("%w: %w: %w: event type %q: %w",
		ErrInvalid, ErrInvalidPayload, events.ErrInvalidPayload, eventType, cause)
}

// decodeTyped strictly decodes payload into T and runs T.Validate.
// DisallowUnknownFields is the point: a payload carrying fields the typed
// contract does not model must be rejected, not silently persisted.
func decodeTyped[T interface{ Validate() error }](payload json.RawMessage) error {
	var decoded T
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	// Exactly one JSON value: ValidatePayload already requires json.Valid,
	// but keep the trailing-data check local to the strict decode.
	var extra json.RawMessage
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("trailing data after payload object")
		}
		return err
	}
	return decoded.Validate()
}

func mapError(err error) error {
	var perr *pq.Error
	if errors.As(err, &perr) {
		switch perr.Code {
		case "23505":
			return ErrConflict
		case "23503":
			return ErrSupersedes
		}
	}
	return err
}
