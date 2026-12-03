// source-fixture runs synthetic test sources, never live upstream adapters.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/lochin-app/lochin/tests/fakes"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8090", "HTTP listen address")
	kind := flag.String("kind", "telegram", "synthetic source family: telegram or ton")
	provider := flag.String("provider", "", "synthetic provider label")
	health := flag.String("healthcheck", "", "check liveness and the fixture marker, then exit")
	flag.Parse()
	if *health != "" {
		client := &http.Client{Timeout: 2 * time.Second}
		response, err := client.Get(*health)
		if err != nil {
			os.Exit(1)
		}
		defer response.Body.Close()
		if response.StatusCode != 200 || response.Header.Get(fakes.DatasetHeader) != fakes.DatasetID {
			os.Exit(1)
		}
		return
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	handler, err := fakes.NewHandler(*kind, *provider)
	if err != nil {
		logger.Error("fixture configuration invalid")
		os.Exit(2)
	}
	server := &http.Server{Addr: *addr, Handler: handler, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	logger.Info("synthetic source starting", "kind", *kind, "dataset", fakes.DatasetID)
	select {
	case err := <-failed:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("fixture server failed")
			os.Exit(1)
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if server.Shutdown(shutdown) != nil {
			_ = server.Close()
		}
	}
}
