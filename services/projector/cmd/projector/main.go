// Command projector is the Lochin pipeline runner binary.
//
// Default mode runs the checkpointed projector loop until SIGINT/SIGTERM.
// -once drains pending batches and exits. -replay replays recorded
// fixtures through normalize -> eventstore.Append -> projector.Apply;
// with -dry-run it only plans (no database, no writes) and prints the
// plan counts. Configuration is env-only (LOCHIN_DATABASE_URL required
// outside dry-run, LOCHIN_PROJECTOR_* tuning); fixture paths and modes
// are flags, credentials never are.
package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "github.com/lib/pq"

	"github.com/lochin-app/lochin/libs/events"
	"github.com/lochin-app/lochin/libs/eventstore"
	libsprojector "github.com/lochin-app/lochin/libs/projector"
	projectorrunner "github.com/lochin-app/lochin/services/projector"
)

type pathList []string

func (p *pathList) String() string { return strings.Join(*p, ",") }

func (p *pathList) Set(value string) error {
	*p = append(*p, value)
	return nil
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	os.Exit(run(logger, os.Args[1:]))
}

func run(logger *slog.Logger, args []string) int {
	flags := flag.NewFlagSet("projector", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	var replayPaths pathList
	flags.Var(&replayPaths, "replay", "recorded fixture file or directory (repeatable)")
	dryRun := flags.Bool("dry-run", false, "with -replay: plan only, no database access")
	once := flags.Bool("once", false, "runner mode: drain pending batches once and exit")
	mintOrigin := flags.String("mint-origin", events.OriginUpgrade, "item.minted origin for non-crafted recorded gifts (auction|upgrade|craft)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "projector: unexpected positional arguments")
		return 2
	}
	if *dryRun && len(replayPaths) == 0 {
		fmt.Fprintln(os.Stderr, "projector: -dry-run requires -replay")
		return 2
	}
	if *once && len(replayPaths) > 0 {
		fmt.Fprintln(os.Stderr, "projector: -once cannot combine with -replay")
		return 2
	}

	cfg, err := projectorrunner.ConfigFromEnv()
	if err != nil {
		logger.Error("projector configuration invalid", "error_kind", projectorrunner.ErrorKind(err))
		return 2
	}
	cfg.Logger = logger

	if len(replayPaths) > 0 {
		return runReplay(logger, cfg, replayPaths, *dryRun, *mintOrigin)
	}
	return runLoop(logger, cfg, *once)
}

func runLoop(logger *slog.Logger, cfg projectorrunner.Config, once bool) int {
	if err := cfg.Validate(true); err != nil {
		logger.Error("projector requires LOCHIN_DATABASE_URL", "error_kind", projectorrunner.ErrorKind(err))
		return 2
	}
	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		logger.Error("projector database open failed", "error_kind", projectorrunner.ErrorKind(err))
		return 1
	}
	defer db.Close()
	// One startup probe: an unreachable database is logged loudly, then
	// the loop's peek/apply backoff keeps retrying until shutdown rather
	// than the process silently exiting (or silently working).
	pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	pingErr := db.PingContext(pingCtx)
	cancel()
	if pingErr != nil {
		logger.Warn("projector database unreachable at startup; retrying with backoff",
			"error_kind", projectorrunner.ErrorKind(pingErr))
	}
	applier, err := libsprojector.New(db)
	if err != nil {
		logger.Error("projector construction failed", "error_kind", projectorrunner.ErrorKind(err))
		return 1
	}
	peeker, err := projectorrunner.NewDBPeeker(db)
	if err != nil {
		logger.Error("projector peeker construction failed", "error_kind", projectorrunner.ErrorKind(err))
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if once {
		applied, skipped, drainErr := projectorrunner.ApplyUntilDrained(ctx, applier, cfg.BatchSize)
		logger.Info("projector drain complete", "applied", applied, "skipped", skipped)
		if drainErr != nil {
			if ctx.Err() != nil {
				return 0
			}
			logger.Error("projector drain failed", "error_kind", projectorrunner.ErrorKind(drainErr))
			return 1
		}
		return 0
	}
	runner, err := projectorrunner.NewRunner(applier, peeker, cfg)
	if err != nil {
		logger.Error("projector runner construction failed", "error_kind", projectorrunner.ErrorKind(err))
		return 2
	}
	logger.Info("projector runner starting", "batch_size", cfg.BatchSize,
		"poll_interval_ms", cfg.PollInterval.Milliseconds(), "live_ingestion", false)
	if err := runner.Run(ctx); err != nil {
		logger.Error("projector runner failed", "error_kind", projectorrunner.ErrorKind(err))
		return 1
	}
	logger.Info("projector runner stopped")
	return 0
}

func runReplay(logger *slog.Logger, cfg projectorrunner.Config, paths []string, dryRun bool, mintOrigin string) int {
	plan, err := projectorrunner.LoadPlan(paths, projectorrunner.ReplayOptions{MintOrigin: mintOrigin, BatchSize: cfg.BatchSize})
	if err != nil {
		// Fixture-load errors are constructed by this package from file
		// basenames and schema names only (no values), so they are safe
		// and necessary operator diagnostics on stderr.
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	if dryRun {
		logger.Info("replay dry-run plan", projectorrunner.SummaryAttrs(plan.Summary(), true)...)
		for _, skip := range plan.TonSkips {
			logger.Info("replay ton bundle skipped", "file", skip.File, "reasons", skip.Reasons)
		}
		return 0
	}
	if err := cfg.Validate(true); err != nil {
		logger.Error("replay requires LOCHIN_DATABASE_URL", "error_kind", projectorrunner.ErrorKind(err))
		return 2
	}
	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		logger.Error("replay database open failed", "error_kind", projectorrunner.ErrorKind(err))
		return 1
	}
	defer db.Close()
	pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	pingErr := db.PingContext(pingCtx)
	cancel()
	if pingErr != nil {
		logger.Error("replay database unreachable", "error_kind", projectorrunner.ErrorKind(pingErr))
		return 1
	}
	store, err := eventstore.New(db)
	if err != nil {
		logger.Error("replay event store construction failed", "error_kind", projectorrunner.ErrorKind(err))
		return 1
	}
	applier, err := libsprojector.New(db)
	if err != nil {
		logger.Error("replay projector construction failed", "error_kind", projectorrunner.ErrorKind(err))
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	summary, err := projectorrunner.Replay(ctx, plan, store, applier)
	logger.Info("replay complete", projectorrunner.SummaryAttrs(summary, false)...)
	if err != nil {
		if ctx.Err() != nil {
			return 0
		}
		logger.Error("replay failed", "error_kind", projectorrunner.ErrorKind(err))
		return 1
	}
	return 0
}
