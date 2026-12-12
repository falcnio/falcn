// Package fxingest is the FX tick writer service (plan §6.7, §7.3):
// it fetches observed FX ticks from one or more feed sources, aggregates
// them per (currency, observed_at) into a single median tick, and writes
// the aggregated ticks idempotently into fx_ticks (migration 006).
//
// Rate semantics are exactly libs/money's: UsdMicroPerMajorUnit is integer
// USD micro-dollars per ONE MAJOR unit of the tick currency, ttl/freshness
// enforcement stays in the conversion/projector layers (a tick written
// here becomes unusable by age, never silently refreshed), and missing or
// disagreeing ticks are skipped instead of being fabricated (AGENTS.md).
//
// This package is live-feed-agnostic by design: no provider is approved
// or recorded (see docs/verification/2026-12-12-phase1-fx-groundwork.md),
// so the HTTP source accepts ONLY the explicit tick-array JSON shape
// defined below. A deployed sidecar (or a future FeedSource impl) must
// adapt any real provider payload into that shape; no public FX API URL
// or payload dialect is hardcoded here.
package fxingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/lochin-app/lochin/libs/money"
)

// Tick is one observed FX rate. It is money.FxRate exactly: constructing
// one through money.NewFxRate (which every parser here does) enforces the
// canonical GRAM/STARS domain, the positive canonical-digit rate, a
// non-zero observed_at and a non-blank source.
type Tick = money.FxRate

// FeedSource fetches one snapshot of observed ticks from a single feed
// (or, for MultiFeedSource, from several feeds merged). Implementations
// must honour ctx, return ticks already validated through
// money.NewFxRate, and must not leak credentials or upstream payload
// fragments into returned errors (logs use ErrorKind tokens only).
type FeedSource interface {
	Fetch(ctx context.Context) ([]Tick, error)
}

var (
	// ErrFeedConfig marks invalid feed configuration (bad URL, missing
	// auth pair, zero feeds, ...). Messages never carry secret values.
	ErrFeedConfig = errors.New("fx feed configuration invalid")
	// ErrFeedFetch marks a fetch that produced no usable snapshot.
	ErrFeedFetch = errors.New("fx feed fetch failed")
	// ErrFeedRedirect marks a refused redirect: redirects are never
	// followed, so a 3xx means the snapshot was not the configured URL's.
	ErrFeedRedirect = errors.New("fx feed redirect refused")
	// ErrFeedStatus marks a non-200 HTTP response (body never surfaced).
	ErrFeedStatus = errors.New("fx feed non-200 status")
	// ErrFeedTooLarge marks a response (or line) over the size cap.
	ErrFeedTooLarge = errors.New("fx feed response too large")
	// ErrFeedInvalid marks a malformed payload or tick element.
	ErrFeedInvalid = errors.New("fx feed payload invalid")
	// ErrFeedTimeout marks a fetch exceeding its deadline.
	ErrFeedTimeout = errors.New("fx feed timeout")
	// ErrAggregateConfig marks invalid aggregation configuration.
	ErrAggregateConfig = errors.New("fx aggregation configuration invalid")
)

// ErrorKind reduces an error to a fixed log-safe token. It never returns
// error text, URLs, DSNs or payload fragments.
func ErrorKind(err error) string {
	switch {
	case err == nil:
		return "none"
	case errors.Is(err, ErrDatabaseConfig):
		return "database_config"
	case errors.Is(err, ErrDatabaseUnreachable):
		return "database_unreachable"
	case errors.Is(err, ErrFeedConfig):
		return "feed_config"
	case errors.Is(err, ErrFeedRedirect):
		return "feed_redirect"
	case errors.Is(err, ErrFeedStatus):
		return "feed_status"
	case errors.Is(err, ErrFeedTooLarge):
		return "feed_too_large"
	case errors.Is(err, ErrFeedInvalid):
		return "feed_invalid"
	case errors.Is(err, ErrFeedTimeout):
		return "feed_timeout"
	case errors.Is(err, ErrFeedFetch):
		return "feed_fetch"
	case errors.Is(err, ErrAggregateConfig):
		return "aggregate_config"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "internal"
	}
}

// tickWire is the one explicit feed payload shape, for both the
// JSON-lines file feed (one object per line) and the HTTP feed (a JSON
// array of objects). The rate is a JSON string of canonical digits
// (JSON numbers are rejected by the string field), observed_at is
// RFC 3339, and source is a short slug identifying the reporting feed.
//
//	{"currency":"GRAM","usd_micro_per_major_unit":"1950000",
//	 "observed_at":"2026-12-12T12:00:00Z","source":"feed-a"}
type tickWire struct {
	Currency             string `json:"currency"`
	UsdMicroPerMajorUnit string `json:"usd_micro_per_major_unit"`
	ObservedAt           string `json:"observed_at"`
	Source               string `json:"source"`
}

// maxSourceLen bounds a feed slug. Combined with the slug charset below
// it keeps the aggregated "median:a+b" provenance label unambiguous and
// bounded.
const maxSourceLen = 128

func validSourceSlug(s string) bool {
	if s == "" || len(s) > maxSourceLen || s != strings.TrimSpace(s) {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-' || r == '_' || r == '.' || r == ':':
		default:
			return false
		}
	}
	return true
}

// normalizeObservedAt puts an instant in the storage domain: UTC at
// PostgreSQL timestamptz (microsecond) resolution. Aggregation buckets
// on this normalized instant, so two feeds reporting the same instant in
// different timezones (or differing only below microsecond resolution,
// which fx_ticks cannot store) land in the same bucket; instants that
// differ at or above a microsecond never merge.
func normalizeObservedAt(t time.Time) time.Time {
	return t.UTC().Truncate(time.Microsecond)
}

func wireToTick(w tickWire) (Tick, error) {
	if !validSourceSlug(w.Source) {
		return Tick{}, fmt.Errorf("%w: bad source slug", ErrFeedInvalid)
	}
	observed, err := time.Parse(time.RFC3339Nano, w.ObservedAt)
	if err != nil {
		return Tick{}, fmt.Errorf("%w: bad observed_at", ErrFeedInvalid)
	}
	// Residual control/whitespace tricks in currency/rate are left to
	// money.NewFxRate, which rejects anything non-canonical rather than
	// normalizing by guessing.
	tick, err := money.NewFxRate(w.Currency, w.UsdMicroPerMajorUnit, normalizeObservedAt(observed), w.Source)
	if err != nil {
		return Tick{}, fmt.Errorf("%w: %v", ErrFeedInvalid, err)
	}
	return tick, nil
}

// decodeTickObject decodes exactly one tick object, rejecting unknown
// fields and trailing data (fail-closed per object).
func decodeTickObject(data []byte) (Tick, error) {
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	var w tickWire
	if err := dec.Decode(&w); err != nil {
		return Tick{}, fmt.Errorf("%w: %v", ErrFeedInvalid, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Tick{}, fmt.Errorf("%w: trailing data", ErrFeedInvalid)
	}
	return wireToTick(w)
}

// decodeTickArray decodes a whole HTTP snapshot: a JSON array of tick
// objects and nothing else. Object shapes such as {"rates":{...}} are
// rejected: adapting a provider dialect into tick objects is the job of
// a deployed sidecar/source impl, not of this package.
func decodeTickArray(data []byte) ([]Tick, error) {
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	var wires []tickWire
	if err := dec.Decode(&wires); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFeedInvalid, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("%w: trailing data", ErrFeedInvalid)
	}
	if wires == nil {
		// JSON null decodes to a nil slice without error; it is not an
		// (even empty) snapshot, so reject it rather than inventing one.
		return nil, fmt.Errorf("%w: not a tick array", ErrFeedInvalid)
	}
	ticks := make([]Tick, 0, len(wires))
	for _, w := range wires {
		tick, err := wireToTick(w)
		if err != nil {
			return nil, err
		}
		ticks = append(ticks, tick)
	}
	return ticks, nil
}
