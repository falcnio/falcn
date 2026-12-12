// Command typesense-indexer backfills the ADR 0030 MVP stopgap Typesense
// collection from the Postgres projection (see
// docs/verification/2026-12-12-phase1-typesense-indexer.md). It is not the
// Hot Index target engine and must not be read as one.
//
// Env contract (mirrors the gateway's Typesense wiring):
//
//	LOCHIN_DATABASE_URL            Postgres DSN (required; in -dry-run it
//	                               only enables real sample documents)
//	LOCHIN_TYPESENSE_URL           Typesense base URL (required unless -dry-run)
//	LOCHIN_TYPESENSE_API_KEY_FILE  external API-key file (required unless
//	                               -dry-run; contents trimmed, never logged,
//	                               never accepted as a flag/plain env value)
//	LOCHIN_TYPESENSE_COLLECTION    optional, default "items" (gateway default)
//
// Flags:
//
//	-batch N     documents per import request (default 1000)
//	-limit N     cap rows read (0 = unlimited; use for smoke runs)
//	-timeout D   per-request Typesense timeout (default 120s)
//	-backoff D   wait before the single per-batch retry on 429/5xx (default 1s)
//	-create      create the collection first (POST /collections, bench shape;
//	             HTTP 409 already-exists is tolerated)
//	-dry-run     print the schema JSON, then mapped sample documents as
//	             NDJSON; no Typesense network calls at all (and no API key
//	             needed). With LOCHIN_DATABASE_URL set the samples are real
//	             projected rows (bounded by -limit); without it, schema only.
//
// Logs are counts-only JSON on stderr. Exit codes: 0 ok, 1 operational
// failure, 2 usage/configuration error.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "github.com/lib/pq"

	"github.com/lochin-app/lochin/services/typesense-indexer"
)

const (
	exitOK    = 0
	exitFail  = 1
	exitUsage = 2
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	os.Exit(run(logger, os.Stdout, os.Getenv, os.ReadFile, os.Args[1:]))
}

func run(logger *slog.Logger, stdout io.Writer, getenv func(string) string, readFile func(string) ([]byte, error), args []string) int {
	flags := flag.NewFlagSet("typesense-indexer", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	batch := flags.Int("batch", typesenseindexer.DefaultBatchSize, "documents per import request")
	limit := flags.Int64("limit", 0, "cap rows read (0 = unlimited; smoke runs)")
	timeout := flags.Duration("timeout", typesenseindexer.DefaultClientTimeout, "per-request typesense timeout")
	backoff := flags.Duration("backoff", time.Second, "wait before the single per-batch retry on 429/5xx")
	create := flags.Bool("create", false, "create the collection first (idempotent; 409 tolerated)")
	dryRun := flags.Bool("dry-run", false, "print schema + mapped sample documents; no typesense network calls")
	if err := flags.Parse(args); err != nil || flags.NArg() != 0 {
		logger.Error("typesense-indexer invalid arguments", "error_kind", "usage")
		return exitUsage
	}
	if *batch < 1 || *limit < 0 || *timeout <= 0 || *backoff < 0 {
		logger.Error("typesense-indexer invalid flag values", "error_kind", "usage")
		return exitUsage
	}
	if *create && *dryRun {
		logger.Error("typesense-indexer -create cannot be combined with -dry-run", "error_kind", "usage")
		return exitUsage
	}
	collection, err := collectionFromEnv(getenv)
	if err != nil {
		logger.Error("typesense-indexer collection misconfigured", "error_kind", "usage", "error", err)
		return exitUsage
	}
	schema := typesenseindexer.CollectionSchemaFor(collection)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *dryRun {
		schemaJSON, err := json.MarshalIndent(schema, "", "  ")
		if err != nil {
			logger.Error("typesense-indexer schema encode failed", "error_kind", "usage")
			return exitUsage
		}
		fmt.Fprintln(stdout, string(schemaJSON))
		runner := &typesenseindexer.Runner{
			BatchSize: *batch,
			Limit:     *limit,
			DryRun:    true,
			DryRunOut: stdout,
			Logger:    logger,
		}
		if dsn := strings.TrimSpace(getenv("LOCHIN_DATABASE_URL")); dsn != "" {
			db, err := openDB(ctx, dsn)
			if err != nil {
				logger.Error("typesense-indexer database unreachable", "error_kind", "database")
				return exitFail
			}
			defer db.Close()
			source, err := typesenseindexer.NewDBRowSource(db)
			if err != nil {
				logger.Error("typesense-indexer row source invalid", "error_kind", "usage")
				return exitUsage
			}
			runner.Source = source
		}
		stats, err := runner.Run(ctx)
		logStats(logger, stats, true)
		if err != nil {
			logger.Error("typesense-indexer dry-run failed", "error_kind", "operational")
			return exitFail
		}
		return exitOK
	}

	dsn := strings.TrimSpace(getenv("LOCHIN_DATABASE_URL"))
	if dsn == "" {
		logger.Error("typesense-indexer requires LOCHIN_DATABASE_URL", "error_kind", "usage")
		return exitUsage
	}
	tsCfg, err := typesenseConfigFromEnv(getenv, readFile, *timeout)
	if err != nil {
		logger.Error("typesense-indexer typesense misconfigured", "error_kind", "usage", "error", err)
		return exitUsage
	}
	db, err := openDB(ctx, dsn)
	if err != nil {
		logger.Error("typesense-indexer database unreachable", "error_kind", "database")
		return exitFail
	}
	defer db.Close()
	source, err := typesenseindexer.NewDBRowSource(db)
	if err != nil {
		logger.Error("typesense-indexer row source invalid", "error_kind", "usage")
		return exitUsage
	}
	client, err := typesenseindexer.NewClient(tsCfg)
	if err != nil {
		logger.Error("typesense-indexer typesense client invalid", "error_kind", "usage", "error", err)
		return exitUsage
	}
	runner := &typesenseindexer.Runner{
		Source:           source,
		Client:           client,
		BatchSize:        *batch,
		Limit:            *limit,
		RetryBackoff:     *backoff,
		CreateCollection: *create,
		Logger:           logger,
	}
	stats, err := runner.Run(ctx)
	logStats(logger, stats, false)
	if err != nil {
		logger.Error("typesense-indexer run failed", "error_kind", errorKindOf(err))
		return exitFail
	}
	return exitOK
}

func logStats(logger *slog.Logger, stats typesenseindexer.Stats, dryRun bool) {
	logger.Info("typesense-indexer complete",
		"rows_read", stats.RowsRead,
		"documents", stats.Documents,
		"batches", stats.Batches,
		"retries", stats.Retries,
		"skipped_overflow", stats.SkippedOverflow,
		"skipped_invalid", stats.SkippedInvalid,
		"dry_run", dryRun,
	)
}

// errorKindOf reduces an error to a log-safe kind (typed client kind or
// "operational"); error strings from the client never carry credentials,
// but only the kind is logged regardless.
func errorKindOf(err error) string {
	var ce *typesenseindexer.ClientError
	if errors.As(err, &ce) {
		return string(ce.Kind)
	}
	return "operational"
}

// openDB opens the pool (bounded, sequential backfill) and pings it with a
// short startup bound so misconfiguration fails loud before any import.
func openDB(ctx context.Context, dsn string) (*sql.DB, error) {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(5)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// collectionFromEnv resolves LOCHIN_TYPESENSE_COLLECTION (default
// DefaultCollection) with the gateway client's name rule.
func collectionFromEnv(getenv func(string) string) (string, error) {
	collection := strings.TrimSpace(getenv("LOCHIN_TYPESENSE_COLLECTION"))
	if collection == "" {
		return typesenseindexer.DefaultCollection, nil
	}
	if !typesenseindexer.ValidCollectionName(collection) {
		return "", fmt.Errorf("LOCHIN_TYPESENSE_COLLECTION is invalid")
	}
	return collection, nil
}

// typesenseConfigFromEnv builds the import-client config the same way the
// gateway builds its search config: URL from env, API key only from the
// external file named by LOCHIN_TYPESENSE_API_KEY_FILE (trimmed), never
// logged.
func typesenseConfigFromEnv(getenv func(string) string, readFile func(string) ([]byte, error), timeout time.Duration) (typesenseindexer.ClientConfig, error) {
	baseURL := strings.TrimSpace(getenv("LOCHIN_TYPESENSE_URL"))
	if baseURL == "" {
		return typesenseindexer.ClientConfig{}, fmt.Errorf("LOCHIN_TYPESENSE_URL is required")
	}
	keyFile := strings.TrimSpace(getenv("LOCHIN_TYPESENSE_API_KEY_FILE"))
	if keyFile == "" {
		return typesenseindexer.ClientConfig{}, fmt.Errorf("LOCHIN_TYPESENSE_API_KEY_FILE is required")
	}
	data, err := readFile(keyFile)
	if err != nil {
		return typesenseindexer.ClientConfig{}, fmt.Errorf("read LOCHIN_TYPESENSE_API_KEY_FILE: %w", err)
	}
	apiKey := strings.TrimSpace(string(data))
	if apiKey == "" {
		return typesenseindexer.ClientConfig{}, fmt.Errorf("LOCHIN_TYPESENSE_API_KEY_FILE contains an empty API key")
	}
	collection, err := collectionFromEnv(getenv)
	if err != nil {
		return typesenseindexer.ClientConfig{}, err
	}
	return typesenseindexer.ClientConfig{
		BaseURL:    baseURL,
		APIKey:     apiKey,
		Collection: collection,
		Timeout:    timeout,
	}, nil
}
