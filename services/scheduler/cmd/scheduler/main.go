// Command scheduler runs bounded scheduler passes over replay/fixture
// sources (or the live TON enumeration source) and prints one JSON
// summary. It performs no live Telegram auth and persists no session:
// live MTProto polling stays gated on deployed session custody
// (telegram-live is refused outright). Live TON enumeration is real
// when configured (-tonapi-credentials plus an explicit
// -ton-collection-map or LOCHIN_TON_COLLECTION_MAP_JSON); without
// credentials it fails closed with the missing-endpoint error and
// exit 3, exactly as before. TonAPI credentials are read only from
// the external provider-bound file (sources.ReadExternalProviderKey)
// and never printed. With -ton-prices-required the same client also
// enriches enumeration pages with per-item documented sale prices
// (priced observations counted per task; still no listing events,
// because neither shape carries a slug/num — see
// scheduler.ResalePriceUnavailableDetail).
//
// Modes:
//   - bundle: full-universe backfill bundle (-bundle file, ADR 0042):
//     catalog/supply + minted + listing-diff events in order. Previous
//     supply/listings come from -db-snapshot or -snapshot when given
//     (empty = first observation). One-shot only (no -loop/-interval).
//   - replay (default): telegram resale pages from -fixture JSON
//     (normalized listing observations, tg-ingest output shape).
//   - ton-fixture: TON resale pages from -fixture JSON.
//   - live-ton: TON collection enumeration via LiveTONSource when
//     configured (membership counts only, zero events). With
//     -ton-prices-required (credentials required) the same client
//     also fetches each item's documented sale price and tasks
//     report priced observations and skip counts
//     (price_available: true); without credentials every TON task
//     fails with the missing-endpoint error and the process exits 3.
//     Unmapped collections are skipped with a reason, never guessed.
//
// -snapshot optionally loads a closed snapshot JSON (collections,
// attempts, previous active listings). Without it the pass plans from
// an empty snapshot (no gaps claimed) and sweeps nothing.
// -interval > 0 (legacy) loops passes until interrupted
// (SIGINT/SIGTERM) and prints only the final summary.
//
// Loop mode (opt-in, off by default): -loop runs passes with
// scheduler.RunLoop until SIGINT/SIGTERM — each pass reloads its
// snapshot (in DB mode, a fresh projected-PostgreSQL load), replans
// and sweeps within bounds, emitting to the sink — and prints one
// counts-only JSON summary line per pass to stdout. -interval sets
// the pass cadence (default 30s in loop mode); pass-level failures
// (e.g. DB errors) back off exponentially (-loop-backoff-base /
// -loop-backoff-max) and are logged per pass by safe error kind,
// never silently, and never hot-spin. Graceful signal shutdown
// exits 0 unless the last pass still reports a live-ton missing /
// price-unavailable task (exit 3).
//
// DB mode (opt-in, off by default): -db-snapshot loads planning state
// from projected PostgreSQL and -db-sink appends events durably through
// eventstore. Either flag requires LOCHIN_DATABASE_URL and fails loud
// without it; the DSN value is never printed. DB mode composes with the
// offline fixture sources and live-ton enumeration above and does not
// change the fail-closed pieces: telegram-live is still refused
// outright before any DB contact.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/lib/pq" // PostgreSQL driver for DB mode.

	"github.com/falcnio/falcn/libs/sources"
	"github.com/falcnio/falcn/libs/tonapi"
	"github.com/falcnio/falcn/services/scheduler"
)

const (
	exitOK          = 0
	exitPassError   = 1
	exitUsage       = 2
	exitLiveMissing = 3
)

// Environment fallbacks for live-ton configuration. The mapping env
// carries JSON (never a collection guess); the credentials env names
// the external provider-bound file only.
const (
	envTONAPICredentialsFile = "LOCHIN_TONAPI_CREDENTIALS_FILE"
	envTONCollectionMapJSON  = "LOCHIN_TON_COLLECTION_MAP_JSON"
	envGuardOffUntil         = "LOCHIN_LISTING_GUARD_OFF_UNTIL"
)

func readBounded(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, scheduler.ErrInvalid
	}
	return data, nil
}

func run(args []string) (map[string]any, int, error) {
	return runWithWriter(args, os.Stdout)
}

// runWithWriter is run with an injectable stdout for the per-pass
// loop summary lines. One-shot and legacy-interval modes write
// nothing here (main prints the final summary).
func runWithWriter(args []string, stdout io.Writer) (map[string]any, int, error) {
	if stdout == nil {
		stdout = io.Discard
	}
	flags := flag.NewFlagSet("scheduler", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	mode := flags.String("mode", "replay", "replay | ton-fixture | live-ton | bundle")
	fixturePath := flags.String("fixture", "", "Listing fixture JSON (required for replay/ton-fixture)")
	bundlePath := flags.String("bundle", "", "Backfill bundle JSON (required for mode=bundle)")
	snapshotPath := flags.String("snapshot", "", "Optional snapshot JSON (collections/attempts/previous listings)")
	maxRPS := flags.Float64("max-rps", 1, "Shared start-rate cap (default 1)")
	maxWork := flags.Int("max-work", 100, "Planner work limit per pass")
	pageSize := flags.Int("page-size", 100, "Resale page size")
	maxPages := flags.Int("max-pages", 20, "Max pages per sweep")
	maxItems := flags.Int("max-items", 0, "Max items per sweep (0 = page-size*max-pages)")
	callTimeout := flags.Duration("call-timeout", 20*time.Second, "Per-fetch timeout")
	interval := flags.Duration("interval", 0, "Pass cadence; 0 runs a single pass (loop mode default 30s)")
	loopMode := flags.Bool("loop", false, "Continuous loop mode: passes until SIGINT/SIGTERM, one counts-only summary line per pass")
	loopBackoffBase := flags.Duration("loop-backoff-base", 0, "First failure backoff in loop mode (0 = interval)")
	loopBackoffMax := flags.Duration("loop-backoff-max", 0, "Max failure backoff in loop mode (0 = 5m)")
	dbSnapshot := flags.Bool("db-snapshot", false, "Load the planning snapshot from projected PostgreSQL (requires LOCHIN_DATABASE_URL)")
	dbSinkFlag := flags.Bool("db-sink", false, "Append events durably via eventstore (requires LOCHIN_DATABASE_URL)")
	dbBatchSize := flags.Int("db-batch-size", scheduler.DefaultSinkBatchSize, "DB sink batch group bound (-db-sink only)")
	tonapiCredentials := flags.String("tonapi-credentials", "", "External TonAPI credential file (live-ton only; env LOCHIN_TONAPI_CREDENTIALS_FILE)")
	tonCollectionMap := flags.String("ton-collection-map", "", "Explicit gift_id->collection mapping JSON file (live-ton only; env LOCHIN_TON_COLLECTION_MAP_JSON)")
	tonPricesRequired := flags.Bool("ton-prices-required", false, "Require live-ton sale prices: enrich enumeration with per-item documented sale prices (credentials required)")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return nil, exitUsage, scheduler.ErrInvalid
	}
	if *interval < 0 || *loopBackoffBase < 0 || *loopBackoffMax < 0 ||
		(*loopBackoffBase > 0 && *loopBackoffMax > 0 && *loopBackoffMax < *loopBackoffBase) {
		return nil, exitUsage, scheduler.ErrInvalid
	}
	if *tonPricesRequired && *mode != "live-ton" {
		return nil, exitUsage, scheduler.ErrInvalid
	}
	if *mode == "bundle" && (*loopMode || *interval > 0 || *fixturePath != "") {
		// One-shot conversion of one bundle file; looping would only
		// re-emit deduplicated events.
		return nil, exitUsage, scheduler.ErrInvalid
	}
	if *dbSnapshot && *snapshotPath != "" {
		return nil, exitUsage, scheduler.ErrInvalid
	}
	sinkCfg := scheduler.DBSinkConfig{BatchSize: *dbBatchSize}
	if *dbSinkFlag {
		if err := sinkCfg.Validate(); err != nil {
			return nil, exitUsage, err
		}
	}

	var snapshots scheduler.SnapshotSource = scheduler.StaticSnapshot{}
	if *snapshotPath != "" {
		data, err := readBounded(*snapshotPath, sources.MaxObservationBytes)
		if err != nil {
			return nil, exitUsage, scheduler.ErrInvalid
		}
		loaded, err := scheduler.LoadFileSnapshot(data)
		if err != nil {
			return nil, exitUsage, err
		}
		snapshots = loaded
	}

	sink := &scheduler.MemorySink{}
	deps := scheduler.Deps{Snapshots: snapshots, Sink: sink}
	// Live-ton configuration state, surfaced counts-only in the
	// final summary. Zero until the live-ton branch loads it.
	var tonMapping scheduler.TONCollectionMappings
	tonEnumerationConfigured := false
	tonCredentialsConfigured := false
	tonSaleConfigured := false
	var bundle scheduler.BackfillBundle
	bundleLoaded := false
	switch *mode {
	case "bundle":
		if *bundlePath == "" {
			return nil, exitUsage, scheduler.ErrInvalid
		}
		data, err := readBounded(*bundlePath, scheduler.MaxBundleBytes)
		if err != nil {
			return nil, exitUsage, scheduler.ErrInvalid
		}
		loaded, err := scheduler.LoadBackfillBundle(data)
		if err != nil {
			return nil, exitUsage, err
		}
		bundle = loaded
		bundle.GuardOff, err = scheduler.MassMissGuardOff(os.Getenv(envGuardOffUntil), time.Now())
		if err != nil {
			return nil, exitUsage, err
		}
		bundleLoaded = true
	case "replay":
		if *fixturePath == "" {
			return nil, exitUsage, scheduler.ErrInvalid
		}
		data, err := readBounded(*fixturePath, sources.MaxObservationBytes)
		if err != nil {
			return nil, exitUsage, scheduler.ErrInvalid
		}
		source, err := scheduler.NewReplaySourceFromJSON(data)
		if err != nil {
			return nil, exitUsage, err
		}
		deps.Telegram = source
	case "ton-fixture":
		if *fixturePath == "" {
			return nil, exitUsage, scheduler.ErrInvalid
		}
		data, err := readBounded(*fixturePath, sources.MaxObservationBytes)
		if err != nil {
			return nil, exitUsage, scheduler.ErrInvalid
		}
		source, err := scheduler.NewFixtureTONSourceFromJSON(data)
		if err != nil {
			return nil, exitUsage, err
		}
		deps.TON = source
	case "live-ton":
		// Explicit mapping only: flag file wins, else env JSON,
		// else nothing mapped (every gift skipped, never guessed).
		if *tonCollectionMap != "" {
			data, err := readBounded(*tonCollectionMap, sources.MaxObservationBytes)
			if err != nil {
				return nil, exitUsage, scheduler.ErrInvalid
			}
			mapping, err := scheduler.LoadTONCollectionMappingsJSON(data)
			if err != nil {
				return nil, exitUsage, err
			}
			tonMapping = mapping
		} else if value := os.Getenv(envTONCollectionMapJSON); value != "" {
			mapping, err := scheduler.LoadTONCollectionMappingsJSON([]byte(value))
			if err != nil {
				return nil, exitUsage, err
			}
			tonMapping = mapping
		}
		credsPath := *tonapiCredentials
		if credsPath == "" {
			credsPath = os.Getenv(envTONAPICredentialsFile)
		}
		if credsPath == "" {
			// Not configured: preserve the fail-closed legacy
			// path (per-task missing-endpoint, exit 3, no network).
			deps.TON = scheduler.LiveTONSource{}
			break
		}
		tonCredentialsConfigured = true
		key, err := sources.ReadExternalProviderKey(credsPath, "tonapi")
		if err != nil {
			return nil, exitUsage, scheduler.ErrInvalid
		}
		client, err := tonapi.NewClient(key)
		if err != nil {
			return nil, exitUsage, scheduler.ErrInvalid
		}
		live := scheduler.LiveTONSource{Fetcher: client, Mapping: tonMapping}
		tonEnumerationConfigured = true
		if *tonPricesRequired {
			// Prices required: the same external-credential client
			// becomes the sale fetcher and enumeration pages are
			// enriched per item. Without credentials this branch is
			// unreachable (the legacy missing-endpoint path above
			// exits 3), so the price-unavailable exit path remains
			// only for the not-configured case.
			live.SaleFetcher = client
			tonSaleConfigured = true
		}
		deps.TONEnumeration = live
	default:
		// telegram-live and any unknown mode are refused: live Telegram
		// needs deployed session custody, which does not exist yet.
		return nil, exitUsage, scheduler.ErrInvalid
	}

	// DB mode wiring happens only after the mode has been accepted, so a
	// refused mode never touches the database. Both pieces share one
	// bounded pool. A missing DSN is a usage error; an unreachable one a
	// pass error — neither message carries the DSN value.
	var dbSinkInst *scheduler.DBEventSink
	var dbSnapshotInst *scheduler.PostgresSnapshotSource
	if *dbSnapshot || *dbSinkFlag {
		dsn, err := scheduler.DSNFromEnv(os.Getenv)
		if err != nil {
			return nil, exitUsage, err
		}
		db, err := scheduler.OpenDB(context.Background(), dsn)
		if err != nil {
			return nil, exitPassError, err
		}
		defer db.Close()
		if *dbSinkFlag {
			dbSinkInst, err = scheduler.NewDBEventSinkForDB(db, sinkCfg)
			if err != nil {
				return nil, exitUsage, err
			}
			deps.Sink = dbSinkInst
		}
		if *dbSnapshot {
			dbSnapshotInst, err = scheduler.NewPostgresSnapshotSource(db, scheduler.DBSnapshotConfig{})
			if err != nil {
				return nil, exitUsage, err
			}
			deps.Snapshots = dbSnapshotInst
		}
	}

	if bundleLoaded {
		// Previous supply/listings from the configured snapshot source
		// (DB snapshot, snapshot file, or empty first-observation). The
		// snapshot load itself is read-only; the sink appends events.
		ctx := context.Background()
		var report scheduler.BackfillReport
		var outcome scheduler.SinkBatchResult
		var err error
		if dbSnapshotInst != nil {
			// Collection by collection: the whole-database snapshot does
			// not fit once active listings pass its bound.
			report, outcome, err = scheduler.ApplyBackfillBundle(ctx, deps.Sink, bundle, dbSnapshotInst, time.Now().UTC())
		} else {
			report, outcome, err = emitAgainstSnapshot(ctx, deps, bundle)
		}
		if err != nil {
			return nil, exitPassError, err
		}
		out := map[string]any{
			"mode":           *mode,
			"bundle":         report,
			"events_emitted": outcome.Emitted,
			"sink_deduped":   outcome.Deduped,
			"sink_rejected":  outcome.Rejected,
		}
		if dbSinkInst != nil {
			out["sink"] = dbSinkInst.Stats()
			out["events_emitted"] = dbSinkInst.Stats().Emitted
		}
		code := exitOK
		if outcome.Rejected > 0 && !bundleBenignConflicts(outcome) {
			code = exitPassError
		}
		return out, code, nil
	}

	cfg := scheduler.Config{
		MaxWorkPerPass:   *maxWork,
		PageSize:         *pageSize,
		MaxPagesPerSweep: *maxPages,
		MaxItemsPerSweep: *maxItems,
		CallTimeout:      *callTimeout,
		MaxRPS:           *maxRPS,
		LoopInterval:     *interval,
	}
	if *interval == 0 && !*loopMode {
		cfg.LoopInterval = time.Second // unused for a single pass; keeps validation satisfied
	}
	// In loop mode an unset interval stays 0 here; RunLoop applies
	// the documented 30s default.

	ctx := context.Background()
	if *loopMode || *interval > 0 {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
	}

	var lastReport scheduler.Report
	var lastErr error
	loopPasses := 0
	loopGraceful := false
	if *loopMode {
		loopErr := scheduler.RunLoop(ctx, cfg, deps, scheduler.LoopOptions{
			Interval:    *interval,
			BackoffBase: *loopBackoffBase,
			BackoffMax:  *loopBackoffMax,
			OnPass: func(r scheduler.Report, passErr error) {
				loopPasses++
				lastReport = r
				writePassSummary(stdout, r, passErr, loopPasses)
			},
		})
		switch {
		case loopErr == nil:
			// Unreachable with unlimited passes; kept explicit.
		case errors.Is(loopErr, scheduler.ErrInvalid):
			return nil, exitUsage, loopErr
		case ctx.Err() != nil && errors.Is(loopErr, ctx.Err()):
			// Graceful signal shutdown: exit 0 below unless the
			// last pass still reports a live-ton gap (exit 3).
			loopGraceful = true
		default:
			lastErr = loopErr
		}
	} else if *interval > 0 {
		report := func(r scheduler.Report) { lastReport = r }
		lastErr = scheduler.Run(ctx, cfg, deps, report)
	} else {
		lastReport, lastErr = scheduler.SweepOnce(ctx, cfg, deps)
	}

	// Memory mode keeps its historical per-event type list. DB mode
	// reports payload-free cumulative sink tallies instead (counts and
	// event types only); events_emitted is the sink's cumulative count,
	// which matches the single-pass report count in the default mode.
	eventTypes := make([]string, 0)
	eventsEmitted := 0
	if dbSinkInst != nil {
		stats := dbSinkInst.Stats()
		eventsEmitted = stats.Emitted
		for _, row := range stats.ByType {
			if row.Emitted > 0 {
				eventTypes = append(eventTypes, row.EventType)
			}
		}
	} else {
		for _, ev := range sink.Events() {
			eventTypes = append(eventTypes, ev.EventType)
		}
		eventsEmitted = len(eventTypes)
	}
	out := map[string]any{
		"mode":           *mode,
		"report":         lastReport,
		"events_emitted": eventsEmitted,
		"event_types":    eventTypes,
	}
	if dbSinkInst != nil {
		out["sink"] = dbSinkInst.Stats()
	}
	if dbSnapshotInst != nil {
		out["db_snapshot"] = dbSnapshotInst.LastInfo()
	}
	if *loopMode {
		out["loop"] = map[string]any{
			"passes":   loopPasses,
			"graceful": loopGraceful,
		}
	}
	if *mode == "live-ton" {
		out["ton_live"] = map[string]any{
			"enumeration_configured": tonEnumerationConfigured,
			"credentials_configured": tonCredentialsConfigured,
			"prices_required":        *tonPricesRequired,
			"prices_available":       tonSaleConfigured,
			"mappings_loaded":        tonMapping.Len(),
		}
	}
	code := exitOK
	if lastErr != nil {
		code = exitPassError
	}
	if *mode == "live-ton" {
		for _, task := range lastReport.Tasks {
			if task.Kind != "ton" {
				continue
			}
			if task.Error == scheduler.ErrLiveEndpointMissing.Error() {
				out["live_endpoint_missing"] = scheduler.LiveEndpointMissingDetail
				code = exitLiveMissing
			}
			if task.Error == scheduler.ErrResalePriceUnavailable.Error() {
				out["resale_price_unavailable"] = scheduler.ResalePriceUnavailableDetail
				code = exitLiveMissing
			}
		}
	}
	return out, code, lastErr
}

// bundleBenignConflicts reports whether every sink rejection was a
// same-ID/different-payload conflict on an entity or listing event for
// an item that already exists in the log (journal-replay re-emission
// with newer payload fields, e.g. custody/secondary price; or the same
// bundle re-applied after an interrupted first attempt whose appends
// already landed). The projector's seq + price_changed_at guards keep
// final state correct, so the apply is a success; any non-conflict
// rejection kind fails the pass.
func bundleBenignConflicts(outcome scheduler.SinkBatchResult) bool {
	if outcome.Rejected == 0 || outcome.Emitted == 0 || len(outcome.Errors) == 0 {
		return false
	}
	for _, e := range outcome.Errors {
		if e.Kind != "conflict" {
			return false
		}
		switch e.EventType {
		case "item.minted", "catalog.collection_added", "listing.created", "listing.price_changed":
		default:
			return false
		}
	}
	return true
}

// emitAgainstSnapshot converts a bundle against a snapshot file, or against
// nothing (a first observation).
func emitAgainstSnapshot(ctx context.Context, deps scheduler.Deps, bundle scheduler.BackfillBundle) (scheduler.BackfillReport, scheduler.SinkBatchResult, error) {
	snap, err := deps.Snapshots.Snapshot(ctx)
	if err != nil {
		return scheduler.BackfillReport{}, scheduler.SinkBatchResult{}, err
	}
	previousSupply := make(map[string]sources.Collection, len(snap.Collections))
	for _, c := range snap.Collections {
		previousSupply[c.GiftID] = sources.Collection{GiftID: c.GiftID, Issued: c.Issued, Total: c.Total}
	}
	var previousListings []sources.Listing
	for _, set := range snap.PreviousTelegram {
		previousListings = append(previousListings, set...)
	}
	return scheduler.EmitBackfillBundle(ctx, deps.Sink, bundle, previousSupply, previousListings, time.Now().UTC())
}

// passSummary builds the counts-only per-pass loop summary: pass
// number, timing, planner/task/event/enumeration counts and the
// safe pass error kind. It carries no gift ids, slugs, payloads or
// raw error text.
func passSummary(report scheduler.Report, passErr error, pass int) map[string]any {
	tasksOK, tasksFailed, tasksSkipped := 0, 0, 0
	for _, task := range report.Tasks {
		switch task.Status {
		case "ok":
			tasksOK++
		case "skipped":
			tasksSkipped++
		default:
			tasksFailed++
		}
	}
	return map[string]any{
		"pass":                     pass,
		"started_at":               report.StartedAt.Format(time.RFC3339Nano),
		"finished_at":              report.FinishedAt.Format(time.RFC3339Nano),
		"gaps":                     report.Gaps,
		"deferred":                 report.Deferred,
		"work":                     report.Work,
		"skipped":                  len(report.Skipped),
		"incidents":                len(report.Incidents),
		"tasks":                    len(report.Tasks),
		"tasks_ok":                 tasksOK,
		"tasks_failed":             tasksFailed,
		"tasks_skipped":            tasksSkipped,
		"events_emitted":           report.EventsEmitted,
		"sink_deduped":             report.SinkDeduped,
		"sink_rejected":            report.SinkRejected,
		"enumeration_observed":     report.EnumerationObserved,
		"enumeration_skipped":      report.EnumerationSkipped,
		"priced_observed":          report.PricedObserved,
		"sale_skipped_marketplace": report.SaleSkippedMarketplace,
		"sale_skipped_token":       report.SaleSkippedToken,
		"sale_skipped_price":       report.SaleSkippedPrice,
		"error_kind":               scheduler.PassErrorKind(passErr),
	}
}

func writePassSummary(w io.Writer, report scheduler.Report, passErr error, pass int) {
	data, err := json.Marshal(passSummary(report, passErr, pass))
	if err != nil {
		return
	}
	fmt.Fprintln(w, string(data))
}

func main() {
	out, code, err := run(os.Args[1:])
	if out != nil {
		data, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(data))
	}
	if err != nil && code == exitUsage {
		// DB configuration errors are safe to print verbatim: they name
		// LOCHIN_DATABASE_URL but never carry its value or any payload.
		if errors.Is(err, scheduler.ErrDatabaseConfig) {
			fmt.Fprintln(os.Stderr, "scheduler:", err.Error())
		} else {
			fmt.Fprintln(os.Stderr, "scheduler: invalid arguments or input; no source contacted")
		}
	}
	if err != nil && errors.Is(err, scheduler.ErrDatabaseUnreachable) {
		fmt.Fprintln(os.Stderr, "scheduler:", err.Error())
	}
	os.Exit(code)
}
