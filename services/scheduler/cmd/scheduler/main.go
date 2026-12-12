// Command scheduler runs bounded scheduler passes over replay/fixture
// sources (or the fail-closed live TON placeholder) and prints one
// JSON summary. It performs no live Telegram auth, persists no session,
// and reads no credentials: live MTProto polling stays gated on
// deployed session custody, and live TON enumeration stays gated on
// the missing paged endpoint (see scheduler.LiveEndpointMissingDetail).
//
// Modes:
//   - replay (default): telegram resale pages from -fixture JSON
//     (normalized listing observations, tg-ingest output shape).
//   - ton-fixture: TON resale pages from -fixture JSON.
//   - live-ton: attempts TON sweeps via LiveTONSource; every TON task
//     fails closed with the missing-endpoint error and the process
//     exits 3. No network call is made.
//
// -snapshot optionally loads a closed snapshot JSON (collections,
// attempts, previous active listings). Without it the pass plans from
// an empty snapshot (no gaps claimed) and sweeps nothing.
// -interval > 0 loops passes until interrupted (SIGINT/SIGTERM).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"

	"github.com/lochin-app/lochin/libs/sources"
	"github.com/lochin-app/lochin/services/scheduler"
)

const (
	exitOK          = 0
	exitPassError   = 1
	exitUsage       = 2
	exitLiveMissing = 3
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
	flags := flag.NewFlagSet("scheduler", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	mode := flags.String("mode", "replay", "replay | ton-fixture | live-ton")
	fixturePath := flags.String("fixture", "", "Listing fixture JSON (required for replay/ton-fixture)")
	snapshotPath := flags.String("snapshot", "", "Optional snapshot JSON (collections/attempts/previous listings)")
	maxRPS := flags.Float64("max-rps", 1, "Shared start-rate cap (default 1)")
	maxWork := flags.Int("max-work", 100, "Planner work limit per pass")
	pageSize := flags.Int("page-size", 100, "Resale page size")
	maxPages := flags.Int("max-pages", 20, "Max pages per sweep")
	maxItems := flags.Int("max-items", 0, "Max items per sweep (0 = page-size*max-pages)")
	callTimeout := flags.Duration("call-timeout", 20*time.Second, "Per-fetch timeout")
	interval := flags.Duration("interval", 0, "Loop interval; 0 runs a single pass")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		return nil, exitUsage, scheduler.ErrInvalid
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
	switch *mode {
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
		deps.TON = scheduler.LiveTONSource{}
	default:
		// telegram-live and any unknown mode are refused: live Telegram
		// needs deployed session custody, which does not exist yet.
		return nil, exitUsage, scheduler.ErrInvalid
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
	if *interval == 0 {
		cfg.LoopInterval = time.Second // unused for a single pass; keeps validation satisfied
	}

	ctx := context.Background()
	if *interval > 0 {
		var stop context.CancelFunc
		ctx, stop = signal.NotifyContext(ctx, os.Interrupt)
		defer stop()
	}

	var lastReport scheduler.Report
	var lastErr error
	report := func(r scheduler.Report) { lastReport = r }
	if *interval > 0 {
		lastErr = scheduler.Run(ctx, cfg, deps, report)
	} else {
		lastReport, lastErr = scheduler.SweepOnce(ctx, cfg, deps)
	}

	eventTypes := make([]string, 0)
	for _, ev := range sink.Events() {
		eventTypes = append(eventTypes, ev.EventType)
	}
	out := map[string]any{
		"mode":           *mode,
		"report":         lastReport,
		"events_emitted": len(eventTypes),
		"event_types":    eventTypes,
	}
	code := exitOK
	if lastErr != nil {
		code = exitPassError
	}
	if *mode == "live-ton" {
		for _, task := range lastReport.Tasks {
			if task.Kind == "ton" && task.Error == scheduler.ErrLiveEndpointMissing.Error() {
				out["live_endpoint_missing"] = scheduler.LiveEndpointMissingDetail
				code = exitLiveMissing
			}
		}
	}
	return out, code, lastErr
}

func main() {
	out, code, err := run(os.Args[1:])
	if out != nil {
		data, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(data))
	}
	if err != nil && code == exitUsage {
		fmt.Fprintln(os.Stderr, "scheduler: invalid arguments or input; no source contacted")
	}
	os.Exit(code)
}
