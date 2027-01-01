package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	_ "github.com/lib/pq"

	gateway "github.com/falcnio/falcn/services/api-gateway"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	healthURL := flag.String("healthcheck", "", "check a local liveness URL and exit")
	addr := os.Getenv("LOCHIN_HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	flag.StringVar(&addr, "addr", addr, "HTTP listen address")
	flag.Parse()
	if *healthURL != "" {
		client := &http.Client{Timeout: 2 * time.Second}
		response, err := client.Get(*healthURL)
		if err != nil {
			os.Exit(1)
		}
		_ = response.Body.Close()
		if response.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		return
	}
	options := gateway.Options{Logger: logger}
	// API keys (comma-separated LOCHIN_API_KEYS, env only — never logged).
	// When no keys are configured, data routes deny requests by default;
	// LOCHIN_ALLOW_INSECURE_NO_AUTH=1 is the explicit dev-only opt-out.
	for _, key := range strings.Split(os.Getenv("LOCHIN_API_KEYS"), ",") {
		if key = strings.TrimSpace(key); key != "" {
			options.APIKeys = append(options.APIKeys, key)
		}
	}
	options.MediaDir = os.Getenv("LOCHIN_MEDIA_DIR")
	options.AllowInsecureNoAuth = os.Getenv("LOCHIN_ALLOW_INSECURE_NO_AUTH") == "1"
	switch {
	case len(options.APIKeys) > 0:
		logger.Info("api key auth enabled", "keys", len(options.APIKeys))
	case options.AllowInsecureNoAuth:
		logger.Warn("WARNING: LOCHIN_ALLOW_INSECURE_NO_AUTH=1 set with no API keys; data routes are UNAUTHENTICATED (dev only)")
	default:
		logger.Warn("no API keys configured (LOCHIN_API_KEYS unset); data routes will deny requests until keys are configured or LOCHIN_ALLOW_INSECURE_NO_AUTH=1 is set explicitly")
	}
	// Coverage is served only from a connected projection. Without
	// LOCHIN_DATABASE_URL the gateway stays in foundation mode and coverage
	// honestly returns 503; a configured but unreachable database likewise
	// leaves coverage disabled rather than fabricating readiness.
	if dsn := os.Getenv("LOCHIN_DATABASE_URL"); dsn != "" {
		db, err := sql.Open("postgres", dsn)
		if err == nil {
			// Bound the pool shared by coverage/items/names sources
			// (mirrored in the gateway DB source constructors).
			db.SetMaxOpenConns(25)
			db.SetMaxIdleConns(5)
			db.SetConnMaxLifetime(5 * time.Minute)
			db.SetConnMaxIdleTime(5 * time.Minute)
			pingCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			pingErr := db.PingContext(pingCtx)
			cancel()
			if pingErr == nil {
				if source, sourceErr := gateway.NewDBcoverageSource(db); sourceErr == nil {
					options.Coverage = source
					options.EnableCoverage = true
				}
				if itemSource, sourceErr := gateway.NewDBItemSource(db); sourceErr == nil {
					options.Items = itemSource
					if socket := os.Getenv("LOCHIN_TELEGRAM_REFRESH_SOCKET"); socket != "" {
						if len(options.APIKeys) == 0 {
							logger.Error("Telegram refresh requires gateway API keys")
							os.Exit(1)
						}
						options.TelegramRefresh, sourceErr = gateway.NewTelegramRefresh(itemSource, socket)
						if sourceErr != nil {
							logger.Error("Telegram refresh configuration unavailable")
							os.Exit(1)
						}
					}
				}
				if os.Getenv("LOCHIN_FRAGMENT_SEARCH") != "off" {
					options.Fragment = gateway.NewFragmentSearch()
					options.Fragment.Logger = logger
					storeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
					store, storeErr := gateway.NewDBFragmentStore(storeCtx, db)
					cancel()
					if storeErr != nil {
						logger.Warn("Fragment data is not stored", "error", storeErr)
					} else {
						options.Fragment.Store = store
					}
				}
				chainCtx, chainCancel := context.WithTimeout(context.Background(), 2*time.Second)
				chainStore, chainErr := gateway.NewDBChainStore(chainCtx, db)
				chainCancel()
				if chainErr != nil {
					logger.Warn("gift chain history is unavailable", "error", chainErr)
				} else if chain, err := gateway.NewChainHistory(os.Getenv("LOCHIN_TONCENTER_API_KEY"), chainStore); err != nil {
					logger.Error("gift chain history is unavailable: LOCHIN_TONCENTER_API_KEY is malformed")
				} else {
					chain.Logger = logger
					options.Chain = chain
				}
				if keys, sourceErr := gateway.NewDBKeyStore(db); sourceErr == nil {
					options.Keys = keys
				}
				if nameSource, sourceErr := gateway.NewDBNameSource(db); sourceErr == nil {
					options.Names = nameSource
				}
				if fxSource, sourceErr := gateway.NewDBFxSource(db); sourceErr == nil {
					options.Fx = fxSource
				}
			} else {
				logger.Warn("coverage database unreachable; coverage disabled", "error", pingErr)
			}
		}
		if options.EnableCoverage {
			defer db.Close()
		} else if db != nil {
			db.Close()
		}
	}
	// Search backend selection (ADR 0030 stopgap): postgres is the default;
	// typesense wraps the DB item source for Search only. Misconfiguration
	// (unknown backend, missing URL/key file, invalid client config, or no DB
	// source to wrap) fails loud at startup. An unreachable Typesense is the
	// availability analogue of the DB ping gate above: log loudly, keep the
	// adapter wired (search then returns honest 503s, status shows
	// features.search=false via Ready) and keep serving DB-backed routes.
	searchBackend, backendErr := searchBackendFromEnv(os.Getenv)
	if backendErr != nil {
		logger.Error("search backend misconfigured", "error", backendErr)
		os.Exit(1)
	}
	if searchBackend == "typesense" {
		if options.Items == nil {
			logger.Error("search backend misconfigured: LOCHIN_SEARCH_BACKEND=typesense requires a database item source (set LOCHIN_DATABASE_URL)")
			os.Exit(1)
		}
		tsConfig, configErr := typesenseConfigFromEnv(os.Getenv, os.ReadFile)
		if configErr != nil {
			logger.Error("search backend misconfigured", "error", configErr)
			os.Exit(1)
		}
		wrappedSource, sourceErr := gateway.NewTypesenseItemSource(options.Items, tsConfig)
		if sourceErr != nil {
			logger.Error("search backend misconfigured", "error", sourceErr)
			os.Exit(1)
		}
		pingCtx, pingCancel := context.WithTimeout(context.Background(), 2*time.Second)
		pingErr := wrappedSource.Ping(pingCtx)
		pingCancel()
		if pingErr != nil {
			logger.Error("typesense search backend unreachable at startup; search will return 503 until it is reachable (other routes use the database projection)", "error", pingErr)
		}
		options.Items = wrappedSource
		logger.Info("search backend enabled", "backend", "typesense", "collection", tsConfig.Collection)
	}
	// WriteTimeout must exceed the widest DB budget (searchQueryTimeout,
	// 20s): Go applies it as an absolute deadline from header-read to
	// response-complete, so a 10s write timeout closed the socket under
	// slow-but-legitimate search/list queries instead of letting the
	// handler answer (503 or 200) within its DB budget.
	server := &http.Server{
		Addr: addr, Handler: gateway.New(options),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	logger.Info("gateway starting", "addr", addr, "mode", "foundation")
	if options.Fragment != nil && options.Fragment.Store != nil && os.Getenv("LOCHIN_FRAGMENT_COLLECT") != "off" {
		go options.Fragment.Collect(ctx)
	}
	serverError := make(chan error, 1)
	go func() { serverError <- server.ListenAndServe() }()
	select {
	case err := <-serverError:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("gateway failed to start", "error", err)
			os.Exit(1)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			logger.Error("graceful shutdown failed")
			_ = server.Close()
		}
	}
}

// searchBackendFromEnv resolves LOCHIN_SEARCH_BACKEND: unset/empty and
// "postgres" select the DB search path; "typesense" wraps it (ADR 0030).
func searchBackendFromEnv(getenv func(string) string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(getenv("LOCHIN_SEARCH_BACKEND"))) {
	case "", "postgres":
		return "postgres", nil
	case "typesense":
		return "typesense", nil
	}
	return "", fmt.Errorf("LOCHIN_SEARCH_BACKEND must be \"postgres\" or \"typesense\"")
}

// typesenseConfigFromEnv builds the Typesense client config for the
// typesense backend. The API key is read from the external file named by
// LOCHIN_TYPESENSE_API_KEY_FILE (never from a flag or a plain env value) and
// trimmed of surrounding whitespace/newlines. LOCHIN_TYPESENSE_COLLECTION is
// optional and defaults to the gateway client's "items" collection.
func typesenseConfigFromEnv(getenv func(string) string, readFile func(string) ([]byte, error)) (gateway.TypesenseConfig, error) {
	baseURL := strings.TrimSpace(getenv("LOCHIN_TYPESENSE_URL"))
	if baseURL == "" {
		return gateway.TypesenseConfig{}, fmt.Errorf("LOCHIN_TYPESENSE_URL is required when LOCHIN_SEARCH_BACKEND=typesense")
	}
	keyFile := strings.TrimSpace(getenv("LOCHIN_TYPESENSE_API_KEY_FILE"))
	if keyFile == "" {
		return gateway.TypesenseConfig{}, fmt.Errorf("LOCHIN_TYPESENSE_API_KEY_FILE is required when LOCHIN_SEARCH_BACKEND=typesense")
	}
	data, err := readFile(keyFile)
	if err != nil {
		return gateway.TypesenseConfig{}, fmt.Errorf("read LOCHIN_TYPESENSE_API_KEY_FILE: %w", err)
	}
	apiKey := strings.TrimSpace(string(data))
	if apiKey == "" {
		return gateway.TypesenseConfig{}, fmt.Errorf("LOCHIN_TYPESENSE_API_KEY_FILE contains an empty API key")
	}
	collection := strings.TrimSpace(getenv("LOCHIN_TYPESENSE_COLLECTION"))
	if collection == "" {
		collection = "items"
	}
	return gateway.TypesenseConfig{
		BaseURL:    baseURL,
		APIKey:     apiKey,
		Collection: collection,
	}, nil
}
