package fxingest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

type fakeWriter struct {
	batches [][]Tick
	result  InsertResult
	err     error
}

func (w *fakeWriter) InsertTicks(_ context.Context, ticks []Tick) (InsertResult, error) {
	w.batches = append(w.batches, ticks)
	if w.err != nil {
		return InsertResult{}, w.err
	}
	if w.result.Attempted == 0 && len(ticks) > 0 {
		return InsertResult{Attempted: len(ticks), Written: len(ticks)}, nil
	}
	return w.result, nil
}

func twoFeedTicks(t *testing.T) []Tick {
	t.Helper()
	return []Tick{
		mustTick(t, "GRAM", "1950000", aggT0, "feed-a"),
		mustTick(t, "GRAM", "1960000", aggT0, "feed-b"),
	}
}

func TestRunnerOnceWritesMedianCountsOnly(t *testing.T) {
	var logBuf bytes.Buffer
	writer := &fakeWriter{}
	r := &Runner{
		Source:    stubFeed{ticks: twoFeedTicks(t)},
		Aggregate: DefaultAggregateConfig(),
		Writer:    writer,
		Logger:    slog.New(slog.NewJSONHandler(&logBuf, nil)),
	}
	stats, err := r.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.Fetched != 2 || stats.Written != 1 || stats.Conflicts != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	if len(writer.batches) != 1 || len(writer.batches[0]) != 1 ||
		writer.batches[0][0].UsdMicroPerMajorUnit != "1950000" {
		t.Fatalf("batches = %+v, want one lower-median tick", writer.batches)
	}
	log := logBuf.String()
	for _, leak := range []string{"1950000", "feed-a", "feed-b"} {
		if strings.Contains(log, leak) {
			t.Fatalf("log leaked tick data %q: %s", leak, log)
		}
	}
	if !strings.Contains(log, `"written":1`) {
		t.Fatalf("log missing counts: %s", log)
	}
}

func TestRunnerDryRunPrintsWouldWriteWithoutWriter(t *testing.T) {
	var out bytes.Buffer
	r := &Runner{
		Source:    stubFeed{ticks: twoFeedTicks(t)},
		Aggregate: DefaultAggregateConfig(),
		DryRun:    true,
		DryRunOut: &out,
		Logger:    slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}
	stats, err := r.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if stats.WouldWrite != 1 || stats.Written != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	want := `{"currency":"GRAM","usd_micro_per_major_unit":"1950000","observed_at":"2026-12-12T12:00:00Z","source":"median:feed-a+feed-b"}` + "\n"
	if out.String() != want {
		t.Fatalf("dry-run out = %q, want %q", out.String(), want)
	}
	// Dry-run without an output writer is a config error, not silence.
	r.DryRunOut = nil
	if _, err := r.RunOnce(context.Background()); !errors.Is(err, ErrFeedConfig) {
		t.Fatalf("nil dry-run out err = %v", err)
	}
}

func TestRunnerSingleSourceWarningOnce(t *testing.T) {
	var logBuf bytes.Buffer
	r := &Runner{
		Source:    stubFeed{ticks: []Tick{mustTick(t, "GRAM", "1000000", aggT0, "feed-a")}},
		Aggregate: AggregateConfig{MinSources: 1, DisagreementBps: 100, OutlierBps: 500},
		Writer:    &fakeWriter{},
		Logger:    slog.New(slog.NewJSONHandler(&logBuf, nil)),
	}
	for i := 0; i < 2; i++ {
		if _, err := r.RunOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := strings.Count(logBuf.String(), "single-source mode"); n != 1 {
		t.Fatalf("single-source warnings = %d, want exactly 1: %s", n, logBuf.String())
	}
}

func TestRunnerFetchErrorAndWriterErrorPropagate(t *testing.T) {
	r := &Runner{
		Source:    stubFeed{err: errors.New("down")},
		Aggregate: DefaultAggregateConfig(),
		Writer:    &fakeWriter{},
		Logger:    slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}
	if _, err := r.RunOnce(context.Background()); err == nil {
		t.Fatal("fetch error swallowed")
	}
	r.Source = stubFeed{ticks: twoFeedTicks(t)}
	r.Writer = &fakeWriter{err: errors.New("db down")}
	if _, err := r.RunOnce(context.Background()); err == nil {
		t.Fatal("writer error swallowed")
	}
	// No source / no writer outside dry-run are config errors.
	r2 := &Runner{Aggregate: DefaultAggregateConfig()}
	if _, err := r2.RunOnce(context.Background()); !errors.Is(err, ErrFeedConfig) {
		t.Fatalf("empty runner err = %v", err)
	}
}

func TestNormalizeIntervalClampsToPlanCadence(t *testing.T) {
	for _, tc := range []struct{ in, want time.Duration }{
		{0, time.Second},
		{100 * time.Millisecond, time.Second},
		{time.Second, time.Second},
		{5 * time.Second, 5 * time.Second},
	} {
		if got := NormalizeInterval(tc.in); got != tc.want {
			t.Fatalf("NormalizeInterval(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

type cancelAfterFetch struct {
	ticks  []Tick
	cancel context.CancelFunc
}

func (c *cancelAfterFetch) Fetch(ctx context.Context) ([]Tick, error) {
	c.cancel()
	return c.ticks, nil
}

func TestRunnerLoopGracefulShutdownAfterFirstCycle(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	writer := &fakeWriter{}
	r := &Runner{
		Source:    &cancelAfterFetch{ticks: twoFeedTicks(t), cancel: cancel},
		Aggregate: DefaultAggregateConfig(),
		Writer:    writer,
		Logger:    slog.New(slog.NewJSONHandler(io.Discard, nil)),
	}
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx, 100*time.Millisecond) }() // clamped to 1s internally
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run err = %v, want nil on graceful shutdown", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop after context cancel")
	}
	if len(writer.batches) == 0 {
		t.Fatal("loop never ran a cycle")
	}
}

func TestRunnerLoopContinuesAfterCycleFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var logBuf bytes.Buffer
	flaky := &flakyFeed{t: t, cancel: cancel}
	r := &Runner{
		Source:    flaky,
		Aggregate: DefaultAggregateConfig(),
		Writer:    &fakeWriter{},
		Logger:    slog.New(slog.NewJSONHandler(&logBuf, nil)),
	}
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx, time.Second) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run err = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("loop did not finish two cycles (fail then success) and stop")
	}
	if !strings.Contains(logBuf.String(), "cycle failed") {
		t.Fatalf("loop did not log the failed cycle: %s", logBuf.String())
	}
}

// flakyFeed fails the first Fetch, succeeds the second, then cancels
// the loop context so Run returns after that cycle.
type flakyFeed struct {
	t      *testing.T
	calls  int
	cancel context.CancelFunc
}

func (f *flakyFeed) Fetch(ctx context.Context) ([]Tick, error) {
	f.calls++
	switch f.calls {
	case 1:
		return nil, errors.New("transient")
	case 2:
		f.cancel()
		return twoFeedTicks(f.t), nil
	default:
		return nil, errors.New("unexpected extra cycle")
	}
}
