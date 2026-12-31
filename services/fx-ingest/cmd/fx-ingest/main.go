// Command fx-ingest is the FX tick writer (plan §6.7): fetch ticks,
// aggregate them to a per-(currency, observed_at) median, write
// fx_ticks idempotently.
//
// Modes (exactly one; default -once):
//
//	-once    one fetch+aggregate+write cycle, then exit
//	-loop    cycles every -interval (default 1s, plan cadence; clamped
//	         to >=1s) until SIGINT/SIGTERM
//
// Sources:
//
//	-source=spot  public Binance and Kraken spot order books
//	-source=file  JSON-lines replay file from -file or FX_FEED_FILE
//	-source=http  tick-array endpoints from FX_FEED_URLS (comma
//	              separated; >=2 required in median mode). URLs and
//	              credentials are env-only: FX_FEED_AUTH_HEADER /
//	              FX_FEED_AUTH_VALUE, never flags, never logged.
//
// -dry-run prints the would-write ticks (median applied) as JSON
// lines and touches no database (and therefore needs no DSN). Outside
// -dry-run LOCHIN_DATABASE_URL is required and fail-loud. Logs are
// counts-only JSON on stderr; the DSN, feed URLs and credential values
// never appear in them. Exit codes: 0 ok, 1 operational failure,
// 2 usage/configuration error.
package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/falcnio/falcn/services/fx-ingest"
	// Writer lives in the fxingest package; importing it registers
	// nothing by itself, but the blank pq import inside writer.go
	// registers the "postgres" driver.
)

const (
	exitOK    = 0
	exitFail  = 1
	exitUsage = 2
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	os.Exit(run(logger, os.Stdout, os.Getenv, os.Args[1:]))
}

func run(logger *slog.Logger, stdout io.Writer, getenv func(string) string, args []string) int {
	flags := flag.NewFlagSet("fx-ingest", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	once := flags.Bool("once", false, "run one cycle and exit (default)")
	loop := flags.Bool("loop", false, "run cycles until SIGINT/SIGTERM")
	interval := flags.Duration("interval", fxingest.DefaultInterval, "loop interval (clamped to >=1s)")
	sourceKind := flags.String("source", "", "file | http | spot (default: file if -file/FX_FEED_FILE set, else http if FX_FEED_URLS set)")
	filePath := flags.String("file", getenv(fxingest.EnvFeedFile), "JSON-lines tick file (file source; default FX_FEED_FILE)")
	minSources := flags.Int("min-sources", fxingest.DefaultMinSources, "distinct sources required per tick")
	allowSingle := flags.Bool("allow-single-source", false, "explicit single-source mode: write ticks from one feed (warned loudly)")
	disagreementBps := flags.Int("disagreement-bps", fxingest.DefaultDisagreementBps, "skip tick if retained sources spread by more than this (basis points of the lowest rate)")
	outlierBps := flags.Int("outlier-bps", fxingest.DefaultOutlierBps, "with >=3 sources, drop feeds deviating from the median by more than this (basis points; 0 disables)")
	httpTimeout := flags.Duration("http-timeout", fxingest.DefaultHTTPTimeout, "per-feed HTTP timeout")
	httpMaxBytes := flags.Int64("http-max-bytes", fxingest.DefaultHTTPMaxBytes, "per-feed HTTP response size cap")
	dryRun := flags.Bool("dry-run", false, "print would-write ticks (median applied); no database")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		logger.Error("fx-ingest invalid arguments", "error_kind", "usage")
		return exitUsage
	}
	if *once && *loop {
		logger.Error("fx-ingest -once and -loop are mutually exclusive", "error_kind", "usage")
		return exitUsage
	}
	// Resolve min-sources vs allow-single: an explicitly-set
	// -min-sources that contradicts the flag is a usage error rather
	// than a silently overridden operator choice.
	effectiveMin := *minSources
	if *allowSingle {
		minExplicit := false
		flags.Visit(func(f *flag.Flag) {
			if f.Name == "min-sources" {
				minExplicit = true
			}
		})
		if minExplicit && *minSources != 1 {
			logger.Error("fx-ingest -allow-single-source conflicts with -min-sources", "error_kind", "usage")
			return exitUsage
		}
		effectiveMin = 1
	}
	aggCfg := fxingest.AggregateConfig{
		MinSources:      effectiveMin,
		DisagreementBps: *disagreementBps,
		OutlierBps:      *outlierBps,
	}
	if err := aggCfg.Validate(); err != nil {
		logger.Error("fx-ingest aggregation configuration invalid", "error_kind", fxingest.ErrorKind(err))
		return exitUsage
	}

	kind := strings.TrimSpace(*sourceKind)
	if kind == "" {
		switch {
		case strings.TrimSpace(*filePath) != "":
			kind = "file"
		case strings.TrimSpace(getenv(fxingest.EnvFeedURLs)) != "":
			kind = "http"
		default:
			logger.Error("fx-ingest no source configured: set -source=file with -file/FX_FEED_FILE, or -source=http with FX_FEED_URLS", "error_kind", "feed_config")
			return exitUsage
		}
	}

	var source fxingest.FeedSource
	switch kind {
	case "spot":
		if effectiveMin != 2 || *filePath != "" {
			logger.Error("spot requires two GRAM observations and no replay file")
			return exitUsage
		}
		feed, err := fxingest.NewSpotSource(fxingest.HTTPFeedConfig{Timeout: *httpTimeout, MaxBytes: *httpMaxBytes})
		if err != nil {
			logger.Error("invalid spot configuration", "error_kind", fxingest.ErrorKind(err))
			return exitUsage
		}
		aggCfg.DirectUSDT = true
		source = feed
	case "file":
		feed, err := fxingest.NewFileFeedSource(*filePath)
		if err != nil {
			logger.Error("fx-ingest feed configuration invalid", "error_kind", fxingest.ErrorKind(err))
			return exitUsage
		}
		source = feed
	case "http":
		feed, err := fxingest.NewHTTPFeedsFromEnv(getenv, effectiveMin, fxingest.HTTPFeedConfig{
			Timeout:  *httpTimeout,
			MaxBytes: *httpMaxBytes,
		}, logger)
		if err != nil {
			logger.Error("fx-ingest feed configuration invalid", "error_kind", fxingest.ErrorKind(err))
			return exitUsage
		}
		source = feed
	default:
		logger.Error("fx-ingest unknown -source", "error_kind", "usage")
		return exitUsage
	}

	runner := &fxingest.Runner{
		Source:    source,
		Aggregate: aggCfg,
		DryRun:    *dryRun,
		DryRunOut: stdout,
		Logger:    logger,
	}

	if !*dryRun {
		dsn, err := fxingest.DSNFromEnv(getenv)
		if err != nil {
			logger.Error("fx-ingest requires LOCHIN_DATABASE_URL", "error_kind", fxingest.ErrorKind(err))
			return exitUsage
		}
		db, err := fxingest.OpenDB(context.Background(), dsn)
		if err != nil {
			logger.Error("fx-ingest database unreachable", "error_kind", fxingest.ErrorKind(err))
			return exitFail
		}
		defer db.Close()
		writer, err := fxingest.NewWriter(db)
		if err != nil {
			logger.Error("fx-ingest writer configuration invalid", "error_kind", fxingest.ErrorKind(err))
			return exitUsage
		}
		runner.Writer = writer
	}

	if !*loop {
		// -once (or default): one cycle; a cycle failure is an exit.
		stats, err := runner.RunOnce(context.Background())
		_ = stats
		if err != nil {
			if errors.Is(err, fxingest.ErrFeedConfig) || errors.Is(err, fxingest.ErrAggregateConfig) {
				logger.Error("fx-ingest cycle failed", "error_kind", fxingest.ErrorKind(err))
				return exitUsage
			}
			logger.Error("fx-ingest cycle failed", "error_kind", fxingest.ErrorKind(err))
			return exitFail
		}
		return exitOK
	}

	if *interval < fxingest.MinInterval {
		logger.Warn("fx-ingest interval clamped to plan cadence", "interval_ms", fxingest.MinInterval.Milliseconds())
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runner.Run(ctx, *interval); err != nil {
		logger.Error("fx-ingest loop failed", "error_kind", fxingest.ErrorKind(err))
		return exitFail
	}
	logger.Info("fx-ingest stopped")
	return exitOK
}
