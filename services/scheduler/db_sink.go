package scheduler

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/eventstore"
)

// DefaultSinkBatchSize bounds one EmitBatch group. MaxSinkBatchSize is the
// hard ceiling a DBSinkConfig may request.
const (
	DefaultSinkBatchSize = 100
	MaxSinkBatchSize     = 500
)

// EventAppender mirrors libs/eventstore.Store.Append exactly: sequence e
// (Seq must be zero) or return the stored event for an exact re-delivery.
// Production wiring passes the real eventstore.Store; unit tests pass a fake
// through the same seam.
type EventAppender interface {
	Append(ctx context.Context, e events.Event, now time.Time) (events.Event, bool, error)
}

var _ EventAppender = (*eventstore.Store)(nil)

// BatchEventSink is the optional batched form of EventSink. Sinks that
// implement it receive a whole task's events at once and process them in
// bounded groups; per-event rejections are reported inside the result
// instead of aborting the remaining events. A non-nil returned error means
// the batch itself aborted (context or configuration) and the counts cover
// only events attempted before the abort.
type BatchEventSink interface {
	EventSink
	EmitBatch(ctx context.Context, batch []events.Event) (SinkBatchResult, error)
}

// SinkErrorCount aggregates rejections by event type and safe error kind.
// Kind values are listed on SinkErrorKind.
type SinkErrorCount struct {
	EventType string `json:"event_type"`
	Kind      string `json:"kind"`
	Count     int    `json:"count"`
}

// SinkRejection identifies one rejected event by type and id (a hash, not
// payload content) plus its safe kind.
type SinkRejection struct {
	EventType string `json:"event_type"`
	EventID   string `json:"event_id"`
	Kind      string `json:"kind"`
}

// SinkBatchResult is the outcome of one EmitBatch call. Emitted counts every
// successful append including deduplicated re-deliveries; Deduped is the
// subset eventstore recognised as exact re-deliveries.
type SinkBatchResult struct {
	Emitted    int              `json:"emitted"`
	Deduped    int              `json:"deduped"`
	Rejected   int              `json:"rejected"`
	Errors     []SinkErrorCount `json:"errors,omitempty"`
	Rejections []SinkRejection  `json:"rejections,omitempty"`
}

// SinkTypeCount is the cumulative per-event-type tally in SinkStats.
type SinkTypeCount struct {
	EventType string `json:"event_type"`
	Emitted   int    `json:"emitted"`
	Deduped   int    `json:"deduped"`
	Rejected  int    `json:"rejected"`
}

// SinkStats is a cumulative, payload-free snapshot of a DBEventSink.
type SinkStats struct {
	Emitted  int              `json:"emitted"`
	Deduped  int              `json:"deduped"`
	Rejected int              `json:"rejected"`
	ByType   []SinkTypeCount  `json:"by_type,omitempty"`
	Errors   []SinkErrorCount `json:"errors,omitempty"`
}

// SinkErrorKind reduces an append/Emit error to a log-safe token. It never
// embeds the underlying error text, which for typed-payload failures can
// describe payload contents. The check order matters: a typed-invalid error
// from eventstore wraps ErrInvalid as well.
func SinkErrorKind(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled):
		return "context_canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "context_deadline"
	case errors.Is(err, eventstore.ErrInvalidPayload) || errors.Is(err, events.ErrInvalidPayload):
		return "invalid_payload"
	case errors.Is(err, eventstore.ErrConflict):
		return "conflict"
	case errors.Is(err, eventstore.ErrSupersedes):
		return "invalid_supersedes"
	case errors.Is(err, eventstore.ErrInvalid):
		return "invalid_event"
	default:
		return "operation_failed"
	}
}

// mergeSinkErrorCounts folds src into dst keyed by (event type, kind) and
// returns the merged slice sorted by type then kind.
func mergeSinkErrorCounts(dst, src []SinkErrorCount) []SinkErrorCount {
	index := make(map[[2]string]int, len(dst))
	out := append([]SinkErrorCount(nil), dst...)
	for i, c := range out {
		index[[2]string{c.EventType, c.Kind}] = i
	}
	for _, c := range src {
		key := [2]string{c.EventType, c.Kind}
		if i, ok := index[key]; ok {
			out[i].Count += c.Count
		} else {
			index[key] = len(out)
			out = append(out, c)
		}
	}
	sortSinkErrorCounts(out)
	return out
}

func sortSinkErrorCounts(counts []SinkErrorCount) {
	sort.Slice(counts, func(i, j int) bool {
		if counts[i].EventType != counts[j].EventType {
			return counts[i].EventType < counts[j].EventType
		}
		return counts[i].Kind < counts[j].Kind
	})
}

// DBSinkConfig configures a DBEventSink.
type DBSinkConfig struct {
	// BatchSize bounds events per EmitBatch group (0 = default 100;
	// must be 1..MaxSinkBatchSize after defaulting).
	BatchSize int
	// Now supplies the append watermark (Append rejects events ingested
	// after it). Nil means time.Now().UTC per call.
	Now func() time.Time
	// Logger, when set, receives per-group summaries and per-rejection
	// lines carrying counts, event types, event ids and kinds only —
	// never payload contents or raw error text. Nil disables logging.
	Logger *slog.Logger
}

// Validate checks the bounded settings without touching a database.
func (c DBSinkConfig) Validate() error {
	if c.BatchSize < 0 || c.BatchSize > MaxSinkBatchSize {
		return ErrInvalid
	}
	return nil
}

func (c DBSinkConfig) withDefaults() DBSinkConfig {
	out := c
	if out.BatchSize == 0 {
		out.BatchSize = DefaultSinkBatchSize
	}
	if out.Now == nil {
		out.Now = func() time.Time { return time.Now().UTC() }
	}
	return out
}

// DBEventSink is the durable EventSink: every event goes through
// eventstore.Append, so per-family typed-payload validation happens at the
// persistence boundary and exact re-deliveries deduplicate there.
//
// Batching, honestly: eventstore exposes no multi-append transaction (each
// Append commits its own transaction), so EmitBatch groups work into
// bounded chunks for accounting and logging, but durability granularity
// remains one Append per event. A group is not atomic: events before a
// rejection stay appended, the rejected event is counted and reported, and
// the remaining events in the batch are still attempted. Context abort is
// the only path that stops a batch early, and unattempted events are then
// not counted as rejected.
type DBEventSink struct {
	app       EventAppender
	batchSize int
	now       func() time.Time
	logger    *slog.Logger
	owned     *eventstore.Store // non-nil only for FromDSN/FromEnv constructors

	mu        sync.Mutex
	byType    map[string]*SinkTypeCount
	errCounts map[[2]string]int
	emitted   int
	deduped   int
	rejected  int
}

var (
	_ EventSink      = (*DBEventSink)(nil)
	_ BatchEventSink = (*DBEventSink)(nil)
)

// NewDBEventSink builds a DBEventSink over an appender seam. Production
// wiring passes a real eventstore.Store (see NewDBEventSinkForDB).
func NewDBEventSink(app EventAppender, cfg DBSinkConfig) (*DBEventSink, error) {
	if app == nil {
		return nil, ErrInvalid
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cfg = cfg.withDefaults()
	return &DBEventSink{
		app:       app,
		batchSize: cfg.BatchSize,
		now:       cfg.Now,
		logger:    cfg.Logger,
		byType:    map[string]*SinkTypeCount{},
		errCounts: map[[2]string]int{},
	}, nil
}

// NewDBEventSinkForDB builds a DBEventSink on the real eventstore backed by
// an already-open shared *sql.DB (the cmd/scheduler wiring path, so the
// snapshot loader and the sink share one bounded pool).
func NewDBEventSinkForDB(db *sql.DB, cfg DBSinkConfig) (*DBEventSink, error) {
	if db == nil {
		return nil, ErrInvalid
	}
	store, err := eventstore.New(db)
	if err != nil {
		return nil, err
	}
	return NewDBEventSink(store, cfg)
}

// NewDBEventSinkFromDSN opens its own store from dsn (fail loud on a blank
// or unreachable DSN) and takes ownership of it; call Close when done.
func NewDBEventSinkFromDSN(ctx context.Context, dsn string, cfg DBSinkConfig) (*DBEventSink, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	db, err := OpenDB(ctx, dsn)
	if err != nil {
		return nil, err
	}
	store, err := eventstore.New(db)
	if err != nil {
		db.Close()
		return nil, err
	}
	sink, err := NewDBEventSink(store, cfg)
	if err != nil {
		store.Close()
		return nil, err
	}
	sink.owned = store
	return sink, nil
}

// NewDBEventSinkFromEnv is NewDBEventSinkFromDSN with the DSN read from
// LOCHIN_DATABASE_URL; unset fails loud with ErrDatabaseConfig.
func NewDBEventSinkFromEnv(ctx context.Context, cfg DBSinkConfig) (*DBEventSink, error) {
	dsn, err := DSNFromEnv(os.Getenv)
	if err != nil {
		return nil, err
	}
	return NewDBEventSinkFromDSN(ctx, dsn, cfg)
}

// Close releases the owned store when this sink opened it. For sinks built
// over a borrowed appender it is a no-op (the caller owns the appender).
func (s *DBEventSink) Close() error {
	if s == nil || s.owned == nil {
		return nil
	}
	return s.owned.Close()
}

func (s *DBEventSink) recordSuccess(eventType string, deduped bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.emitted++
	if deduped {
		s.deduped++
	}
	row := s.typeRowLocked(eventType)
	row.Emitted++
	if deduped {
		row.Deduped++
	}
}

func (s *DBEventSink) recordRejection(eventType, kind string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rejected++
	s.typeRowLocked(eventType).Rejected++
	s.errCounts[[2]string{eventType, kind}]++
}

func (s *DBEventSink) typeRowLocked(eventType string) *SinkTypeCount {
	row, ok := s.byType[eventType]
	if !ok {
		row = &SinkTypeCount{EventType: eventType}
		s.byType[eventType] = row
	}
	return row
}

// Stats returns the cumulative payload-free tallies.
func (s *DBEventSink) Stats() SinkStats {
	if s == nil {
		return SinkStats{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := SinkStats{Emitted: s.emitted, Deduped: s.deduped, Rejected: s.rejected}
	for _, row := range s.byType {
		out.ByType = append(out.ByType, *row)
	}
	sort.Slice(out.ByType, func(i, j int) bool { return out.ByType[i].EventType < out.ByType[j].EventType })
	for key, n := range s.errCounts {
		out.Errors = append(out.Errors, SinkErrorCount{EventType: key[0], Kind: key[1], Count: n})
	}
	sortSinkErrorCounts(out.Errors)
	return out
}

func (s *DBEventSink) logRejection(ev events.Event, kind string) {
	if s.logger == nil {
		return
	}
	s.logger.Warn("scheduler sink rejected event",
		"event_type", ev.EventType, "event_id", ev.EventID, "kind", kind)
}

// Emit appends one event. A typed-invalid or conflicting append returns the
// eventstore error (already counted in Stats); a context failure returns
// the context error without counting a rejection.
func (s *DBEventSink) Emit(ctx context.Context, event events.Event) error {
	if s == nil || s.app == nil {
		return ErrInvalid
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	_, deduped, err := s.app.Append(ctx, event, s.now())
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		kind := SinkErrorKind(err)
		s.recordRejection(event.EventType, kind)
		s.logRejection(event, kind)
		return err
	}
	s.recordSuccess(event.EventType, deduped)
	return nil
}

// EmitBatch appends batch in bounded groups. A rejected event is counted,
// reported in the result (per event type and kind, plus its id) and never
// aborts the remaining events; only context cancellation aborts early, in
// which case the returned error is the context error and unattempted events
// are absent from every count.
func (s *DBEventSink) EmitBatch(ctx context.Context, batch []events.Event) (SinkBatchResult, error) {
	var result SinkBatchResult
	if s == nil || s.app == nil {
		return result, ErrInvalid
	}
	errCounts := map[[2]string]int{}
	for start := 0; start < len(batch); start += s.batchSize {
		end := start + s.batchSize
		if end > len(batch) {
			end = len(batch)
		}
		groupEmitted, groupRejected := 0, 0
		for _, event := range batch[start:end] {
			if err := ctx.Err(); err != nil {
				result.Errors = flattenErrorCounts(errCounts)
				return result, err
			}
			_, deduped, err := s.app.Append(ctx, event, s.now())
			if err != nil {
				if ctxErr := ctx.Err(); ctxErr != nil {
					result.Errors = flattenErrorCounts(errCounts)
					return result, ctxErr
				}
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					result.Errors = flattenErrorCounts(errCounts)
					return result, err
				}
				kind := SinkErrorKind(err)
				result.Rejected++
				groupRejected++
				errCounts[[2]string{event.EventType, kind}]++
				result.Rejections = append(result.Rejections, SinkRejection{
					EventType: event.EventType, EventID: event.EventID, Kind: kind,
				})
				s.recordRejection(event.EventType, kind)
				s.logRejection(event, kind)
				continue
			}
			result.Emitted++
			groupEmitted++
			if deduped {
				result.Deduped++
			}
			s.recordSuccess(event.EventType, deduped)
		}
		if s.logger != nil {
			s.logger.Info("scheduler sink batch group appended",
				"emitted", groupEmitted, "rejected", groupRejected)
		}
	}
	result.Errors = flattenErrorCounts(errCounts)
	return result, nil
}

func flattenErrorCounts(m map[[2]string]int) []SinkErrorCount {
	if len(m) == 0 {
		return nil
	}
	out := make([]SinkErrorCount, 0, len(m))
	for key, n := range m {
		out = append(out, SinkErrorCount{EventType: key[0], Kind: key[1], Count: n})
	}
	sortSinkErrorCounts(out)
	return out
}
