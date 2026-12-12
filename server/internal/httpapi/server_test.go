package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/vschetko/ship-it/server/internal/protocol"
)

func newTestServer(t *testing.T, cfg Config) (*Server, *httptest.Server) {
	t.Helper()
	s := New(cfg)
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	return s, ts
}

func wsURL(ts *httptest.Server) string {
	return "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws"
}

func dial(ctx context.Context, t *testing.T, ts *httptest.Server) *websocket.Conn {
	t.Helper()
	c, resp, err := websocket.Dial(ctx, wsURL(ts), nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func TestUp(t *testing.T) {
	for _, tc := range []struct {
		name, version string
	}{
		{"reports configured version", "v1.2.3"},
		{"reports dev version", "dev"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, ts := newTestServer(t, Config{Version: tc.version})
			resp, err := http.Get(ts.URL + "/up")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", resp.StatusCode)
			}
			if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
				t.Errorf("Content-Type = %q", ct)
			}
			var got upResponse
			if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
				t.Fatal(err)
			}
			want := upResponse{Status: "ok", Version: tc.version, ActiveGames: 0}
			if got != want {
				t.Errorf("body = %+v, want %+v", got, want)
			}
		})
	}
}

func TestUpRejectsOtherMethods(t *testing.T) {
	_, ts := newTestServer(t, Config{})
	resp, err := http.Post(ts.URL+"/up", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", resp.StatusCode)
	}
}

func TestWebSocketEchoCountsSeqPerConnection(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, ts := newTestServer(t, Config{})

	for conn := range 2 {
		c := dial(ctx, t, ts)
		for i, text := range []string{"hello", "world"} {
			if err := c.Write(ctx, websocket.MessageText, []byte(text)); err != nil {
				t.Fatal(err)
			}
			_, data, err := c.Read(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var got protocol.Envelope[protocol.EchoPayload]
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatal(err)
			}
			want := protocol.Envelope[protocol.EchoPayload]{
				Type: protocol.TypeEcho, Seq: uint64(i + 1), Tick: 0,
				Payload: protocol.EchoPayload{Text: text},
			}
			if got != want {
				t.Errorf("conn %d msg %d = %+v, want %+v", conn, i, got, want)
			}
		}
	}
}

func TestWebSocketRejectsForeignOrigin(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, ts := newTestServer(t, Config{})

	h := http.Header{}
	h.Set("Origin", "https://evil.example")
	_, resp, err := websocket.Dial(ctx, wsURL(ts), &websocket.DialOptions{HTTPHeader: h})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err == nil {
		t.Fatal("dial succeeded, want rejection")
	}
	if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("response = %v, want 403", resp)
	}
}

func TestWebSocketRejectsBinaryMessages(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, ts := newTestServer(t, Config{})
	c := dial(ctx, t, ts)

	if err := c.Write(ctx, websocket.MessageBinary, []byte{1}); err != nil {
		t.Fatal(err)
	}
	_, _, err := c.Read(ctx)
	if got := websocket.CloseStatus(err); got != websocket.StatusUnsupportedData {
		t.Errorf("close status = %v, want %v (err %v)", got, websocket.StatusUnsupportedData, err)
	}
}

func TestCloseWebSocketsSendsServerUpdated(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, ts := newTestServer(t, Config{})
	c := dial(ctx, t, ts)

	// Make sure the handler registered the connection before closing.
	if err := c.Write(ctx, websocket.MessageText, []byte("ping")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Read(ctx); err != nil {
		t.Fatal(err)
	}

	go s.CloseWebSockets(ctx)
	_, _, err := c.Read(ctx)
	var ce websocket.CloseError
	if !errors.As(err, &ce) {
		t.Fatalf("read error = %v, want close error", err)
	}
	if ce.Code != websocket.StatusGoingAway || ce.Reason != closeReasonServerUpdated {
		t.Errorf("close = %d %q, want 1001 %q", ce.Code, ce.Reason, closeReasonServerUpdated)
	}
	if err := s.WaitWebSockets(ctx); err != nil {
		t.Errorf("wait: %v", err)
	}
}

func TestNewConnectionsRefusedAfterClose(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, ts := newTestServer(t, Config{})
	s.CloseWebSockets(ctx)

	_, resp, err := websocket.Dial(ctx, wsURL(ts), nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err == nil {
		t.Fatal("dial succeeded, want refusal")
	}
	if resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("response = %v, want 503", resp)
	}
}

func TestWaitWithoutCloseRefusesNewConnections(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, ts := newTestServer(t, Config{})
	if err := s.WaitWebSockets(ctx); err != nil {
		t.Fatalf("wait with no connections: %v", err)
	}
	_, resp, err := websocket.Dial(ctx, wsURL(ts), nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err == nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("dial after wait: err=%v resp=%v, want 503", err, resp)
	}
}

func TestShutdownRaceWithNewConnections(t *testing.T) {
	// Connections arriving while shutdown runs get one of: served and closed with 1001,
	// refused with 503, or cut during the handshake. WaitWebSockets returns only after every
	// handler, and -race sees no data race.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, ts := newTestServer(t, Config{})

	const clients = 20
	results := make(chan error, clients)
	for range clients {
		go func() {
			c, resp, err := websocket.Dial(ctx, wsURL(ts), nil)
			if resp != nil && resp.Body != nil {
				_ = resp.Body.Close()
			}
			if err != nil {
				if resp != nil && resp.StatusCode == http.StatusServiceUnavailable {
					results <- nil
					return
				}
				results <- err
				return
			}
			defer func() { _ = c.CloseNow() }()
			_, _, err = c.Read(ctx)
			if got := websocket.CloseStatus(err); got != websocket.StatusGoingAway && got != -1 {
				results <- fmt.Errorf("close status %v, want 1001 or a cut connection: %w", got, err)
				return
			}
			results <- nil
		}()
	}
	time.Sleep(5 * time.Millisecond)
	s.CloseWebSockets(ctx)
	if err := s.WaitWebSockets(ctx); err != nil {
		t.Fatalf("wait: %v", err)
	}
	for range clients {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}

type countingPinger struct {
	n    atomic.Int32
	fail error
}

func (p *countingPinger) Ping(context.Context) error {
	p.n.Add(1)
	return p.fail
}

func TestKeepAlivePingsUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p := &countingPinger{}
	done := make(chan error)
	go func() { done <- keepAlive(ctx, p, 5*time.Millisecond) }()

	deadline := time.After(2 * time.Second)
	for p.n.Load() < 3 {
		select {
		case <-deadline:
			t.Fatalf("pings = %d after 2s, want >= 3", p.n.Load())
		case <-time.After(time.Millisecond):
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Errorf("keepAlive = %v, want nil after cancel", err)
	}
}

func TestKeepAliveStopsOnPingFailure(t *testing.T) {
	want := errors.New("pong timeout")
	p := &countingPinger{fail: want}
	err := keepAlive(context.Background(), p, time.Millisecond)
	if !errors.Is(err, want) {
		t.Errorf("keepAlive = %v, want %v", err, want)
	}
}

func TestWebSocketStaysOpenAcrossPings(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, ts := newTestServer(t, Config{PingInterval: 10 * time.Millisecond})
	c := dial(ctx, t, ts)

	// A client answers pings only while reading, as browsers always do; read continuously.
	msgs := make(chan error, 16)
	go func() {
		for {
			_, _, err := c.Read(ctx)
			msgs <- err
			if err != nil {
				return
			}
		}
	}()

	for range 5 {
		time.Sleep(25 * time.Millisecond) // > 2 ping intervals of silence
		if err := c.Write(ctx, websocket.MessageText, []byte("x")); err != nil {
			t.Fatalf("write after idle: %v", err)
		}
		if err := <-msgs; err != nil {
			t.Fatalf("read after idle: %v", err)
		}
	}
}

func TestCloseWebSocketsCutsClientsThatDontAnswer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, ts := newTestServer(t, Config{})
	c := dial(ctx, t, ts)
	if err := c.Write(ctx, websocket.MessageText, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Read(ctx); err != nil {
		t.Fatal(err)
	}
	// The client stops reading, so it never answers the close handshake.

	closeCtx, cancelClose := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancelClose()
	start := time.Now()
	s.CloseWebSockets(closeCtx)
	if took := time.Since(start); took > time.Second {
		t.Errorf("CloseWebSockets took %v, want it bounded by its context (~100ms)", took)
	}
	// The handler ends once the library's close timeout (5 s) gives up on the client.
	if err := s.WaitWebSockets(ctx); err != nil {
		t.Errorf("wait: %v", err)
	}
}
