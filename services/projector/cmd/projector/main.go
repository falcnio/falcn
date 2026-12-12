// Command projector is the Lochin pipeline runner binary.
//
// Default mode runs the checkpointed projector loop until SIGINT/SIGTERM.
// -once drains pending batches and exits. -replay replays recorded
// fixtures through normalize -> eventstore.Append -> projector.Apply;
// with -dry-run it only plans (no database, no writes) and prints the
// plan counts. -rebuild is the guarded in-place projection rebuild
// (clear projector-written tables, reset the checkpoint, replay the
// durable log): it requires LOCHIN_ALLOW_PROJECTION_REBUILD=1, an
// exact -confirm-dbname match and a -reason, and mutually excludes
// the loop/-once/-replay modes; with -dry-run it only reports the
// would-be-cleared counts and checkpoint (read-only, still needs the
// database). Configuration is env-only (LOCHIN_DATABASE_URL required
// outside replay dry-run, LOCHIN_PROJECTOR_* tuning); fixture paths
// and modes are flags, credentials never are.
package main

import (
	"context"
	"database/sql"
	"errors"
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
	dryRun := flags.Bool("dry-run", false, "with -replay: plan only, no database access; with -rebuild: report would-clear counts only")
	once := flags.Bool("once", false, "runner mode: drain pending batches once and exit")
	rebuild := flags.Bool("rebuild", false, "guarded in-place projection rebuild: clear projected tables, reset checkpoint, replay events (requires LOCHIN_ALLOW_PROJECTION_REBUILD=1, -confirm-dbname, -reason)")
	confirmDBName := flags.String("confirm-dbname", "", "exact database name confirmation, required with -rebuild")
	reason := flags.String("reason", "", "non-empty operator reason recorded in logs, required with -rebuild")
	mintOrigin := flags.String("mint-origin", events.OriginUpgrade, "item.minted origin for non-crafted recorded gifts (auction|upgrade|craft)")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "projector: unexpected positional arguments")
		return 2
	}
	if *dryRun && len(replayPaths) == 0 && !*rebuild {
		fmt.Fprintln(os.Stderr, "projector: -dry-run requires -replay or -rebuild")
		return 2
	}
	if *once && len(replayPaths) > 0 {
		fmt.Fprintln(os.Stderr, "projector: -once cannot combine with -replay")
		return 2
	}
	if *rebuild && *once {
		fmt.Fprintln(os.Stderr, "projector: -rebuild cannot combine with -once")
		return 2
	}
	if *rebuild && len(replayPaths) > 0 {
		fmt.Fprintln(os.Stderr, "projector: -rebuild cannot combine with -replay")
		return 2
	}
	if !*rebuild && (*confirmDBName != "" || *reason != "") {
		fmt.Fprintln(os.Stderr, "projector: -confirm-dbname and -reason require -rebuild")
		return 2
	}

	cfg, err := projectorrunner.ConfigFromEnv()
	if err != nil {
		logger.Error("projector configuration invalid", "error_kind", projectorrunner.ErrorKind(err))
		return 2
	}
	cfg.Logger = logger

	if *rebuild {
		return runRebuild(logger, cfg, *confirmDBName, *reason, *dryRun)
	}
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

// rebuildGuardKind reduces a rebuild guard refusal to a fixed class
// token for logs (never the operator's reason or any DSN fragment).
func rebuildGuardKind(err error) string {
	switch {
	case errors.Is(err, projectorrunner.ErrRebuildNotAllowed):
		return "rebuild_not_allowed"
	case errors.Is(err, projectorrunner.ErrRebuildDBNameMismatch):
		return "rebuild_dbname_mismatch"
	case errors.Is(err, projectorrunner.ErrRebuildReasonRequired):
		return "rebuild_reason_required"
	default:
		return projectorrunner.ErrorKind(err)
	}
}

func isRebuildGuardError(err error) bool {
	return errors.Is(err, projectorrunner.ErrRebuildNotAllowed) ||
		errors.Is(err, projectorrunner.ErrRebuildDBNameMismatch) ||
		errors.Is(err, projectorrunner.ErrRebuildReasonRequired)
}

// runRebuild is the -rebuild mode: a guarded in-place clear+reset and
// replay. Guard refusals exit 2 (usage-style, like a missing DSN);
// operational failures exit 1. A replay interrupted after the clear
// commit exits 1 honestly: the checkpoint is behind the tail and the
// next loop/-once/-rebuild run resumes the replay from the log.
func runRebuild(logger *slog.Logger, cfg projectorrunner.Config, confirmDBName, reason string, dryRun bool) int {
	if err := cfg.Validate(true); err != nil {
		logger.Error("rebuild requires LOCHIN_DATABASE_URL", "error_kind", projectorrunner.ErrorKind(err))
		return 2
	}
	opts := projectorrunner.RebuildOptions{
		AllowRebuild:  projectorrunner.RebuildAllowedFromLookup(os.Getenv),
		ConfirmDBName: confirmDBName,
		Reason:        reason,
		DryRun:        dryRun,
		BatchSize:     cfg.BatchSize,
	}
	// Fail-fast pre-check against the DSN's database name; Rebuild
	// re-verifies against current_database() on the live connection,
	// which is authoritative. An unparseable DSN refuses the rebuild
	// rather than guessing the target database.
	dsnDBName, parseErr := projectorrunner.DBNameFromDSN(cfg.DatabaseURL)
	if parseErr != nil {
		logger.Error("projection rebuild refused: cannot determine database name from DSN",
			"error_kind", projectorrunner.ErrorKind(parseErr))
		return 2
	}
	if err := projectorrunner.ValidateRebuildGuards(opts.AllowRebuild, confirmDBName, reason, dsnDBName); err != nil {
		logger.Error("projection rebuild refused", "error_kind", rebuildGuardKind(err))
		return 2
	}
	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		logger.Error("rebuild database open failed", "error_kind", projectorrunner.ErrorKind(err))
		return 1
	}
	defer db.Close()
	pingCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	pingErr := db.PingContext(pingCtx)
	cancel()
	if pingErr != nil {
		logger.Error("rebuild database unreachable", "error_kind", projectorrunner.ErrorKind(pingErr))
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The reason is recorded in logs only (no new table); DBName here
	// is the confirmed name, identical to the DSN/live name by the
	// guard checks above. Counts only beyond this point.
	logger.Info("projection rebuild starting", "dry_run", dryRun, "dbname", confirmDBName, "reason", reason)
	result, err := projectorrunner.Rebuild(ctx, db, opts)
	if err != nil {
		if isRebuildGuardError(err) {
			logger.Error("projection rebuild refused", "error_kind", rebuildGuardKind(err))
			return 2
		}
		logger.Error("projection rebuild failed", append([]any{"error_kind", projectorrunner.ErrorKind(err)}, projectorrunner.RebuildAttrs(result)...)...)
		return 1
	}
	logger.Info("projection rebuild complete", projectorrunner.RebuildAttrs(result)...)
	return 0
}
