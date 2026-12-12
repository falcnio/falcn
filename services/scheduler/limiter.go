// Token-bucket start-rate limiter and failure backoff for the scheduler.
//
// Discipline (plan 6.2.2 / 6.10, Spike A baseline): one shared configured
// cap, default 1 request/s, one request in flight in the sequential sweep
// loop. The cap is a configured development limit, not a measured safe
// ceiling. On any fetch failure the limiter parks subsequent fetches with
// exponential backoff; a provider flood-wait (Toncenter 429 Retry-After)
// parks for the full provider wait. The scheduler never retries inside a
// sweep, so the limiter cannot turn an error into a retry storm.
package scheduler

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/lochin-app/lochin/libs/toncenter"
)

const (
	defaultMaxRPS      = 1.0
	defaultBaseBackoff = time.Second
	defaultMaxBackoff  = 5 * time.Minute
	// maxFloodPark caps a single provider Retry-After park at 24h. The full
	// provider wait is respected below the cap; a wait above the cap is a
	// provider/protocol anomaly and still fails the current sweep closed.
	maxFloodPark = 24 * time.Hour
)

// Limiter reserves start slots spaced 1/rps apart. It is safe for
// concurrent Wait calls (slots are reserved under the mutex), although the
// scheduler loop is sequential by design (one request in flight).
type Limiter struct {
	mu        sync.Mutex
	interval  time.Duration
	next      time.Time
	parkUntil time.Time
	failures  int

	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error

	baseBackoff time.Duration
	maxBackoff  time.Duration
}

// NewLimiter builds a limiter honoring rps starts per second. rps == 0
// selects the configured default of 1. Negative, NaN and infinite rates
// are rejected.
func NewLimiter(rps float64) (*Limiter, error) {
	if rps == 0 {
		rps = defaultMaxRPS
	}
	if rps < 0 || math.IsNaN(rps) || math.IsInf(rps, 0) {
		return nil, ErrInvalid
	}
	l := &Limiter{
		interval:    time.Duration(float64(time.Second) / rps),
		now:         func() time.Time { return time.Now().UTC() },
		baseBackoff: defaultBaseBackoff,
		maxBackoff:  defaultMaxBackoff,
	}
	if l.interval <= 0 {
		l.interval = time.Nanosecond
	}
	l.sleep = func(ctx context.Context, d time.Duration) error {
		if d <= 0 {
			return ctx.Err()
		}
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	}
	return l, nil
}

// Wait reserves the next start slot and sleeps until it, also honoring any
// active failure/flood park. A cancelled context aborts the wait; the
// reserved slot is consumed (callers abandon the fetch on error).
func (l *Limiter) Wait(ctx context.Context) error {
	if l == nil {
		return ctx.Err()
	}
	l.mu.Lock()
	now := l.now()
	slot := l.next
	if slot.Before(now) {
		slot = now
	}
	if l.parkUntil.After(slot) {
		slot = l.parkUntil
	}
	l.next = slot.Add(l.interval)
	wait := slot.Sub(now)
	l.mu.Unlock()
	if wait <= 0 {
		return ctx.Err()
	}
	return l.sleep(ctx, wait)
}

// RecordSuccess clears the consecutive-failure count after a good fetch.
func (l *Limiter) RecordSuccess() {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.failures = 0
	l.mu.Unlock()
}

// RecordFailure registers one failed fetch and parks later fetches with
// exponential backoff (base, 2*base, 4*base, ... capped). A Toncenter
// rate-limit error carrying Retry-After parks for the full provider wait
// when that is longer. It returns the park duration applied.
func (l *Limiter) RecordFailure(err error) time.Duration {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.failures++
	park := l.baseBackoff << min(l.failures-1, 30)
	if park <= 0 || park > l.maxBackoff {
		park = l.maxBackoff
	}
	var apiErr *toncenter.APIError
	if errors.As(err, &apiErr) && apiErr.RetryAfterSeconds != nil {
		wait := time.Duration(*apiErr.RetryAfterSeconds) * time.Second
		if wait > maxFloodPark {
			wait = maxFloodPark
		}
		if wait > park {
			park = wait
		}
	}
	until := l.now().Add(park)
	if until.After(l.parkUntil) {
		l.parkUntil = until
	}
	return park
}

// Failures reports the current consecutive-failure count.
func (l *Limiter) Failures() int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.failures
}
