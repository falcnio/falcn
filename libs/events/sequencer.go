package events

import (
	"bytes"
	"errors"
	"math"
	"sync"
	"time"
)

// Sequencer assigns the global event sequence (§7.7) in memory.
//
// Semantics, shared with the future durable implementation:
//   - Assignment is atomic: one lock covers the dedupe check, the supersedes
//     check and the sequence allocation, mirroring a single database
//     transaction that inserts the event and advances the watermark.
//   - Re-delivery of the same event_id with the same core facts (type, asset,
//     finality, supersedes link, payload) returns the stored event and
//     consumes no sequence number, so replays are idempotent.
//   - The same event_id with different core facts is a conflict, not a
//     duplicate: it is rejected instead of silently overwriting history.
//   - A final event may supersede only an already-sequenced pending event.
//
// This in-memory implementation proves the envelope semantics offline. It is
// not durable storage; the PostgreSQL event table and transactional allocator
// remain follow-up work (see ADR 0026).
type Sequencer struct {
	mu         sync.Mutex
	last       uint64
	byID       map[string]Event
	superseded map[string]bool
}

func NewSequencer() *Sequencer {
	return &Sequencer{byID: make(map[string]Event), superseded: make(map[string]bool)}
}

var (
	ErrDuplicateConflict    = errors.New("event id redelivered with different facts")
	ErrSupersedesUnknown    = errors.New("supersedes references an unsequenced event")
	ErrSupersedesNotPending = errors.New("only a pending event can be superseded")
	ErrSequenceExhausted    = errors.New("global event sequence exhausted")
)

// Assign sequences e, or returns the previously stored event for an exact
// re-delivery. The returned bool is true when the event was deduplicated.
func (s *Sequencer) Assign(e Event, now time.Time) (Event, bool, error) {
	if s == nil {
		return Event{}, false, errors.New("sequencer is required")
	}
	// Validate everything except sequence fields before taking state; the
	// candidate is revalidated as a whole after assignment below.
	if !validHash(e.EventID) || !KnownType(e.EventType) || ValidatePayload(e.Payload) != nil {
		return Event{}, false, ErrInvalidPayload
	}
	if e.EventTime.IsZero() || e.IngestedAt.IsZero() || e.EventTime.After(e.IngestedAt) || e.IngestedAt.After(now) {
		return Event{}, false, errors.New("invalid or future event timestamps")
	}
	if e.Supersedes != "" && (e.Finality != Final || !validHash(e.Supersedes) || e.Supersedes == e.EventID) {
		return Event{}, false, errors.New("invalid supersedes link")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if existing, ok := s.byID[e.EventID]; ok {
		if existing.EventType != e.EventType || existing.AssetType != e.AssetType ||
			existing.Finality != e.Finality || existing.Supersedes != e.Supersedes ||
			existing.SchemaVersion != e.SchemaVersion || existing.Source != e.Source ||
			!bytes.Equal(existing.Payload, e.Payload) {
			return Event{}, false, ErrDuplicateConflict
		}
		return cloneEvent(existing), true, nil
	}
	if e.Supersedes != "" {
		predecessor, ok := s.byID[e.Supersedes]
		if !ok {
			return Event{}, false, ErrSupersedesUnknown
		}
		if predecessor.Finality != Pending || s.superseded[e.Supersedes] {
			return Event{}, false, ErrSupersedesNotPending
		}
	}
	if s.last == math.MaxUint64 {
		return Event{}, false, ErrSequenceExhausted
	}
	candidate := cloneEvent(e)
	candidate.Seq = s.last + 1
	candidate.PrevSeq = s.last
	if err := candidate.Validate(now); err != nil {
		return Event{}, false, err
	}
	s.byID[candidate.EventID] = cloneEvent(candidate)
	if candidate.Supersedes != "" {
		s.superseded[candidate.Supersedes] = true
	}
	s.last = candidate.Seq
	return candidate, false, nil
}

// Lookup returns a copy of a sequenced event.
func (s *Sequencer) Lookup(eventID string) (Event, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.byID[eventID]
	return cloneEvent(stored), ok
}

// LastSeq returns the highest assigned sequence, or zero when empty.
func (s *Sequencer) LastSeq() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// Len returns the number of sequenced events.
func (s *Sequencer) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.byID)
}

func cloneEvent(e Event) Event {
	e.Payload = ClonePayload(e.Payload)
	return e
}
