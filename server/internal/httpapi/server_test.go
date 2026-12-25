package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func newTestServer(t *testing.T, cfg Config) (*Server, *httptest.Server) {
	t.Helper()
	s := New(cfg)
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	return s, ts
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
