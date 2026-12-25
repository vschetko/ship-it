package httpapi

// Spec 0005 sections D-F (items 13-24, 30, 31): the run socket.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/vschetko/ship-it/server/internal/game"
	"github.com/vschetko/ship-it/server/internal/protocol"
)

const quiet = 40 * time.Millisecond

func testContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func (a *api) dialURL(ctx context.Context, url, query string, header http.Header) (*websocket.Conn, int, error) {
	c, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http")+"/ws"+query, &websocket.DialOptions{HTTPHeader: header})
	status := 0
	if resp != nil {
		status = resp.StatusCode
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
	}
	return c, status, err
}

func cookieHeader(cookie string) http.Header {
	h := http.Header{}
	if cookie != "" {
		h.Set("Cookie", "shipit_guest="+cookie)
	}
	return h
}

type wsMessage struct {
	Type    string `json:"type"`
	Seq     uint64 `json:"seq"`
	Tick    int64  `json:"tick"`
	Payload struct {
		Events []struct {
			Kind string `json:"kind"`
		} `json:"events"`
	} `json:"payload"`
}

// socket reads continuously, as a browser does, so pings and close frames are answered.
type socket struct {
	a    *api
	c    *websocket.Conn
	msgs chan wsMessage
	err  error // set before msgs is closed
}

func (a *api) connect(ctx context.Context, cookie, id string, after uint64) *socket {
	a.t.Helper()
	query := "?run=" + id
	if after > 0 {
		query += "&after=" + strconv.FormatUint(after, 10)
	}
	c, status, err := a.dialURL(ctx, a.ts.URL, query, cookieHeader(cookie))
	if err != nil {
		a.t.Fatalf("dial: status %d: %v", status, err)
	}
	a.t.Cleanup(func() { _ = c.CloseNow() })
	s := &socket{a: a, c: c, msgs: make(chan wsMessage, 4096)}
	go func() {
		defer close(s.msgs)
		for {
			_, data, err := c.Read(ctx)
			if err != nil {
				s.err = err
				return
			}
			var m wsMessage
			if err := json.Unmarshal(data, &m); err != nil {
				s.err = err
				return
			}
			s.msgs <- m
		}
	}()
	return s
}

// next returns the next message, ticking the clock until one arrives. ok is false once
// the socket has closed.
func (s *socket) next() (wsMessage, bool) {
	s.a.t.Helper()
	select {
	case m, ok := <-s.msgs:
		return m, ok
	default:
	}
	for range 100 {
		done := make(chan struct{})
		go func() { s.a.clk.Advance(game.TickInterval); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			s.a.t.Fatal("Advance blocked: a ticker nobody receives from")
		}
		select {
		case m, ok := <-s.msgs:
			return m, ok
		case <-time.After(quiet):
		}
	}
	s.a.t.Fatal("no message after 100 ticks")
	return wsMessage{}, false
}

func (s *socket) read(n int) []wsMessage {
	s.a.t.Helper()
	var out []wsMessage
	for len(out) < n {
		m, ok := s.next()
		if !ok {
			s.a.t.Fatalf("closed after %d of %d messages: %v", len(out), n, s.err)
		}
		out = append(out, m)
	}
	return out
}

func (s *socket) until(kind string) {
	s.a.t.Helper()
	for {
		m := s.read(1)[0]
		for _, e := range m.Payload.Events {
			if e.Kind == kind {
				return
			}
		}
	}
}

// closed reads what is left, without moving the clock, and returns the close status.
func (s *socket) closed() (websocket.StatusCode, string) {
	s.a.t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case _, ok := <-s.msgs:
			if !ok {
				var ce websocket.CloseError
				if !errors.As(s.err, &ce) {
					s.a.t.Fatalf("read error %v, want a close frame", s.err)
				}
				return ce.Code, ce.Reason
			}
		case <-deadline:
			s.a.t.Fatal("the socket was never closed")
		}
	}
}

func (s *socket) write(ctx context.Context, typ websocket.MessageType, data string) {
	s.a.t.Helper()
	if err := s.c.Write(ctx, typ, []byte(data)); err != nil {
		s.a.t.Fatalf("write: %v", err)
	}
}

// liveRun starts a sample run and attaches to it.
func (a *api) liveRun(ctx context.Context) (string, run, *socket) {
	a.t.Helper()
	cookie := a.guest()
	r := a.startRun(linearRun, cookie)
	s := a.connect(ctx, cookie, r.ID, 0)
	s.read(2)
	return cookie, r, s
}

func (a *api) wantRefused(ctx context.Context, name, query, cookie string, want int) {
	a.t.Helper()
	c, status, err := a.dialURL(ctx, a.ts.URL, query, cookieHeader(cookie))
	if err == nil {
		_ = c.CloseNow()
	}
	if status != want {
		a.t.Errorf("%s: status %d, want %d", name, status, want)
	}
}

func TestMalformedAttachIsRefusedBeforeTheUpgrade(t *testing.T) { // item 15
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	cookie := a.guest()
	r := a.startRun(linearRun, cookie)
	q := "?run=" + r.ID
	a.wantRefused(ctx, "no run", "", cookie, 400)
	a.wantRefused(ctx, "malformed run", "?run=short", cookie, 400)
	a.wantRefused(ctx, "non-numeric after", q+"&after=two", cookie, 400)
	a.wantRefused(ctx, "negative after", q+"&after=-1", cookie, 400)
}

func TestUnreachableRunsCloseWith4410(t *testing.T) { // items 13, 15, 25 (D30)
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	cookie := a.guest()
	r := a.startRun(linearRun, cookie)
	q := "?run=" + r.ID
	a.wantGone(ctx, a.ts.URL, "unknown run", "?run=AAAAAAAAAAAAAAAAAAAAAA", cookie)
	a.wantGone(ctx, a.ts.URL, "no cookie", q, "")
	a.wantGone(ctx, a.ts.URL, "another session", q, a.guest())
	a.wantGone(ctx, a.ts.URL, "tampered cookie", q, flip(cookie, len(cookie)/2))
	a.wantGone(ctx, a.ts.URL, "another session, after too far on", q+"&after=1000", a.guest())
	a.wantGone(ctx, a.ts.URL, "after beyond the last seq", q+"&after=1000", cookie)
	forged := newTestServerFor(t, a, secretB)
	a.wantGone(ctx, forged.URL, "cookie signed with another secret", q, cookie)

	a.startRun(linearRun, cookie) // abandons r
	a.wantGone(ctx, a.ts.URL, "abandoned run", q, cookie)
}

// wantGone dials and expects the upgrade to succeed and the server to close at once with
// 4410 "run gone": a browser can read a close code, not a handshake status (D30).
func (a *api) wantGone(ctx context.Context, url, name, query, cookie string) {
	a.t.Helper()
	c, status, err := a.dialURL(ctx, url, query, cookieHeader(cookie))
	if err != nil {
		a.t.Errorf("%s: dial: status %d: %v, want an upgrade", name, status, err)
		return
	}
	defer func() { _ = c.CloseNow() }()
	_, _, err = c.Read(ctx)
	if code := websocket.CloseStatus(err); code != 4410 {
		a.t.Errorf("%s: read %v, want close 4410", name, err)
	}
	// The same reason for every unreachable run, naming this server process, so a client
	// whose run started on another one knows a deploy ended it (D30, D53).
	var ce websocket.CloseError
	if want := protocol.CloseReasonGonePrefix + a.reg.Instance(); errors.As(err, &ce) && ce.Reason != want {
		a.t.Errorf("%s: reason %q, want %q", name, ce.Reason, want)
	}
}

// newTestServerFor is a second server on the same registry with another session secret.
func newTestServerFor(t *testing.T, a *api, secret string) *httptest.Server {
	t.Helper()
	_, ts := newTestServer(t, Config{Registry: a.reg, Levels: a.levels, SessionSecret: []byte(secret), Clock: a.clk})
	return ts
}

func TestRunSocketRejectsForeignOrigin(t *testing.T) { // item 15
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	cookie := a.guest()
	r := a.startRun(linearRun, cookie)
	h := cookieHeader(cookie)
	h.Set("Origin", "https://evil.example")
	c, status, err := a.dialURL(ctx, a.ts.URL, "?run="+r.ID, h)
	if err == nil {
		_ = c.CloseNow()
	}
	if status != http.StatusForbidden {
		t.Errorf("status %d, want 403", status)
	}
}

func TestRunSocketPlaysTheWholeRunAndCloses1000(t *testing.T) { // items 16, 22, 31
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	_, _, s := a.liveRun(ctx)
	n := uint64(2)
	for range 1000 {
		m, ok := s.next()
		if !ok {
			break
		}
		n++
		if m.Type != "tick" || m.Seq != n || m.Tick != int64(n-2) {
			t.Fatalf("message = %+v, want tick seq %d tick %d", m, n, n-2)
		}
	}
	if n != 602 {
		t.Errorf("last seq %d, want 602 (ticks 0 to 600)", n)
	}
	if code, _ := s.closed(); code != websocket.StatusNormalClosure {
		t.Errorf("close %v, want 1000", code)
	}
	if got := a.upActiveGames(); got != 0 {
		t.Errorf("activeGames = %d after the run ended, want 0", got)
	}
}

func (a *api) upActiveGames() int {
	a.t.Helper()
	var up upResponse
	if err := json.Unmarshal(a.get("/up", "").body, &up); err != nil {
		a.t.Fatal(err)
	}
	return up.ActiveGames
}

func TestUpReportsLiveRuns(t *testing.T) { // item 31
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	cookie := a.guest()
	r := a.startRun(linearRun, cookie)
	if got := a.upActiveGames(); got != 0 {
		t.Errorf("waiting: activeGames = %d, want 0", got)
	}
	s := a.connect(ctx, cookie, r.ID, 0)
	s.read(2)
	if got := a.upActiveGames(); got != 1 {
		t.Errorf("attached: activeGames = %d, want 1", got)
	}
	_ = s.c.CloseNow()
	if got := a.upActiveGames(); got != 1 {
		t.Errorf("paused: activeGames = %d, want 1", got)
	}
}

func TestCommandsOverTheSocket(t *testing.T) { // item 19
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	_, _, s := a.liveRun(ctx)
	s.write(ctx, websocket.MessageText, `{"type":"command","payload":{"kind":"rollback"}}`)
	s.until("command_rejected") // nothing is deployed yet
	s.write(ctx, websocket.MessageText, `{"type":"command","payload":{"kind":"retry","job":{"commit":99,"block":"lint"}}}`)
	s.until("command_rejected")
}

func TestPolicyViolationsCloseWith1008(t *testing.T) { // item 20
	rollback := `{"type":"command","payload":{"kind":"rollback"}}`
	cases := map[string]struct {
		typ  websocket.MessageType
		data string
		n    int
	}{
		"not JSON":           {websocket.MessageText, "hello", 1},
		"unknown type":       {websocket.MessageText, `{"type":"chat","payload":{"kind":"rollback"}}`, 1},
		"unknown kind":       {websocket.MessageText, `{"type":"command","payload":{"kind":"pause"}}`, 1},
		"binary":             {websocket.MessageBinary, rollback, 1},
		"over 4 KiB":         {websocket.MessageText, rollback + strings.Repeat(" ", 4<<10), 1},
		"21 commands in 1 s": {websocket.MessageText, rollback, 21},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := testContext(t)
			a := newAPI(t, game.Config{})
			_, _, s := a.liveRun(ctx)
			for range c.n {
				s.write(ctx, c.typ, c.data)
			}
			if code, _ := s.closed(); code != websocket.StatusPolicyViolation {
				t.Errorf("close %v, want 1008", code)
			}
		})
	}
}

func TestSecondAttachCloses4002(t *testing.T) { // item 21
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	cookie, r, first := a.liveRun(ctx)
	second := a.connect(ctx, cookie, r.ID, 2)
	if code, _ := first.closed(); code != 4002 {
		t.Errorf("close %v, want 4002", code)
	}
	if m := second.read(1)[0]; m.Seq != 3 {
		t.Errorf("the newer connection got seq %d, want 3", m.Seq)
	}
}

func TestDroppedConnectionPausesAndResumes(t *testing.T) { // items 23, 24
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	cookie, r, s := a.liveRun(ctx)
	seen := s.read(5)
	last := seen[len(seen)-1].Seq
	_ = s.c.CloseNow()

	length := func() int {
		rec, ok := a.reg.Record(r.ID)
		if !ok {
			t.Fatal("the run is gone")
		}
		return len(rec.Messages)
	}
	// The server notices the drop asynchronously: tick until the log stops growing.
	n, still := length(), 0
	for i := 0; still < 5; i++ {
		if i > 100 {
			t.Fatal("the clock never stopped after the connection dropped")
		}
		a.clk.Advance(game.TickInterval)
		time.Sleep(10 * time.Millisecond) // let a running game append its tick
		if now := length(); now == n {
			still++
		} else {
			n, still = now, 0
		}
	}
	a.clk.Advance(10 * time.Second)
	if got := length(); got != n {
		t.Fatalf("log grew from %d to %d while paused", n, got)
	}
	s = a.connect(ctx, cookie, r.ID, last)
	for i, m := range s.read(n - int(last) + 3) {
		if m.Seq != last+1+uint64(i) {
			t.Fatalf("seq %d, want %d", m.Seq, last+1+uint64(i))
		}
	}
}

func TestShutdownClosesRunSocketsWith1001(t *testing.T) { // item 30
	for name, closeRegistry := range map[string]bool{"registry first": true, "sockets only": false} {
		t.Run(name, func(t *testing.T) {
			ctx := testContext(t)
			a := newAPI(t, game.Config{})
			_, _, s := a.liveRun(ctx)
			budget, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			if closeRegistry {
				a.reg.Close()
				wantProblem(t, a.post(linearRun, "", nil), 503)
			}
			go a.srv.CloseWebSockets(budget)
			code, reason := s.closed()
			if code != websocket.StatusGoingAway || reason != protocol.CloseReasonServerUpdated {
				t.Errorf("close = %d %q, want 1001 %q", code, reason, protocol.CloseReasonServerUpdated)
			}
			if err := a.srv.WaitWebSockets(budget); err != nil {
				t.Errorf("wait: %v", err)
			}
		})
	}
}

func TestNewSocketsRefusedAfterShutdownStarts(t *testing.T) { // item 30
	for name, stop := range map[string]func(context.Context, *testing.T, *Server){
		"close": func(ctx context.Context, _ *testing.T, s *Server) { s.CloseWebSockets(ctx) },
		"wait": func(ctx context.Context, t *testing.T, s *Server) {
			if err := s.WaitWebSockets(ctx); err != nil {
				t.Fatalf("wait with no connections: %v", err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := testContext(t)
			a := newAPI(t, game.Config{})
			cookie := a.guest()
			r := a.startRun(linearRun, cookie)
			stop(ctx, t, a.srv)
			a.wantRefused(ctx, "after shutdown", "?run="+r.ID, cookie, http.StatusServiceUnavailable)
		})
	}
}

func TestRunSocketStaysOpenAcrossPings(t *testing.T) { // item 30 (keep-alive, ADR 0002)
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	cookie := a.guest()
	r := a.startRun(linearRun, cookie)
	_, ts := newTestServer(t, Config{Registry: a.reg, Levels: a.levels, SessionSecret: []byte(secretA), Clock: a.clk, PingInterval: 10 * time.Millisecond})
	a.ts = ts
	s := a.connect(ctx, cookie, r.ID, 0)
	seq := uint64(0)
	for range 5 {
		for _, m := range s.read(1) {
			seq++
			if m.Seq != seq {
				t.Fatalf("seq %d, want %d", m.Seq, seq)
			}
		}
		time.Sleep(25 * time.Millisecond) // more than two ping intervals of silence
	}
}

func TestCloseWebSocketsCutsClientsThatDontAnswer(t *testing.T) { // item 30
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	cookie := a.guest()
	r := a.startRun(linearRun, cookie)
	// This client never reads, so it never answers the close handshake.
	c, status, err := a.dialURL(ctx, a.ts.URL, "?run="+r.ID, cookieHeader(cookie))
	if err != nil {
		t.Fatalf("dial: status %d: %v", status, err)
	}
	t.Cleanup(func() { _ = c.CloseNow() })

	closeCtx, cancel := context.WithTimeout(ctx, 40*time.Millisecond)
	defer cancel()
	start := time.Now()
	a.srv.CloseWebSockets(closeCtx)
	if took := time.Since(start); took > time.Second {
		t.Errorf("CloseWebSockets took %v, want it bounded by its context", took)
	}
	if err := a.srv.WaitWebSockets(ctx); err != nil {
		t.Errorf("wait: %v", err)
	}
}

func TestShutdownRaceWithNewConnections(t *testing.T) { // item 30
	// Attaches arriving while shutdown runs are either served and closed with 1001, or
	// refused with 503. WaitWebSockets returns only after every handler; run with -race.
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	const clients = 20
	type player struct{ cookie, id string }
	var players []player
	for i := range clients {
		cookie := a.guest()
		r := a.post(linearRun, cookie, map[string]string{"CF-Connecting-IP": "192.0.2." + strconv.Itoa(i)})
		var started run
		if err := json.Unmarshal(r.body, &started); err != nil || r.status != http.StatusCreated {
			t.Fatalf("start: status %d %s", r.status, r.body)
		}
		players = append(players, player{cookie, started.ID})
	}
	results := make(chan error, clients)
	for _, p := range players {
		go func() {
			c, status, err := a.dialURL(ctx, a.ts.URL, "?run="+p.id, cookieHeader(p.cookie))
			if err != nil {
				if status == http.StatusServiceUnavailable {
					err = nil
				}
				results <- err
				return
			}
			defer func() { _ = c.CloseNow() }()
			for err == nil {
				_, _, err = c.Read(ctx)
			}
			if websocket.CloseStatus(err) == websocket.StatusGoingAway {
				err = nil
			}
			results <- err
		}()
	}
	time.Sleep(5 * time.Millisecond)
	a.srv.CloseWebSockets(ctx)
	if err := a.srv.WaitWebSockets(ctx); err != nil {
		t.Fatalf("wait: %v", err)
	}
	for range clients {
		if err := <-results; err != nil {
			t.Error(err)
		}
	}
}

func TestRetryOfAnUnknownBlockClosesWith1008(t *testing.T) { // item 20 (review of PR #29)
	cases := map[string]string{
		"unknown kind":   "teleport",
		"oversized junk": strings.Repeat("<", 4000),
	}
	for name, block := range cases {
		t.Run(name, func(t *testing.T) {
			ctx := testContext(t)
			a := newAPI(t, game.Config{})
			_, r, s := a.liveRun(ctx)
			// Built by hand: json.Marshal would escape '<' as \u003c, six times the size. A
			// client sends it raw, and the server's encoder is what multiplies it.
			cmd := `{"type":"command","payload":{"kind":"retry","job":{"commit":1,"block":"` + block + `"}}}`
			if len(cmd) > maxMessageBytes {
				t.Fatalf("test message is %d bytes, over the 4 KiB limit", len(cmd))
			}
			s.write(ctx, websocket.MessageText, cmd)
			if code, _ := s.closed(); code != websocket.StatusPolicyViolation {
				t.Errorf("close %v, want 1008", code)
			}
			rec, ok := a.reg.Record(r.ID)
			if !ok {
				t.Fatal("no record of the run")
			}
			if len(rec.Commands) != 0 {
				t.Errorf("commands %+v reached the engine", rec.Commands)
			}
			for _, m := range rec.Messages {
				if strings.Contains(string(m), block) || strings.Contains(string(m), `\u003c\u003c`) {
					t.Fatalf("the run's log holds the client's block: %.80s…", m)
				}
			}
		})
	}
}

func TestEngineStillJudgesKnownBlocksAndJoblessRetries(t *testing.T) { // items 19, 20 (D34)
	ctx := testContext(t)
	a := newAPI(t, game.Config{})
	_, _, s := a.liveRun(ctx)
	// canary is a known block kind but not in sample-linear's pipeline.
	s.write(ctx, websocket.MessageText, `{"type":"command","payload":{"kind":"retry","job":{"commit":1,"block":"canary"}}}`)
	s.until("command_rejected")
	s.write(ctx, websocket.MessageText, `{"type":"command","payload":{"kind":"retry"}}`)
	s.until("command_rejected")
}
