package projectorrunner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"
)

type applyResult struct {
	applied, skipped int
	err              error
}

type fakeApplier struct {
	results []applyResult
	calls   int
	limits  []int
}

func (f *fakeApplier) Apply(_ context.Context, limit int) (int, int, error) {
	f.calls++
	f.limits = append(f.limits, limit)
	if f.calls > len(f.results) {
		return 0, 0, nil
	}
	result := f.results[f.calls-1]
	return result.applied, result.skipped, result.err
}

type fakePeeker struct {
	infos []PendingInfo
	errs  []error
	calls int
}

func (f *fakePeeker) Peek(_ context.Context, _ int) (PendingInfo, error) {
	f.calls++
	if f.calls > len(f.infos) {
		return PendingInfo{}, nil
	}
	var err error
	if f.calls <= len(f.errs) {
		err = f.errs[f.calls-1]
	}
	return f.infos[f.calls-1], err
}

func testConfig() Config {
	return Config{
		BatchSize:      7,
		PollInterval:   40 * time.Millisecond,
		BackoffInitial: 100 * time.Millisecond,
		BackoffMax:     250 * time.Millisecond,
	}
}

func testLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

// sleepRecorder replaces the runner sleep: it records durations and
// cancels the context after cancelAfter sleeps (returning false then, as
// the real context sleep does).
type sleepRecorder struct {
	durations   []time.Duration
	cancelAfter int
	cancel      context.CancelFunc
}

func (s *sleepRecorder) sleep(ctx context.Context, d time.Duration) bool {
	s.durations = append(s.durations, d)
	if s.cancelAfter > 0 && len(s.durations) >= s.cancelAfter {
		s.cancel()
		return false
	}
	return ctx.Err() == nil
}

func newTestRunner(t *testing.T, applier Applier, peeker Peeker, cfg Config, buf *bytes.Buffer) *Runner {
	t.Helper()
	cfg.Logger = testLogger(buf)
	runner, err := NewRunner(applier, peeker, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return runner
}

func TestRunnerAppliesBatchesThenPollsWhenIdle(t *testing.T) {
	var buf bytes.Buffer
	applier := &fakeApplier{results: []applyResult{{applied: 2, skipped: 1}, {applied: 0, skipped: 0}}}
	runner := newTestRunner(t, applier, nil, testConfig(), &buf)
	ctx, cancel := context.WithCancel(context.Background())
	recorder := &sleepRecorder{cancelAfter: 1, cancel: cancel}
	runner.sleep = recorder.sleep

	if err := runner.Run(ctx); err != nil {
		t.Fatalf("Run err=%v, want nil on clean shutdown", err)
	}
	if applier.calls != 2 {
		t.Fatalf("apply calls=%d, want 2", applier.calls)
	}
	if len(recorder.durations) != 1 || recorder.durations[0] != 40*time.Millisecond {
		t.Fatalf("sleeps=%v, want one poll interval", recorder.durations)
	}
	for _, limit := range applier.limits {
		if limit != 7 {
			t.Fatalf("batch limit=%d, want configured 7", limit)
		}
	}
	logs := buf.String()
	if !strings.Contains(logs, `"applied":2`) || !strings.Contains(logs, `"skipped":1`) {
		t.Fatalf("batch counts missing from logs:\n%s", logs)
	}
	if strings.Contains(logs, "payload") {
		t.Fatalf("payload text leaked into logs:\n%s", logs)
	}
}

func TestRunnerPeekZeroSkipsApply(t *testing.T) {
	var buf bytes.Buffer
	applier := &fakeApplier{}
	peeker := &fakePeeker{infos: []PendingInfo{
		{CheckpointSeq: 10, Pending: 0, LastSeq: 10},
		{CheckpointSeq: 10, Pending: 0, LastSeq: 12},
	}}
	runner := newTestRunner(t, applier, peeker, testConfig(), &buf)
	ctx, cancel := context.WithCancel(context.Background())
	recorder := &sleepRecorder{cancelAfter: 2, cancel: cancel}
	runner.sleep = recorder.sleep

	if err := runner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if applier.calls != 0 {
		t.Fatalf("apply calls=%d, want 0 while pending=0", applier.calls)
	}
	if peeker.calls != 2 {
		t.Fatalf("peek calls=%d, want 2", peeker.calls)
	}
	if len(recorder.durations) != 2 {
		t.Fatalf("sleeps=%v, want two poll intervals", recorder.durations)
	}
}

func TestRunnerPeekErrorBacksOff(t *testing.T) {
	var buf bytes.Buffer
	applier := &fakeApplier{}
	boom := &pq.Error{Code: "08006", Message: "secret server text"}
	peeker := &fakePeeker{
		infos: []PendingInfo{{}, {CheckpointSeq: 3, Pending: 0, LastSeq: 3}},
		errs:  []error{boom},
	}
	runner := newTestRunner(t, applier, peeker, testConfig(), &buf)
	ctx, cancel := context.WithCancel(context.Background())
	recorder := &sleepRecorder{cancelAfter: 2, cancel: cancel}
	runner.sleep = recorder.sleep

	if err := runner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if len(recorder.durations) != 2 || recorder.durations[0] != 100*time.Millisecond || recorder.durations[1] != 40*time.Millisecond {
		t.Fatalf("sleeps=%v, want [backoff-initial poll]", recorder.durations)
	}
	logs := buf.String()
	if !strings.Contains(logs, "sqlstate_08006") {
		t.Fatalf("sqlstate kind missing from logs:\n%s", logs)
	}
	if strings.Contains(logs, "secret server text") {
		t.Fatalf("raw server error text leaked into logs:\n%s", logs)
	}
}

func TestRunnerBackoffDoublesCapsAndResetsAfterSuccess(t *testing.T) {
	var buf bytes.Buffer
	boom := errors.New("boom")
	applier := &fakeApplier{results: []applyResult{
		{err: boom},
		{err: boom},
		{applied: 1},
		{err: boom},
	}}
	runner := newTestRunner(t, applier, nil, testConfig(), &buf)
	ctx, cancel := context.WithCancel(context.Background())
	recorder := &sleepRecorder{cancelAfter: 3, cancel: cancel}
	runner.sleep = recorder.sleep

	if err := runner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	want := []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 100 * time.Millisecond}
	if len(recorder.durations) != len(want) {
		t.Fatalf("sleeps=%v, want %v", recorder.durations, want)
	}
	for i := range want {
		if recorder.durations[i] != want[i] {
			t.Fatalf("sleep[%d]=%v, want %v (all %v)", i, recorder.durations[i], want[i], recorder.durations)
		}
	}
}

func TestNextBackoffCapsAtMax(t *testing.T) {
	cfg := testConfig()
	if got := nextBackoff(200*time.Millisecond, cfg); got != 250*time.Millisecond {
		t.Fatalf("nextBackoff(200ms)=%v, want capped 250ms", got)
	}
	if got := nextBackoff(10*time.Millisecond, cfg); got != 100*time.Millisecond {
		t.Fatalf("nextBackoff(10ms)=%v, want floor 100ms", got)
	}
}

func TestErrorKindClassification(t *testing.T) {
	sentinel := fmt.Errorf("payload SECRET_SENTINEL here: %w", &pq.Error{Code: "23505", Message: "SECRET_SENTINEL"})
	kind := ErrorKind(sentinel)
	if kind != "sqlstate_23505" {
		t.Fatalf("ErrorKind=%q, want sqlstate_23505", kind)
	}
	if strings.Contains(kind, "SECRET") {
		t.Fatalf("ErrorKind leaked error text: %q", kind)
	}
	if got := ErrorKind(context.Canceled); got != "context" {
		t.Fatalf("ErrorKind(canceled)=%q", got)
	}
	if got := ErrorKind(errors.New("plain")); got != "operation_failed" {
		t.Fatalf("ErrorKind(plain)=%q", got)
	}
}

func TestConfigFromLookupDefaultsOverridesAndFailures(t *testing.T) {
	lookup := func(vars map[string]string) func(string) string {
		return func(key string) string { return vars[key] }
	}
	cfg, err := ConfigFromLookup(lookup(map[string]string{"LOCHIN_DATABASE_URL": "postgres://example.invalid/db"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BatchSize != DefaultBatchSize || cfg.PollInterval != DefaultPollInterval ||
		cfg.BackoffInitial != DefaultBackoffInitial || cfg.BackoffMax != DefaultBackoffMax {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
	if err := cfg.Validate(true); err != nil {
		t.Fatalf("Validate(true) with DSN: %v", err)
	}

	cfg, err = ConfigFromLookup(lookup(map[string]string{
		"LOCHIN_PROJECTOR_BATCH_SIZE":      "42",
		"LOCHIN_PROJECTOR_POLL_INTERVAL":   "250ms",
		"LOCHIN_PROJECTOR_BACKOFF_INITIAL": "1s",
		"LOCHIN_PROJECTOR_BACKOFF_MAX":     "2s",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BatchSize != 42 || cfg.PollInterval != 250*time.Millisecond || cfg.BackoffInitial != time.Second || cfg.BackoffMax != 2*time.Second {
		t.Fatalf("overrides not applied: %+v", cfg)
	}
	// Missing DSN must fail the DB-requiring validation loudly.
	if err := cfg.Validate(true); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Validate(true) without DSN err=%v, want ErrInvalid", err)
	}

	for name, vars := range map[string]map[string]string{
		"batch not a number":  {"LOCHIN_PROJECTOR_BATCH_SIZE": "many"},
		"batch zero":          {"LOCHIN_PROJECTOR_BATCH_SIZE": "0"},
		"batch over max":      {"LOCHIN_PROJECTOR_BATCH_SIZE": "999999"},
		"poll not a duration": {"LOCHIN_PROJECTOR_POLL_INTERVAL": "soon"},
		"backoff max too low": {"LOCHIN_PROJECTOR_BACKOFF_INITIAL": "5s", "LOCHIN_PROJECTOR_BACKOFF_MAX": "1s"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ConfigFromLookup(lookup(vars)); !errors.Is(err, ErrInvalid) {
				t.Fatalf("err=%v, want ErrInvalid", err)
			}
		})
	}
}

func TestNewRunnerRejectsInvalidInputs(t *testing.T) {
	if _, err := NewRunner(nil, nil, testConfig()); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil applier err=%v", err)
	}
	cfg := testConfig()
	cfg.BatchSize = 0
	if _, err := NewRunner(&fakeApplier{}, nil, cfg); !errors.Is(err, ErrInvalid) {
		t.Fatalf("zero batch err=%v", err)
	}
	if _, err := NewDBPeeker(nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil db peeker err=%v", err)
	}
}

func TestApplyUntilDrainedTotalsAndError(t *testing.T) {
	applier := &fakeApplier{results: []applyResult{{applied: 5, skipped: 1}, {applied: 3}, {applied: 0}}}
	applied, skipped, err := ApplyUntilDrained(context.Background(), applier, 9)
	if err != nil || applied != 8 || skipped != 1 {
		t.Fatalf("applied=%d skipped=%d err=%v, want 8/1/nil", applied, skipped, err)
	}
	if applier.calls != 3 {
		t.Fatalf("calls=%d, want 3 (final empty batch)", applier.calls)
	}

	boom := errors.New("boom")
	failing := &fakeApplier{results: []applyResult{{applied: 2, skipped: 1}, {err: boom}}}
	applied, skipped, err = ApplyUntilDrained(context.Background(), failing, 9)
	if !errors.Is(err, boom) || applied != 2 || skipped != 1 {
		t.Fatalf("partial applied=%d skipped=%d err=%v, want 2/1/boom", applied, skipped, err)
	}

	if _, _, err := ApplyUntilDrained(context.Background(), nil, 9); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nil applier err=%v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := ApplyUntilDrained(ctx, &fakeApplier{}, 9); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ctx err=%v, want context.Canceled", err)
	}
}

func TestRunnerRealSleepHonorsCancellationPromptly(t *testing.T) {
	var buf bytes.Buffer
	cfg := testConfig()
	cfg.PollInterval = time.Hour
	runner := newTestRunner(t, &fakeApplier{}, &fakePeeker{infos: []PendingInfo{{Pending: 0}}}, cfg, &buf)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	if err := runner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("Run took %v despite cancellation during poll sleep", elapsed)
	}
}

func TestPendingInfoLag(t *testing.T) {
	if lag := (PendingInfo{CheckpointSeq: 10, LastSeq: 25}).Lag(); lag != 15 {
		t.Fatalf("lag=%d, want 15", lag)
	}
	if lag := (PendingInfo{CheckpointSeq: 25, LastSeq: 10}).Lag(); lag != 0 {
		t.Fatalf("underflow lag=%d, want 0", lag)
	}
}
