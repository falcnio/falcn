// Package scheduler is the persistent Phase 1 scheduler core (plan
// 6.2.3, 6.9, 6.10). It wires the pure cores to bounded sources:
//
//   - completeness.Compute turns a supplied known/issued snapshot into a
//     bounded, priority-ordered work plan (P1_MINT before P2_BACKFILL).
//     Unknown denominators surface as denominator_unavailable skips in
//     the pass report; they are never fabricated into gaps or work.
//   - Plan gaps are turned into batched resale fetches per collection
//     (backfill order step 2 in 6.9: a resale sweep returns complete
//     listing objects and can reveal observed slug prefixes). Per-item
//     probing of a specific slug (backfill step 3) is deliberately not
//     implemented here: it needs the live MTProto detail call, which
//     stays gated on deployed session custody. Items a resale sweep does
//     not discover remain gaps for the next planning pass.
//   - Telegram resale sweeps run through resalepoll.Sweep; TON resale
//     sweeps run through TONSweep (resalepoll.Sweep is telegram-market
//     only by construction). Both turn observed pages into listing
//     events via listingdiff/normalize and emit them to an injected
//     EventSink. Partial (early-terminated) sweeps never emit removals.
//
// Every fetch goes through the shared Limiter (configured start-rate cap,
// default 1 rps), a per-call context timeout, and hard bounds on pages
// AND total items per sweep. A fetch error fails that collection's task
// closed: no retry inside the sweep, no events from a partial fetch.
package scheduler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/lochin-app/lochin/libs/completeness"
	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/resalepoll"
	"github.com/lochin-app/lochin/libs/sources"
)

var (
	ErrInvalid        = errors.New("invalid scheduler configuration or input")
	ErrSourceProtocol = errors.New("source violated paging protocol")
	ErrTooManyItems   = errors.New("sweep item bound exceeded")
	ErrSourceMissing  = errors.New("required source is not configured")
)

// Snapshot is one planning input: catalog state for the completeness
// planner plus the previous active listing sets sweeps diff against.
// StaticSnapshot and LoadFileSnapshot supply the shape in memory;
// PostgresSnapshotSource (db_snapshot.go) supplies the same shape from
// projected PostgreSQL state in one read-only snapshot.
type Snapshot struct {
	Collections      []completeness.Collection
	Attempts         []completeness.AbsentAttempt
	PreviousTelegram map[string][]sources.Listing
	PreviousTON      map[string][]sources.Listing
}

// SnapshotSource supplies one planning snapshot.
type SnapshotSource interface {
	Snapshot(ctx context.Context) (Snapshot, error)
}

// SnapshotFunc adapts a function to SnapshotSource.
type SnapshotFunc func(ctx context.Context) (Snapshot, error)

func (f SnapshotFunc) Snapshot(ctx context.Context) (Snapshot, error) { return f(ctx) }

// StaticSnapshot is the in-memory/fixture SnapshotSource.
type StaticSnapshot struct{ Value Snapshot }

func (s StaticSnapshot) Snapshot(ctx context.Context) (Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	out := Snapshot{
		Collections:      append([]completeness.Collection(nil), s.Value.Collections...),
		Attempts:         append([]completeness.AbsentAttempt(nil), s.Value.Attempts...),
		PreviousTelegram: cloneListingsByGift(s.Value.PreviousTelegram),
		PreviousTON:      cloneListingsByGift(s.Value.PreviousTON),
	}
	return out, nil
}

func cloneListingsByGift(in map[string][]sources.Listing) map[string][]sources.Listing {
	if in == nil {
		return nil
	}
	out := make(map[string][]sources.Listing, len(in))
	for k, v := range in {
		out[k] = append([]sources.Listing(nil), v...)
	}
	return out
}

// File snapshot wire format (snake_case, closed fields). Collections use
// explicit nulls for unavailable issued/previous values; missing data
// stays unavailable, never zero-filled by the loader.
type fileCollection struct {
	GiftID         string   `json:"gift_id"`
	SlugPrefix     *string  `json:"slug_prefix"`
	Issued         *uint32  `json:"issued"`
	Total          *uint32  `json:"total"`
	PreviousIssued *uint32  `json:"previous_issued"`
	KnownNums      []uint32 `json:"known_nums"`
}

type fileAttempt struct {
	GiftID       string    `json:"gift_id"`
	Num          uint32    `json:"num"`
	Failures     int       `json:"failures"`
	LastFailedAt time.Time `json:"last_failed_at"`
}

type fileSnapshot struct {
	Collections      []fileCollection             `json:"collections"`
	Attempts         []fileAttempt                `json:"attempts"`
	PreviousTelegram map[string][]sources.Listing `json:"previous_telegram"`
	PreviousTON      map[string][]sources.Listing `json:"previous_ton"`
}

// LoadFileSnapshot parses the closed file-snapshot JSON into a
// StaticSnapshot. Unknown fields fail closed so private source fields
// cannot smuggle through a fixture file.
func LoadFileSnapshot(data []byte) (StaticSnapshot, error) {
	if len(data) == 0 || len(data) > sources.MaxObservationBytes {
		return StaticSnapshot{}, ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var wire fileSnapshot
	if err := dec.Decode(&wire); err != nil {
		return StaticSnapshot{}, ErrInvalid
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return StaticSnapshot{}, ErrInvalid
	}
	snap := Snapshot{
		PreviousTelegram: wire.PreviousTelegram,
		PreviousTON:      wire.PreviousTON,
	}
	for _, c := range wire.Collections {
		snap.Collections = append(snap.Collections, completeness.Collection{
			GiftID: c.GiftID, SlugPrefix: c.SlugPrefix, Issued: c.Issued, Total: c.Total,
			PreviousIssued: c.PreviousIssued, KnownNums: c.KnownNums,
		})
	}
	for _, a := range wire.Attempts {
		snap.Attempts = append(snap.Attempts, completeness.AbsentAttempt{
			GiftID: a.GiftID, Num: a.Num, Failures: a.Failures, LastFailedAt: a.LastFailedAt,
		})
	}
	return StaticSnapshot{Value: snap}, nil
}

// EventSink receives normalized listing events. Events arrive
// unsequenced (Seq zero); the sink owns sequence assignment and durable
// append (DBEventSink via eventstore.Append, db_sink.go). MemorySink is
// the in-memory sink for tests and offline runs. A sink may also
// implement BatchEventSink to receive a task's events in bounded groups
// with per-event rejection accounting; either way a rejected event is
// counted in the report and does not abort the task's remaining events
// (context cancellation excepted).
type EventSink interface {
	Emit(ctx context.Context, event events.Event) error
}

// SinkFunc adapts a function to EventSink.
type SinkFunc func(ctx context.Context, event events.Event) error

func (f SinkFunc) Emit(ctx context.Context, event events.Event) error { return f(ctx, event) }

// MemorySink stores emitted events in memory, in emission order.
type MemorySink struct {
	mu     sync.Mutex
	events []events.Event
}

func (s *MemorySink) Emit(ctx context.Context, event events.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	event.Payload = events.ClonePayload(event.Payload)
	s.events = append(s.events, event)
	return nil
}

// Events returns a copy of the stored events.
func (s *MemorySink) Events() []events.Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]events.Event(nil), s.events...)
}

// Config bounds one scheduling pass. Zero fields take the documented
// defaults; explicitly invalid values fail closed.
type Config struct {
	MaxWorkPerPass     int           // completeness.Compute limit (default 100)
	PageSize           int           // resale page size, <= sources.MaxPageSize (default 100)
	MaxPagesPerSweep   int           // hard page bound per sweep (default 20)
	MaxItemsPerSweep   int           // hard total-items bound per sweep (default PageSize*MaxPages)
	UnchangedThreshold int           // resale early-stop run (default resalepoll.DefaultUnchangedThreshold)
	CallTimeout        time.Duration // per-fetch context timeout (default 20s)
	MaxRPS             float64       // shared start-rate cap (default 1)
	LoopInterval       time.Duration // Run tick interval (default 30s, plan 6.10 cadence class P2)
}

func (c Config) withDefaults() Config {
	out := c
	if out.MaxWorkPerPass == 0 {
		out.MaxWorkPerPass = 100
	}
	if out.PageSize == 0 {
		out.PageSize = 100
	}
	if out.MaxPagesPerSweep == 0 {
		out.MaxPagesPerSweep = 20
	}
	if out.MaxItemsPerSweep == 0 {
		out.MaxItemsPerSweep = out.PageSize * out.MaxPagesPerSweep
	}
	if out.UnchangedThreshold == 0 {
		out.UnchangedThreshold = resalepoll.DefaultUnchangedThreshold
	}
	if out.CallTimeout == 0 {
		out.CallTimeout = 20 * time.Second
	}
	if out.MaxRPS == 0 {
		out.MaxRPS = defaultMaxRPS
	}
	if out.LoopInterval == 0 {
		out.LoopInterval = 30 * time.Second
	}
	return out
}

func (c Config) validate() error {
	if c.MaxWorkPerPass < 1 || c.PageSize < 1 || c.PageSize > sources.MaxPageSize ||
		c.MaxPagesPerSweep < 1 || c.MaxItemsPerSweep < 1 ||
		c.UnchangedThreshold < 1 || c.UnchangedThreshold > 10000 ||
		c.CallTimeout <= 0 || c.MaxRPS <= 0 || c.LoopInterval <= 0 {
		return ErrInvalid
	}
	return nil
}

// Deps are the injected boundaries of one pass. A nil Telegram/TON
// source means sweeps of that kind are not requested for planned
// collections; a collection with previous active listings but no
// configured source still fails its task closed (ErrSourceMissing).
//
// TONEnumeration, when configured, replaces the price-bearing TON
// sweep for in-plan or previously-active collections: the task
// enumerates collection membership (bounded, counts, no events)
// instead of fetching resale pages. PriceAvailable is explicit
// false unless a LiveTONSource sale fetcher enriched every page
// (priced observations are counted, never turned into events:
// neither shape carries a slug/num). Configure TON (price-bearing)
// instead only when a source can serve real priced pages.
type Deps struct {
	Snapshots      SnapshotSource
	Telegram       resalepoll.Source // telegram-market resale pages
	TON            TONSource         // TON-market resale pages (adapters below)
	TONEnumeration TONEnumerationSource
	Sink           EventSink
	Limiter        *Limiter // nil: built from Config.MaxRPS
	Now            func() time.Time
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now().UTC()
}

// TaskReport is the honest outcome of one collection sweep. Status is
// "ok" only when the sweep ran and its events (possibly none, for an
// unchanged complete set) were emitted; "failed" carries a safe error;
// "skipped" is reserved for enumeration tasks whose collection has no
// explicit mapping (Error carries the reason kind, no fetch ran).
// Events counts successful emits including sink-side deduplications;
// Deduped is that subset. SinkRejected/SinkErrors account per-event
// sink rejections by type and safe kind — a task with any rejection is
// failed even though its remaining events were still emitted.
//
// Enumeration tasks (Kind "ton", Enumeration true) never emit events:
// Observed/EnumerationObserved count membership facts (NFT addresses
// with provider indexes), PriceAvailable is an explicit false unless
// sale enrichment ran on every page (then PricedObserved and the
// SaleSkipped* counts report the enrichment outcome), and
// Complete reports source exhaustion within the bounds.
type TaskReport struct {
	GiftID              string `json:"gift_id"`
	Kind                string `json:"kind"` // telegram | ton
	Priority            string `json:"priority"`
	Status              string `json:"status"` // ok | failed | skipped
	Complete            bool   `json:"complete"`
	Pages               int    `json:"pages"`
	Observed            int    `json:"observed"`
	Enumeration         bool   `json:"enumeration,omitempty"`
	EnumerationObserved int    `json:"enumeration_observed,omitempty"`
	PriceAvailable      *bool  `json:"price_available,omitempty"`
	// Enrichment counts for enumeration tasks whose source ran sale
	// enrichment: PricedObserved items carry a priced sale
	// observation; the SaleSkipped* counts are fail-closed
	// conversions (unknown marketplace/token, rejected price).
	// Zero when no sale fetcher was configured.
	PricedObserved         int              `json:"priced_observed,omitempty"`
	SaleSkippedMarketplace int              `json:"sale_skipped_marketplace,omitempty"`
	SaleSkippedToken       int              `json:"sale_skipped_token,omitempty"`
	SaleSkippedPrice       int              `json:"sale_skipped_price,omitempty"`
	Events                 int              `json:"events"`
	Deduped                int              `json:"deduped,omitempty"`
	SinkRejected           int              `json:"sink_rejected,omitempty"`
	SinkErrors             []SinkErrorCount `json:"sink_errors,omitempty"`
	Error                  string           `json:"error,omitempty"`
}

// Report summarizes one planning+sweep pass. Skipped collections
// (denominator_unavailable) and incidents are surfaced verbatim from
// the planner; nothing here is fabricated or relabeled fresh.
type Report struct {
	StartedAt     time.Time                        `json:"started_at"`
	FinishedAt    time.Time                        `json:"finished_at"`
	Gaps          uint64                           `json:"gaps"`
	Deferred      int                              `json:"deferred"`
	Work          int                              `json:"work"`
	Incidents     []completeness.Incident          `json:"incidents"`
	Skipped       []completeness.SkippedCollection `json:"skipped"`
	Tasks         []TaskReport                     `json:"tasks"`
	EventsEmitted int                              `json:"events_emitted"`
	// SinkDeduped is the subset of EventsEmitted the sink recognised as
	// exact re-deliveries. SinkRejected and SinkErrors aggregate the
	// per-event sink rejections (by event type and safe kind) across
	// tasks; rejected events are never silently dropped.
	SinkDeduped  int              `json:"sink_deduped,omitempty"`
	SinkRejected int              `json:"sink_rejected,omitempty"`
	SinkErrors   []SinkErrorCount `json:"sink_errors,omitempty"`
	// EnumerationObserved is the total membership facts observed by
	// enumeration tasks in this pass; EnumerationSkipped counts
	// enumeration tasks skipped for a missing collection mapping.
	// Both are counts only and never accompany listing events.
	EnumerationObserved int `json:"enumeration_observed,omitempty"`
	EnumerationSkipped  int `json:"enumeration_skipped,omitempty"`
	// Sale enrichment totals across enumeration tasks: priced items
	// observed and fail-closed conversion skips by kind. Counts
	// only; priced observations never accompany listing events.
	PricedObserved         int `json:"priced_observed,omitempty"`
	SaleSkippedMarketplace int `json:"sale_skipped_marketplace,omitempty"`
	SaleSkippedToken       int `json:"sale_skipped_token,omitempty"`
	SaleSkippedPrice       int `json:"sale_skipped_price,omitempty"`
}

// limitedTelegramSource applies limiter spacing, per-call timeouts and
// the total-items bound around any resalepoll.Source. It also fails
// closed when a source returns more listings than the requested limit.
type limitedTelegramSource struct {
	inner    resalepoll.Source
	lim      *Limiter
	timeout  time.Duration
	maxItems int
	total    int
}

func (s *limitedTelegramSource) ResalePage(ctx context.Context, giftID, offset string, limit int) (resalepoll.Page, error) {
	if err := s.lim.Wait(ctx); err != nil {
		return resalepoll.Page{}, err
	}
	cctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	page, err := s.inner.ResalePage(cctx, giftID, offset, limit)
	if err != nil {
		s.lim.RecordFailure(err)
		return resalepoll.Page{}, err
	}
	s.lim.RecordSuccess()
	if len(page.Listings) > limit {
		return resalepoll.Page{}, fmt.Errorf("%w: page exceeds requested limit", ErrSourceProtocol)
	}
	s.total += len(page.Listings)
	if s.total > s.maxItems {
		return resalepoll.Page{}, ErrTooManyItems
	}
	return page, nil
}

// limitedTONSource is the TON analogue of limitedTelegramSource.
type limitedTONSource struct {
	inner    TONSource
	lim      *Limiter
	timeout  time.Duration
	maxItems int
	total    int
}

func (s *limitedTONSource) TONPage(ctx context.Context, giftID, offset string, limit int) (resalepoll.Page, error) {
	if err := s.lim.Wait(ctx); err != nil {
		return resalepoll.Page{}, err
	}
	cctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	page, err := s.inner.TONPage(cctx, giftID, offset, limit)
	if err != nil {
		s.lim.RecordFailure(err)
		return resalepoll.Page{}, err
	}
	s.lim.RecordSuccess()
	if len(page.Listings) > limit {
		return resalepoll.Page{}, fmt.Errorf("%w: page exceeds requested limit", ErrSourceProtocol)
	}
	s.total += len(page.Listings)
	if s.total > s.maxItems {
		return resalepoll.Page{}, ErrTooManyItems
	}
	return page, nil
}

// limitedTONEnumerationSource applies the same limiter spacing,
// per-call timeout and limit protocol check around an enumeration
// source as limitedTONSource does around price-bearing pages.
type limitedTONEnumerationSource struct {
	inner   TONEnumerationSource
	lim     *Limiter
	timeout time.Duration
}

func (s *limitedTONEnumerationSource) TONEnumerationPage(ctx context.Context, giftID string, offset, limit int) (TONEnumerationPage, error) {
	if err := s.lim.Wait(ctx); err != nil {
		return TONEnumerationPage{}, err
	}
	cctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	page, err := s.inner.TONEnumerationPage(cctx, giftID, offset, limit)
	if err != nil {
		// Configuration outcomes are not fetch failures: an
		// unmapped gift (skipped) or a missing fetcher must not
		// park the shared limiter for later mapped fetches.
		if !errors.Is(err, ErrCollectionUnmapped) && !errors.Is(err, ErrLiveEndpointMissing) {
			s.lim.RecordFailure(err)
		}
		return TONEnumerationPage{}, err
	}
	s.lim.RecordSuccess()
	if len(page.Items) > limit {
		return TONEnumerationPage{}, fmt.Errorf("%w: page exceeds requested limit", ErrSourceProtocol)
	}
	return page, nil
}

func positiveGiftID(value string) bool {
	n, err := strconv.ParseInt(value, 10, 64)
	return err == nil && n > 0 && strconv.FormatInt(n, 10) == value
}

// SweepOnce runs one bounded pass: snapshot -> completeness plan ->
// prioritized per-collection resale sweeps -> sink emission. Hard
// planner/snapshot errors abort the pass (returned error); per-collection
// fetch failures fail only that task (reported, no events) and park the
// limiter for later fetches. Context cancellation aborts promptly.
func SweepOnce(ctx context.Context, cfg Config, deps Deps) (Report, error) {
	cfg = cfg.withDefaults()
	if err := cfg.validate(); err != nil {
		return Report{}, err
	}
	if deps.Snapshots == nil || deps.Sink == nil {
		return Report{}, ErrInvalid
	}
	lim := deps.Limiter
	if lim == nil {
		var err error
		lim, err = NewLimiter(cfg.MaxRPS)
		if err != nil {
			return Report{}, err
		}
	}
	report := Report{StartedAt: deps.now()}
	finish := func() Report {
		report.FinishedAt = deps.now()
		return report
	}

	snap, err := deps.Snapshots.Snapshot(ctx)
	if err != nil {
		return finish(), err
	}
	plan, err := completeness.Compute(report.StartedAt, snap.Collections, snap.Attempts, cfg.MaxWorkPerPass)
	if err != nil {
		return finish(), err
	}
	report.Gaps = plan.Gaps
	report.Deferred = plan.Deferred
	report.Work = len(plan.Work)
	report.Incidents = plan.Incidents
	report.Skipped = plan.Skipped

	// Sweep order: plan work first (planner emits P1 before P2), then
	// collections known only from previous active sets, gift-id sorted
	// for determinism. Priority label follows the plan classes.
	priorityByGift := map[string]string{}
	var order []string
	seen := map[string]bool{}
	add := func(giftID string) {
		if !seen[giftID] {
			seen[giftID] = true
			order = append(order, giftID)
		}
	}
	for _, w := range plan.Work {
		if _, ok := priorityByGift[w.GiftID]; !ok {
			priorityByGift[w.GiftID] = string(w.Priority)
		}
		add(w.GiftID)
	}
	for _, extra := range []map[string][]sources.Listing{snap.PreviousTelegram, snap.PreviousTON} {
		keys := make([]string, 0, len(extra))
		for giftID := range extra {
			keys = append(keys, giftID)
		}
		sort.Strings(keys)
		for _, giftID := range keys {
			add(giftID)
		}
	}

	for _, giftID := range order {
		if err := ctx.Err(); err != nil {
			return finish(), err
		}
		priority := priorityByGift[giftID]
		if priority == "" {
			priority = "P3_SWEEP"
		}
		_, inPlan := priorityByGift[giftID]
		previousTG, hasTG := snap.PreviousTelegram[giftID]
		// A kind sweeps when its source is configured and the collection
		// is planned or previously active; previous listings without a
		// configured source still produce a failed task (never silent).
		if (inPlan && deps.Telegram != nil) || hasTG {
			task := sweepTelegram(ctx, cfg, deps, lim, giftID, priority, previousTG)
			report.Tasks = append(report.Tasks, task)
			report.EventsEmitted += task.Events
			report.SinkDeduped += task.Deduped
			report.SinkRejected += task.SinkRejected
			report.SinkErrors = mergeSinkErrorCounts(report.SinkErrors, task.SinkErrors)
		}
		previousTON, hasTON := snap.PreviousTON[giftID]
		if deps.TONEnumeration != nil && (inPlan || hasTON) {
			// Live enumeration replaces the price-bearing sweep:
			// membership counts surface, no events are emitted.
			task := sweepTONEnumeration(ctx, cfg, deps, lim, giftID, priority)
			report.Tasks = append(report.Tasks, task)
			report.EnumerationObserved += task.EnumerationObserved
			report.PricedObserved += task.PricedObserved
			report.SaleSkippedMarketplace += task.SaleSkippedMarketplace
			report.SaleSkippedToken += task.SaleSkippedToken
			report.SaleSkippedPrice += task.SaleSkippedPrice
			if task.Status == "skipped" {
				report.EnumerationSkipped++
			}
		} else if (inPlan && deps.TON != nil) || hasTON {
			task := sweepTON(ctx, cfg, deps, lim, giftID, priority, previousTON)
			report.Tasks = append(report.Tasks, task)
			report.EventsEmitted += task.Events
			report.SinkDeduped += task.Deduped
			report.SinkRejected += task.SinkRejected
			report.SinkErrors = mergeSinkErrorCounts(report.SinkErrors, task.SinkErrors)
		}
		if err := ctx.Err(); err != nil {
			return finish(), err
		}
	}
	return finish(), nil
}

// emitTaskEvents delivers one task's events to the sink. Batch sinks
// (BatchEventSink, e.g. DBEventSink) process bounded groups; plain sinks
// are called per event. Either way a per-event rejection is counted with
// its event type and safe kind and the remaining events are still
// attempted — a rejected event never aborts the sweep's other events. The
// returned error is reserved for aborts (context cancellation or a broken
// sink configuration): counts then cover only attempted events and the
// unattempted remainder is not counted as rejected.
func emitTaskEvents(ctx context.Context, sink EventSink, evs []events.Event) (SinkBatchResult, error) {
	if batchSink, ok := sink.(BatchEventSink); ok {
		return batchSink.EmitBatch(ctx, evs)
	}
	var result SinkBatchResult
	errCounts := map[[2]string]int{}
	for _, ev := range evs {
		if err := ctx.Err(); err != nil {
			result.Errors = flattenErrorCounts(errCounts)
			return result, err
		}
		err := sink.Emit(ctx, ev)
		if err == nil {
			result.Emitted++
			continue
		}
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
		errCounts[[2]string{ev.EventType, kind}]++
		result.Rejections = append(result.Rejections, SinkRejection{
			EventType: ev.EventType, EventID: ev.EventID, Kind: kind,
		})
	}
	result.Errors = flattenErrorCounts(errCounts)
	return result, nil
}

// applySinkOutcome folds one task's sink result into its report. Any
// rejection (or an abort) fails the task: it must not claim ok while
// events were lost. The error string carries counts only, never payloads
// or raw sink error text.
func applySinkOutcome(task *TaskReport, outcome SinkBatchResult, abortErr error, total int) {
	task.Events = outcome.Emitted
	task.Deduped = outcome.Deduped
	task.SinkRejected = outcome.Rejected
	task.SinkErrors = outcome.Errors
	switch {
	case abortErr != nil:
		task.Status = "failed"
		task.Error = SinkErrorKind(abortErr)
	case outcome.Rejected > 0:
		task.Status = "failed"
		task.Error = fmt.Sprintf("sink rejected %d of %d events", outcome.Rejected, total)
	default:
		task.Status = "ok"
	}
}

func sweepTelegram(ctx context.Context, cfg Config, deps Deps, lim *Limiter, giftID, priority string, previous []sources.Listing) TaskReport {
	task := TaskReport{GiftID: giftID, Kind: "telegram", Priority: priority, Status: "failed"}
	if deps.Telegram == nil {
		task.Error = ErrSourceMissing.Error()
		return task
	}
	wrapped := &limitedTelegramSource{inner: deps.Telegram, lim: lim, timeout: cfg.CallTimeout, maxItems: cfg.MaxItemsPerSweep}
	result, err := resalepoll.Sweep(ctx, wrapped, giftID, previous, cfg.PageSize, cfg.UnchangedThreshold, cfg.MaxPagesPerSweep)
	if err != nil {
		// Pages stays zero on the error path: resalepoll reports no
		// partial result, and a fabricated count would be worse than none.
		task.Error = err.Error()
		return task
	}
	task.Status = "ok"
	task.Complete = result.Complete
	task.Pages = result.Pages
	task.Observed = len(result.Observed)
	outcome, abortErr := emitTaskEvents(ctx, deps.Sink, result.Events)
	applySinkOutcome(&task, outcome, abortErr, len(result.Events))
	return task
}

func sweepTON(ctx context.Context, cfg Config, deps Deps, lim *Limiter, giftID, priority string, previous []sources.Listing) TaskReport {
	task := TaskReport{GiftID: giftID, Kind: "ton", Priority: priority, Status: "failed"}
	if deps.TON == nil {
		task.Error = ErrSourceMissing.Error()
		return task
	}
	wrapped := &limitedTONSource{inner: deps.TON, lim: lim, timeout: cfg.CallTimeout, maxItems: cfg.MaxItemsPerSweep}
	result, err := TONSweep(ctx, wrapped, giftID, previous, cfg.PageSize, cfg.UnchangedThreshold, cfg.MaxPagesPerSweep, cfg.MaxItemsPerSweep)
	if err != nil {
		task.Error = err.Error()
		return task
	}
	task.Status = "ok"
	task.Complete = result.Complete
	task.Pages = result.Pages
	task.Observed = len(result.Observed)
	outcome, abortErr := emitTaskEvents(ctx, deps.Sink, result.Events)
	applySinkOutcome(&task, outcome, abortErr, len(result.Events))
	return task
}

// sweepTONEnumeration runs one bounded membership enumeration. It
// never emits events: Observed/EnumerationObserved count the
// membership facts fetched (including partial counts on failure),
// PriceAvailable reports whether every fetched page was
// sale-enriched (explicit false when no sale fetcher is configured
// or enrichment did not complete), and an unmapped collection
// is skipped with ErrCollectionUnmapped as the reason after no
// fetch. Other failures (endpoint missing, transport, protocol)
// fail the task closed with the sentinel-safe error text. When the
// enumeration source is a LiveTONSource with a sale fetcher, the
// shared limiter and per-call timeout are injected into a copy so
// per-item sale fetches are paced by the same budget as page fetches.
func sweepTONEnumeration(ctx context.Context, cfg Config, deps Deps, lim *Limiter, giftID, priority string) TaskReport {
	priceAvailable := false
	task := TaskReport{
		GiftID: giftID, Kind: "ton", Priority: priority, Status: "failed",
		Enumeration: true, PriceAvailable: &priceAvailable,
	}
	if deps.TONEnumeration == nil {
		task.Error = ErrSourceMissing.Error()
		return task
	}
	source := deps.TONEnumeration
	if live, ok := source.(LiveTONSource); ok && live.SaleFetcher != nil {
		live.SaleLimiter = lim
		live.SaleTimeout = cfg.CallTimeout
		source = live
	}
	wrapped := &limitedTONEnumerationSource{inner: source, lim: lim, timeout: cfg.CallTimeout}
	result, err := TONEnumerate(ctx, wrapped, giftID, cfg.PageSize, cfg.MaxPagesPerSweep, cfg.MaxItemsPerSweep)
	task.Pages = result.Pages
	task.Observed = len(result.Items)
	task.EnumerationObserved = len(result.Items)
	task.Complete = result.Complete
	task.PricedObserved = result.PricedObserved
	task.SaleSkippedMarketplace = result.SaleSkippedMarketplace
	task.SaleSkippedToken = result.SaleSkippedToken
	task.SaleSkippedPrice = result.SaleSkippedPrice
	if result.SaleChecked {
		checked := true
		task.PriceAvailable = &checked
	}
	if err != nil {
		if errors.Is(err, ErrCollectionUnmapped) {
			task.Status = "skipped"
			task.Error = ErrCollectionUnmapped.Error()
			return task
		}
		task.Error = err.Error()
		return task
	}
	task.Status = "ok"
	return task
}

// Run ticks SweepOnce every cfg.LoopInterval until ctx is cancelled.
// It delegates to RunLoop (RunLoop with the legacy callback shape):
// per-pass errors are reported through onReport (with the partial
// Report), failed passes back off exponentially instead of spinning,
// and one bad pass must not kill the scheduler. No state accumulates
// across passes here (durability is the sink/pipeline's job).
// Cancellation returns ctx.Err().
func Run(ctx context.Context, cfg Config, deps Deps, onReport func(Report)) error {
	return RunLoop(ctx, cfg, deps, LoopOptions{
		OnPass: func(report Report, _ error) {
			if onReport != nil {
				onReport(report)
			}
		},
	})
}
