// Command server runs the Ship It! HTTP and WebSocket server.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/vschetko/ship-it/server/internal/config"
	"github.com/vschetko/ship-it/server/internal/game"
	"github.com/vschetko/ship-it/server/internal/httpapi"
	"github.com/vschetko/ship-it/server/internal/webui"
)

// shutdownTimeout fits inside Kamal's 10 s stop timeout for proxied containers (ADR 0002).
// WebSocket clients get wsCloseTimeout to answer the 1001 close. A client that hasn't
// answered when shutdownTimeout runs out is cut when the process exits; that is a normal
// exit, logged as a warning.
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

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	if cfg.SecretGenerated {
		log.Warn("SESSION_SECRET not set: using a random secret; guest sessions end on restart")
	}
	log.Info("levels loaded", slog.String("dir", cfg.LevelsDir), slog.Int("count", len(cfg.Levels)))

	// The game goroutines live until shutdown, not until the signal: games end through
	// reg.Close below, so their sockets get a clean 1001.
	reg := game.NewRegistry(context.Background(), game.Config{Levels: cfg.Levels, Logger: log})
	api := httpapi.New(httpapi.Config{
		Version:       version,
		Frontend:      webui.Handler(webui.Embedded()),
		Logger:        log,
		Registry:      reg,
		Levels:        cfg.Levels,
		SessionSecret: cfg.SessionSecret,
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
	// No new runs (503), and every game ends; its socket closes with 1001 "server updated".
	// Those runs don't count (ADR 0002).
	reg.Close()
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
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Warn("HTTP requests still running at shutdown deadline", slog.String("err", err.Error()))
	}
	<-closed
	if err := api.WaitWebSockets(shutdownCtx); err != nil {
		log.Warn("WebSocket clients didn't finish closing; the OS closes them at exit",
			slog.String("err", err.Error()))
	}
	if err := reg.Wait(shutdownCtx); err != nil {
		log.Warn("game goroutines still running at shutdown deadline", slog.String("err", err.Error()))
	}
	log.Info("stopped")
	return nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
