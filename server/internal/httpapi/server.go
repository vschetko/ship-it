// Package httpapi wires the HTTP routes: health check, the REST API of api/openapi.yaml,
// the run socket and the frontend.
package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	oapi "github.com/vschetko/ship-it/server/internal/api"
	"github.com/vschetko/ship-it/server/internal/clock"
	"github.com/vschetko/ship-it/server/internal/game"
	"github.com/vschetko/ship-it/server/internal/level"
)

// A ping every 5 s keeps WebSockets alive through Cloudflare's idle timeout (ADR 0002) and,
// with a 3 s pong timeout, notices a silently dropped link within about 8 s, so the game
// pauses (spec 0005 item 23, D51).
const (
	DefaultPingInterval = 5 * time.Second
	DefaultPongTimeout  = 3 * time.Second
)

// Config holds the server's dependencies and settings.
type Config struct {
	Version       string        // reported by /up
	PingInterval  time.Duration // 0 means DefaultPingInterval
	PongTimeout   time.Duration // 0 means DefaultPongTimeout; never under 1 s (D42)
	Frontend      http.Handler  // serves every path not matched by the API
	Logger        *slog.Logger
	Registry      *game.Registry
	Levels        []level.File
	SessionSecret []byte      // the guest cookie's HMAC key
	Clock         clock.Clock // nil means the real clock
}

// Server is the HTTP handler plus the state that outlives single requests.
type Server struct {
	version      string
	pingInterval time.Duration
	pongTimeout  time.Duration
	log          *slog.Logger
	hub          *hub
	reg          *game.Registry
	sessions     sessions
	mux          *http.ServeMux
}

// New builds a Server from cfg.
func New(cfg Config) *Server {
	clk := cfg.Clock
	if clk == nil {
		clk = clock.Real()
	}
	s := &Server{
		version:      cfg.Version,
		pingInterval: cfg.PingInterval,
		pongTimeout:  cfg.PongTimeout,
		log:          cfg.Logger,
		hub:          newHub(),
		reg:          cfg.Registry,
		sessions:     sessions{secret: cfg.SessionSecret, now: clk.Now},
		mux:          http.NewServeMux(),
	}
	if s.pingInterval <= 0 {
		s.pingInterval = DefaultPingInterval
	}
	if s.pongTimeout <= 0 {
		s.pongTimeout = DefaultPongTimeout
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	s.mux.HandleFunc("GET /up", s.handleUp)
	s.mux.HandleFunc("GET /ws", s.handleWS)
	if s.reg != nil {
		s.mux.Handle("/api/", s.sessions.middleware(s.apiHandler(cfg.Levels)))
	}
	if cfg.Frontend != nil {
		// "/" rather than "GET /", which would conflict with the method-less "/api/".
		front := cfg.Frontend
		s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.Header().Set("Allow", "GET, HEAD")
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			front.ServeHTTP(w, r)
		})
	}
	return s
}

// apiHandler routes /api/ through the routes generated from api/openapi.yaml. Every other
// path or method under /api/ is a problem (404 or 405), never the frontend.
func (s *Server) apiHandler(levels []level.File) http.Handler {
	mux := http.NewServeMux()
	oapi.HandlerWithOptions(newREST(levels, s.reg), oapi.StdHTTPServerOptions{
		BaseRouter: mux,
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			writeProblem(w, http.StatusBadRequest, err.Error(), "")
		},
	})
	allow := func(methods string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Allow", methods)
			writeProblem(w, http.StatusMethodNotAllowed, "", "")
		}
	}
	mux.Handle("/api/levels", allow("GET, HEAD"))
	mux.Handle("/api/levels/{id}", allow("GET, HEAD"))
	mux.Handle("/api/runs", allow("POST"))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeProblem(w, http.StatusNotFound, "", "")
	})
	return mux
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// CloseWebSockets closes every open WebSocket with 1001 "server updated" and refuses new
// ones (503). Clients that don't finish the close handshake before ctx ends are cut off.
// Run it alongside http.Server.Shutdown (which doesn't track WebSockets), then call
// WaitWebSockets. It doesn't close the registry: main does, first, so that no run starts
// while the sockets close.
func (s *Server) CloseWebSockets(ctx context.Context) {
	s.hub.closeAll(ctx)
}

// WaitWebSockets blocks until every WebSocket handler has returned or ctx ends.
func (s *Server) WaitWebSockets(ctx context.Context) error {
	return s.hub.wait(ctx)
}

// upResponse is the body of GET /up. ActiveGames (attached or paused runs) lets the
// post-launch deploy workflow refuse to deploy while games run (Q41).
type upResponse struct {
	Status      string `json:"status"`
	Version     string `json:"version"`
	ActiveGames int    `json:"activeGames"`
}

func (s *Server) handleUp(w http.ResponseWriter, _ *http.Request) {
	active := 0
	if s.reg != nil {
		active = s.reg.Active()
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(upResponse{Status: "ok", Version: s.version, ActiveGames: active})
}
