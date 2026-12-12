package scheduler

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// fakeSleep records requested waits without waiting (fake clock) and
// honors an already-cancelled context like the real sleep.
type fakeSleep struct {
	waits []time.Duration
	hook  func()
}

func (f *fakeSleep) sleep(ctx context.Context, d time.Duration) error {
	f.waits = append(f.waits, d)
	if f.hook != nil {
		f.hook()
	}
	return ctx.Err()
}

func loopDeps(snapshots SnapshotSource) Deps {
	return Deps{
		Snapshots: snapshots,
		Sink:      &MemorySink{},
		Now:       func() time.Time { return testNow },
	}
}

func TestRunLoopSuccessIntervalScheduling(t *testing.T) {
	sleep := &fakeSleep{}
	passes := 0
	deps := loopDeps(SnapshotFunc(func(context.Context) (Snapshot, error) {
		passes++
		return Snapshot{}, nil
	}))
	err := RunLoop(context.Background(), Config{LoopInterval: 7 * time.Millisecond, MaxRPS: 1000}, deps, LoopOptions{
		Sleep:     sleep.sleep,
		MaxPasses: 3,
		OnPass: func(_ Report, passErr error) {
			if passErr != nil {
				t.Errorf("unexpected pass error: %v", passErr)
			}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if passes != 3 {
		t.Fatalf("passes = %d, want 3", passes)
	}
	// Waits happen between passes only: no wait after the last pass.
	want := []time.Duration{7 * time.Millisecond, 7 * time.Millisecond}
	if len(sleep.waits) != len(want) {
		t.Fatalf("waits = %v, want %v", sleep.waits, want)
	}
	for i := range want {
		if sleep.waits[i] != want[i] {
			t.Fatalf("waits = %v, want %v", sleep.waits, want)
		}
	}
}

func TestRunLoopBackoffOnPassErrorsAndReset(t *testing.T) {
	// fail, fail, fail, succeed, fail with MaxPasses=5: waits must be
	// base, 2*base, cap, interval (success reset), base (restart).
	sequence := []error{
		errors.New("db down (synthetic)"),
		errors.New("db down (synthetic)"),
		errors.New("db down (synthetic)"),
		nil,
		errors.New("db down (synthetic)"),
	}
	call := 0
	deps := loopDeps(SnapshotFunc(func(context.Context) (Snapshot, error) {
		err := sequence[call]
		call++
		return Snapshot{}, err
	}))
	sleep := &fakeSleep{}
	var kinds []string
	err := RunLoop(context.Background(), Config{LoopInterval: 50 * time.Millisecond, MaxRPS: 1000}, deps, LoopOptions{
		Sleep:       sleep.sleep,
		BackoffBase: 100 * time.Millisecond,
		BackoffMax:  250 * time.Millisecond,
		MaxPasses:   5,
		OnPass: func(_ Report, passErr error) {
			kinds = append(kinds, PassErrorKind(passErr))
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantWaits := []time.Duration{
		100 * time.Millisecond, // failure 1
		200 * time.Millisecond, // failure 2
		250 * time.Millisecond, // failure 3, capped (not 400ms)
		50 * time.Millisecond,  // success: normal interval, sequence reset
		// no wait after pass 5 (MaxPasses)
	}
	if len(sleep.waits) != len(wantWaits) {
		t.Fatalf("waits = %v, want %v", sleep.waits, wantWaits)
	}
	for i := range wantWaits {
		if sleep.waits[i] != wantWaits[i] {
			t.Fatalf("waits = %v, want %v", sleep.waits, wantWaits)
		}
	}
	wantKinds := []string{"operation_failed", "operation_failed", "operation_failed", "", "operation_failed"}
	if strings.Join(kinds, ",") != strings.Join(wantKinds, ",") {
		t.Fatalf("pass kinds = %v, want %v", kinds, wantKinds)
	}
}

func TestRunLoopShutdownDuringWait(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	passes := 0
	deps := loopDeps(SnapshotFunc(func(context.Context) (Snapshot, error) {
		passes++
		return Snapshot{}, nil
	}))
	sleep := &fakeSleep{hook: cancel}
	err := RunLoop(ctx, Config{LoopInterval: time.Millisecond, MaxRPS: 1000}, deps, LoopOptions{Sleep: sleep.sleep})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if passes != 1 || len(sleep.waits) != 1 {
		t.Fatalf("passes=%d waits=%d, want 1/1 (no pass after shutdown)", passes, len(sleep.waits))
	}
}

func TestRunLoopShutdownDuringPass(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	deps := loopDeps(SnapshotFunc(func(context.Context) (Snapshot, error) {
		calls++
		if calls >= 2 {
			cancel()
		}
		return Snapshot{}, nil
	}))
	reports := 0
	sleep := &fakeSleep{}
	err := RunLoop(ctx, Config{LoopInterval: time.Millisecond, MaxRPS: 1000}, deps, LoopOptions{
		Sleep:  sleep.sleep,
		OnPass: func(Report, error) { reports++ },
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if reports < 2 {
		t.Fatalf("reports = %d, want >= 2 passes before shutdown", reports)
	}
}

func TestRunLoopValidationAndMaxPassesNil(t *testing.T) {
	deps := loopDeps(StaticSnapshot{})
	if err := RunLoop(context.Background(), Config{LoopInterval: time.Millisecond, MaxRPS: 1000}, deps, LoopOptions{BackoffBase: -time.Second}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("negative backoff err = %v, want ErrInvalid", err)
	}
	if err := RunLoop(context.Background(), Config{LoopInterval: time.Millisecond, MaxRPS: 1000}, deps, LoopOptions{BackoffBase: 2 * time.Second, BackoffMax: time.Second}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("max<base err = %v, want ErrInvalid", err)
	}
	if err := RunLoop(context.Background(), Config{LoopInterval: -time.Second}, deps, LoopOptions{Sleep: (&fakeSleep{}).sleep}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("negative interval err = %v, want ErrInvalid", err)
	}
}

func TestPassErrorKindNeverLeaksRawText(t *testing.T) {
	secret := errors.New("dial postgres://user:sekrit-password@db.internal:5432 failed")
	if kind := PassErrorKind(secret); kind != "operation_failed" || strings.Contains(kind, "sekrit") {
		t.Fatalf("kind leaked raw text: %q", kind)
	}
	cases := map[error]string{
		nil:                       "",
		context.Canceled:          "context_canceled",
		context.DeadlineExceeded:  "context_deadline",
		ErrLiveEndpointMissing:    "live_endpoint_missing",
		ErrResalePriceUnavailable: "resale_price_unavailable",
		ErrCollectionUnmapped:     "collection_unmapped",
		ErrSnapshotNotReady:       "snapshot_not_ready",
		ErrSnapshotTooLarge:       "snapshot_too_large",
		ErrDatabaseUnreachable:    "database_unreachable",
		ErrInvalid:                "invalid",
	}
	for err, want := range cases {
		if got := PassErrorKind(err); got != want {
			t.Fatalf("PassErrorKind(%v) = %q, want %q", err, got, want)
		}
	}
}
