// Package eventstore is the durable PostgreSQL event log (plan section 7.7,
// migration 003). Allocation, deduplication, conflict and supersedes rules
// live in the append_event function so the Go in-memory Sequencer and the
// database cannot drift apart; this package is a thin typed caller.
package eventstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lib/pq"

	"github.com/lochin-app/lochin/libs/events"
)

var (
	ErrConflict   = errors.New("event id redelivered with different facts")
	ErrSupersedes = errors.New("invalid supersedes link")
	ErrInvalid    = errors.New("invalid event for durable append")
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

func precheck(e events.Event, now time.Time) error {
	if !events.KnownType(e.EventType) {
		return ErrInvalid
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
	return events.ValidatePayload(e.Payload)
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
