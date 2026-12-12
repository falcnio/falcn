package scheduler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/lochin-app/lochin/libs/completeness"
	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/eventstore"
	"github.com/lochin-app/lochin/libs/normalize"
	"github.com/lochin-app/lochin/libs/sources"
)

// fakeAppender mirrors eventstore.Append semantics needed here: sequences
// new ids, deduplicates exact re-deliveries, and can be told to reject
// specific event ids with a configured error.
type fakeAppender struct {
	seq    uint64
	stored map[string]events.Event
	fail   map[string]error
	calls  []string
	onCall func(id string)
}

func newFakeAppender() *fakeAppender {
	return &fakeAppender{stored: map[string]events.Event{}, fail: map[string]error{}}
}

func (f *fakeAppender) Append(_ context.Context, e events.Event, _ time.Time) (events.Event, bool, error) {
	f.calls = append(f.calls, e.EventID)
	if f.onCall != nil {
		f.onCall(e.EventID)
	}
	if err, ok := f.fail[e.EventID]; ok {
		return events.Event{}, false, err
	}
	if stored, ok := f.stored[e.EventID]; ok {
		return stored, true, nil
	}
	f.seq++
	stored := e
	stored.Seq = f.seq
	stored.PrevSeq = f.seq - 1
	f.stored[e.EventID] = stored
	return stored, false, nil
}

func listingCreatedEvent(t *testing.T, num uint32, price string) events.Event {
	t.Helper()
	ev, err := normalize.ListingCreated(tgListing(num, price), testNow)
	if err != nil {
		t.Fatal(err)
	}
	return ev
}

func TestDBSinkBatchContinuesAfterRejectionAndDedupes(t *testing.T) {
	app := newFakeAppender()
	sink, err := NewDBEventSink(app, DBSinkConfig{BatchSize: 2, Now: func() time.Time { return testNow }})
	if err != nil {
		t.Fatal(err)
	}
	valid1 := listingCreatedEvent(t, 1, "100")
	valid2 := listingCreatedEvent(t, 2, "200")
	invalid := valid2
	invalid2, err := events.ID("telegram", "sink-test-invalid")
	if err != nil {
		t.Fatal(err)
	}
	invalid.EventID = invalid2
	app.fail[invalid.EventID] = fmt.Errorf("%w: %w", eventstore.ErrInvalidPayload, errors.New("simulated typed rejection"))

	result, err := sink.EmitBatch(context.Background(), []events.Event{valid1, invalid, valid2, valid1})
	if err != nil {
		t.Fatal(err)
	}
	// invalid sits in the first group of 2; valid2 (second group) and the
	// duplicate of valid1 are still attempted: rejection never aborts.
	if len(app.calls) != 4 {
		t.Fatalf("appender calls = %d, want 4 attempted: %v", len(app.calls), app.calls)
	}
	if result.Emitted != 3 || result.Deduped != 1 || result.Rejected != 1 {
		t.Fatalf("result = %+v, want emitted=3 deduped=1 rejected=1", result)
	}
	if len(result.Errors) != 1 || result.Errors[0].EventType != "listing.created" ||
		result.Errors[0].Kind != "invalid_payload" || result.Errors[0].Count != 1 {
		t.Fatalf("errors = %+v", result.Errors)
	}
	if len(result.Rejections) != 1 || result.Rejections[0].EventID != invalid.EventID {
		t.Fatalf("rejections = %+v", result.Rejections)
	}
	stats := sink.Stats()
	if stats.Emitted != 3 || stats.Deduped != 1 || stats.Rejected != 1 ||
		len(stats.ByType) != 1 || stats.ByType[0].Emitted != 3 || stats.ByType[0].Rejected != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func TestDBSinkEmitSingleSurfacesTypedError(t *testing.T) {
	app := newFakeAppender()
	sink, err := NewDBEventSink(app, DBSinkConfig{Now: func() time.Time { return testNow }})
	if err != nil {
		t.Fatal(err)
	}
	ev := listingCreatedEvent(t, 3, "300")
	app.fail[ev.EventID] = eventstore.ErrInvalidPayload
	if err := sink.Emit(context.Background(), ev); !errors.Is(err, eventstore.ErrInvalidPayload) {
		t.Fatalf("err = %v, want ErrInvalidPayload", err)
	}
	if got := sink.Stats(); got.Rejected != 1 || got.Errors[0].Kind != "invalid_payload" {
		t.Fatalf("stats = %+v", got)
	}
}

func TestDBSinkConfigFailsClosed(t *testing.T) {
	if _, err := NewDBEventSink(nil, DBSinkConfig{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil appender err = %v", err)
	}
	app := newFakeAppender()
	for _, size := range []int{-1, MaxSinkBatchSize + 1} {
		if _, err := NewDBEventSink(app, DBSinkConfig{BatchSize: size}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("batch %d err = %v, want ErrInvalid", size, err)
		}
	}
	if _, err := NewDBEventSinkForDB(nil, DBSinkConfig{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil db err = %v", err)
	}
}

func TestDBSinkFromEnvRequiresDSN(t *testing.T) {
	t.Setenv("LOCHIN_DATABASE_URL", "")
	if _, err := NewDBEventSinkFromEnv(context.Background(), DBSinkConfig{}); !errors.Is(err, ErrDatabaseConfig) {
		t.Fatalf("err = %v, want ErrDatabaseConfig", err)
	}
	if _, err := DSNFromEnv(func(string) string { return "  " }); !errors.Is(err, ErrDatabaseConfig) {
		t.Fatalf("blank err = %v, want ErrDatabaseConfig", err)
	}
	dsn, err := DSNFromEnv(func(name string) string {
		if name != "LOCHIN_DATABASE_URL" {
			t.Fatalf("lookup name = %q", name)
		}
		return "postgres://example/db"
	})
	if err != nil || dsn != "postgres://example/db" {
		t.Fatalf("dsn=%q err=%v", dsn, err)
	}
}

func TestOpenDBInvalidDSNFailsWithoutLeakingDSN(t *testing.T) {
	// Malformed bracketed host: the ping fails at parse time, no network.
	dsn := "postgres://user:sekrit-password@[::1/db"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := OpenDB(ctx, dsn)
	if !errors.Is(err, ErrDatabaseUnreachable) {
		t.Fatalf("err = %v, want ErrDatabaseUnreachable", err)
	}
	if strings.Contains(err.Error(), "sekrit-password") || strings.Contains(err.Error(), "::1") {
		t.Fatalf("error leaked DSN details: %v", err)
	}
}

func TestDBSinkLogsCarryNoPayload(t *testing.T) {
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	app := newFakeAppender()
	sink, err := NewDBEventSink(app, DBSinkConfig{
		BatchSize: 10, Logger: logger, Now: func() time.Time { return testNow },
	})
	if err != nil {
		t.Fatal(err)
	}
	bad := listingCreatedEvent(t, 9, "999")
	// The driver-style error text carries a would-be payload fragment; it
	// must never reach the log. Only kind/type/id may appear.
	app.fail[bad.EventID] = fmt.Errorf("%w: sender=SECRET-ALICE price=999", eventstore.ErrInvalidPayload)
	if _, err := sink.EmitBatch(context.Background(), []events.Event{bad}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, "SECRET-ALICE") || strings.Contains(out, "sender=") {
		t.Fatalf("log leaked error/payload text: %s", out)
	}
	if !strings.Contains(out, "invalid_payload") || !strings.Contains(out, "listing.created") || !strings.Contains(out, bad.EventID) {
		t.Fatalf("log missing safe fields (kind/type/id): %s", out)
	}
}

func TestDBSinkBatchContextAbortCountsNothingUnattempted(t *testing.T) {
	app := newFakeAppender()
	sink, err := NewDBEventSink(app, DBSinkConfig{Now: func() time.Time { return testNow }})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err := sink.EmitBatch(ctx, []events.Event{listingCreatedEvent(t, 1, "100")})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if result.Emitted != 0 || result.Rejected != 0 || len(app.calls) != 0 {
		t.Fatalf("result=%+v calls=%v", result, app.calls)
	}
}

// TestSweepSinkRejectionReportedPerTypeAndSweepContinues drives a full
// replay sweep through a plain (non-batch) sink that rejects exactly the
// listing.removed event. The events after it in diff order are still
// emitted, the task is failed (not silently ok), and both the task and
// the pass report carry the per-type sink error accounting.
func TestSweepSinkRejectionReportedPerTypeAndSweepContinues(t *testing.T) {
	previous := []sources.Listing{tgListing(1, "100"), tgListing(2, "200"), tgListing(3, "300")}
	stream := []sources.Listing{tgListing(2, "250"), tgListing(4, "400"), tgListing(1, "100")}
	src, err := NewReplaySource(stream)
	if err != nil {
		t.Fatal(err)
	}
	mem := &MemorySink{}
	sink := SinkFunc(func(ctx context.Context, ev events.Event) error {
		if ev.EventType == "listing.removed" {
			return fmt.Errorf("%w: simulated typed rejection", eventstore.ErrInvalidPayload)
		}
		return mem.Emit(ctx, ev)
	})
	lim, _ := fakeClockLim(t, 1000)
	deps := Deps{
		Snapshots: StaticSnapshot{Value: Snapshot{
			Collections: []completeness.Collection{
				{GiftID: tgGiftID, SlugPrefix: strp("FixtureBloom"), Issued: u32p(4), KnownNums: []uint32{1, 2, 3}},
			},
			PreviousTelegram: map[string][]sources.Listing{tgGiftID: previous},
		}},
		Telegram: src, Sink: sink, Limiter: lim,
		Now: func() time.Time { return testNow },
	}
	report, err := SweepOnce(context.Background(), Config{PageSize: 2, MaxRPS: 1000}, deps)
	if err != nil {
		t.Fatal(err)
	}
	// Diff order is price_changed, removed, created: created arriving in
	// the memory sink proves the sweep continued past the rejection.
	got := eventTypes(mem.Events())
	if strings.Join(got, ",") != "listing.price_changed,listing.created" {
		t.Fatalf("emitted = %v", got)
	}
	if len(report.Tasks) != 1 {
		t.Fatalf("tasks = %+v", report.Tasks)
	}
	task := report.Tasks[0]
	if task.Status != "failed" || task.Events != 2 || task.SinkRejected != 1 {
		t.Fatalf("task = %+v", task)
	}
	if len(task.SinkErrors) != 1 || task.SinkErrors[0].EventType != "listing.removed" ||
		task.SinkErrors[0].Kind != "invalid_payload" || task.SinkErrors[0].Count != 1 {
		t.Fatalf("task sink errors = %+v", task.SinkErrors)
	}
	if report.EventsEmitted != 2 || report.SinkRejected != 1 || len(report.SinkErrors) != 1 ||
		report.SinkErrors[0].EventType != "listing.removed" {
		t.Fatalf("report sink accounting = emitted %d rejected %d errors %+v",
			report.EventsEmitted, report.SinkRejected, report.SinkErrors)
	}
	if strings.Contains(task.Error, "sender") || !strings.Contains(task.Error, "sink rejected 1 of 3") {
		t.Fatalf("task error must be a safe count summary, got %q", task.Error)
	}
}

// rejectingAppender delegates to a fakeAppender but rejects one event
// type with a typed-invalid error, mimicking eventstore's persistence
// boundary for an untyped/invalid family payload.
type rejectingAppender struct {
	inner     *fakeAppender
	eventType string
}

func (r rejectingAppender) Append(ctx context.Context, e events.Event, now time.Time) (events.Event, bool, error) {
	if e.EventType == r.eventType {
		return events.Event{}, false, fmt.Errorf("%w", eventstore.ErrInvalidPayload)
	}
	return r.inner.Append(ctx, e, now)
}

// TestSweepWithDBSinkBatchPath proves SweepOnce uses the batch path when
// the sink offers it: the same rejected-removed scenario through
// DBEventSink+fake appender, with accounting flowing to the report.
func TestSweepWithDBSinkBatchPath(t *testing.T) {
	previous := []sources.Listing{tgListing(1, "100"), tgListing(2, "200"), tgListing(3, "300")}
	stream := []sources.Listing{tgListing(2, "250"), tgListing(4, "400"), tgListing(1, "100")}
	src, err := NewReplaySource(stream)
	if err != nil {
		t.Fatal(err)
	}
	app := rejectingAppender{inner: newFakeAppender(), eventType: "listing.removed"}
	sink, err := NewDBEventSink(app, DBSinkConfig{BatchSize: 2, Now: func() time.Time { return testNow }})
	if err != nil {
		t.Fatal(err)
	}
	lim, _ := fakeClockLim(t, 1000)
	deps := Deps{
		Snapshots: StaticSnapshot{Value: Snapshot{
			PreviousTelegram: map[string][]sources.Listing{tgGiftID: previous},
		}},
		Telegram: src, Sink: sink, Limiter: lim,
		Now: func() time.Time { return testNow },
	}
	report, err := SweepOnce(context.Background(), Config{PageSize: 2, MaxRPS: 1000}, deps)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Tasks) != 1 || report.Tasks[0].SinkRejected != 1 ||
		len(report.Tasks[0].SinkErrors) != 1 || report.Tasks[0].SinkErrors[0].EventType != "listing.removed" {
		t.Fatalf("report = %+v", report)
	}
	if got := sink.Stats(); got.Emitted != 2 || got.Rejected != 1 {
		t.Fatalf("sink stats = %+v", got)
	}
}
