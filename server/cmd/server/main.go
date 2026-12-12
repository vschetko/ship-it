// Command server runs the Ship It! HTTP and WebSocket server.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/vschetko/ship-it/server/internal/httpapi"
	"github.com/vschetko/ship-it/server/internal/webui"
)

// shutdownTimeout fits inside Kamal's 10 s stop timeout for proxied containers (ADR 0002).
// The server waits wsCloseTimeout for WebSocket close handshakes before moving on; the
// library bounds each handshake at 5 s, inside shutdownTimeout.
const (
	shutdownTimeout = 8 * time.Second
	wsCloseTimeout  = 3 * time.Second
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("server stopped", slog.String("err", err.Error()))
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	addr := ":" + envOr("PORT", "8080")
	// Kamal sets KAMAL_VERSION in deployed containers; APP_VERSION overrides it.
	version := envOr("APP_VERSION", envOr("KAMAL_VERSION", "dev"))

	api := httpapi.New(httpapi.Config{
		Version:  version,
		Frontend: webui.Handler(webui.Embedded()),
		Logger:   log,
	})
	srv := &http.Server{
		Addr:              addr,
		Handler:           api,
		ReadHeaderTimeout: 10 * time.Second,
		// Request contexts stay alive past the signal, so WebSockets get a clean
		// 1001 "server updated" close below instead of being cut off.
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("listening", slog.String("addr", addr), slog.String("version", version))
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	// Shutdown drains plain HTTP but doesn't track WebSockets (hijacked), so close those in
	// parallel. Everything, including waiting for the WebSocket handlers, ends by
	// shutdownTimeout.
	closeCtx, cancelClose := context.WithTimeout(shutdownCtx, wsCloseTimeout)
	defer cancelClose()
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		api.CloseWebSockets(closeCtx)
	}()
	err := srv.Shutdown(shutdownCtx)
	<-closed
	if werr := api.WaitWebSockets(shutdownCtx); werr != nil {
		err = errors.Join(err, werr)
	}
	return err
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
