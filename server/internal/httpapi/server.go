// Package httpapi wires the HTTP routes: health check, WebSocket and the frontend.
package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

// DefaultPingInterval keeps WebSockets alive through Cloudflare's idle timeout (ADR 0002).
const DefaultPingInterval = 30 * time.Second

// Config holds the server's dependencies and settings.
type Config struct {
	Version      string        // reported by /up
	PingInterval time.Duration // 0 means DefaultPingInterval
	Frontend     http.Handler  // serves every path not matched by the API
	Logger       *slog.Logger
}

// Server is the HTTP handler plus the state that outlives single requests.
type Server struct {
	version      string
	pingInterval time.Duration
	log          *slog.Logger
	hub          *hub
	mux          *http.ServeMux
}

// New builds a Server from cfg.
func New(cfg Config) *Server {
	s := &Server{
		version:      cfg.Version,
		pingInterval: cfg.PingInterval,
		log:          cfg.Logger,
		hub:          newHub(),
		mux:          http.NewServeMux(),
	}
	if s.pingInterval <= 0 {
		s.pingInterval = DefaultPingInterval
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	s.mux.HandleFunc("GET /up", s.handleUp)
	s.mux.HandleFunc("GET /ws", s.handleWS)
	if cfg.Frontend != nil {
		s.mux.Handle("GET /", cfg.Frontend)
	}
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// CloseWebSockets closes every open WebSocket with 1001 "server updated" and refuses new
// ones (503). Clients that don't finish the close handshake before ctx ends are cut off.
// Run it alongside http.Server.Shutdown (which doesn't track WebSockets), then call
// WaitWebSockets.
func (s *Server) CloseWebSockets(ctx context.Context) {
	s.hub.closeAll(ctx)
}

// WaitWebSockets blocks until every WebSocket handler has returned or ctx ends.
func (s *Server) WaitWebSockets(ctx context.Context) error {
	return s.hub.wait(ctx)
}

// upResponse is the body of GET /up. ActiveGames lets the post-launch deploy workflow
// refuse to deploy while games run (Q41); it is 0 until games exist.
type upResponse struct {
	Status      string `json:"status"`
	Version     string `json:"version"`
	ActiveGames int    `json:"activeGames"`
}

func (s *Server) handleUp(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(upResponse{Status: "ok", Version: s.version, ActiveGames: 0})
}
