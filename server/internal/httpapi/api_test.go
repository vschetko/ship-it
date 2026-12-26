package httpapi

// Spec 0005 sections B and C (items 6-14, 31): the REST API of api/openapi.yaml.

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vschetko/ship-it/server/internal/clock"
	"github.com/vschetko/ship-it/server/internal/game"
	"github.com/vschetko/ship-it/server/internal/level"
	"github.com/vschetko/ship-it/server/internal/sim"
)

var testEpoch = time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)

const (
	linearRun = `{"level":"sample-linear","pipeline":{"blocks":["lint","unit","build","prod"],"edges":[["start","lint"],["lint","unit"],["unit","build"],["build","prod"]]}}`
	secretA   = "0123456789abcdef0123456789abcdef"
	secretB   = "fedcba9876543210fedcba9876543210"
)

type lockedLog struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type api struct {
	t      *testing.T
	clk    *clock.Fake
	reg    *game.Registry
	levels []level.File
	srv    *Server
	ts     *httptest.Server
	logs   *lockedLog
}

func newAPI(t *testing.T, rc game.Config) *api {
	t.Helper()
	levels := rc.Levels
	if levels == nil {
		var err error
		levels, err = level.LoadDir(filepath.Join("..", "..", "..", "levels", "samples"))
		if err != nil {
			t.Fatalf("LoadDir: %v", err)
		}
	}
	a := &api{t: t, clk: clock.NewFake(testEpoch), levels: levels, logs: &lockedLog{}}
	log := slog.New(slog.NewJSONHandler(a.logs, nil))
	rc.Levels, rc.Clock, rc.Logger = levels, a.clk, log
	ctx, cancel := context.WithCancel(context.Background())
	a.reg = game.NewRegistry(ctx, rc)
	a.srv, a.ts = newTestServer(t, Config{
		Registry: a.reg, Levels: levels, SessionSecret: []byte(secretA), Clock: a.clk, Logger: log,
		Frontend: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "<html>") }),
	})
	t.Cleanup(func() {
		cancel()
		wctx, wcancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer wcancel()
		if err := a.reg.Wait(wctx); err != nil {
			t.Errorf("registry wait: %v", err)
		}
	})
	return a
}

type reply struct {
	status int
	header http.Header
	body   []byte
	cookie *http.Cookie // shipit_guest, if this response set it
}

// do sends a request with the given guest cookie value ("" for none). The cookie is Secure
// and the test server is plain HTTP, so it is handled by hand.
func (a *api) do(method, path, body, cookie string, header map[string]string) reply {
	a.t.Helper()
	req, err := http.NewRequest(method, a.ts.URL+path, strings.NewReader(body))
	if err != nil {
		a.t.Fatal(err)
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: "shipit_guest", Value: cookie})
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := a.ts.Client().Do(req)
	if err != nil {
		a.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		a.t.Fatal(err)
	}
	r := reply{status: resp.StatusCode, header: resp.Header, body: data}
	for _, c := range resp.Cookies() {
		if c.Name == "shipit_guest" {
			r.cookie = c
		}
	}
	return r
}

func (a *api) get(path, cookie string) reply { a.t.Helper(); return a.do("GET", path, "", cookie, nil) }

func (a *api) post(body, cookie string, header map[string]string) reply {
	a.t.Helper()
	h := map[string]string{"Content-Type": "application/json"}
	for k, v := range header {
		h[k] = v
	}
	return a.do("POST", "/api/runs", body, cookie, h)
}

func (a *api) guest() string {
	a.t.Helper()
	r := a.get("/api/levels", "")
	if r.cookie == nil {
		a.t.Fatalf("GET /api/levels without a cookie: status %d, no shipit_guest set", r.status)
	}
	return r.cookie.Value
}

type run struct {
	ID       string    `json:"id"`
	Level    string    `json:"level"`
	AttachBy time.Time `json:"attachBy"`
}

func (a *api) startRun(body, cookie string) run {
	a.t.Helper()
	r := a.post(body, cookie, nil)
	if r.status != http.StatusCreated {
		a.t.Fatalf("POST /api/runs: status %d %s, want 201", r.status, r.body)
	}
	var out run
	if err := json.Unmarshal(r.body, &out); err != nil {
		a.t.Fatal(err)
	}
	return out
}

type problem struct {
	Type   *string `json:"type"`
	Title  *string `json:"title"`
	Status int     `json:"status"`
	Detail string  `json:"detail"`
	Field  string  `json:"field"`
}

func wantProblem(t *testing.T, r reply, status int) problem {
	t.Helper()
	if r.status != status {
		t.Errorf("status = %d, want %d (body %s)", r.status, status, r.body)
	}
	if ct := r.header.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Errorf("Content-Type = %q, want application/problem+json", ct)
	}
	var p problem
	if err := json.Unmarshal(r.body, &p); err != nil {
		t.Errorf("problem body %s: %v", r.body, err)
		return p
	}
	if p.Type == nil || p.Title == nil || p.Status != status {
		t.Errorf("problem %s: want type, title and status %d", r.body, status)
	}
	return p
}

func TestListLevels(t *testing.T) { // item 6
	a := newAPI(t, game.Config{})
	r := a.get("/api/levels", "")
	if r.status != 200 || !strings.HasPrefix(r.header.Get("Content-Type"), "application/json") {
		t.Fatalf("status %d, type %q", r.status, r.header.Get("Content-Type"))
	}
	var got []map[string]any
	if err := json.Unmarshal(r.body, &got); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0]["id"] != "sample-linear" || got[1]["id"] != "sample-parallel" {
		t.Fatalf("levels = %s, want sample-linear then sample-parallel", r.body)
	}
	keys := []string{}
	for k := range got[0] {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	want := []string{"availableBlocks", "blocks", "brief", "id", "name", "requiredBlocks", "runMinutes", "runners"}
	if !slices.Equal(keys, want) {
		t.Errorf("fields = %v, want %v", keys, want)
	}
}

func TestGetLevel(t *testing.T) { // item 6
	a := newAPI(t, game.Config{})
	r := a.get("/api/levels/sample-linear", "")
	if r.status != 200 {
		t.Fatalf("status = %d", r.status)
	}
	type block struct {
		Kind             string
		Minutes, Runners int
	}
	var got struct {
		ID, Name, Brief                 string
		RunMinutes, Runners             int
		AvailableBlocks, RequiredBlocks []string
		Blocks                          []block
	}
	if err := json.Unmarshal(r.body, &got); err != nil {
		t.Fatal(err)
	}
	brief := "One straight line to prod: Lint, then Unit tests, then Build, then Prod deploy. Two runners, so a slow block makes commits queue."
	if got.ID != "sample-linear" || got.Name != "sample-linear" || got.Brief != brief || got.RunMinutes != 60 || got.Runners != 2 {
		t.Errorf("level = %s", r.body)
	}
	slices.Sort(got.AvailableBlocks)
	slices.Sort(got.RequiredBlocks)
	slices.SortFunc(got.Blocks, func(x, y block) int { return strings.Compare(x.Kind, y.Kind) })
	if !slices.Equal(got.AvailableBlocks, []string{"build", "lint", "prod", "unit"}) || !slices.Equal(got.RequiredBlocks, []string{"build", "prod"}) {
		t.Errorf("available %v, required %v", got.AvailableBlocks, got.RequiredBlocks)
	}
	want := []block{{"build", 4, 1}, {"lint", 1, 1}, {"prod", 2, 1}, {"unit", 3, 1}}
	if !reflect.DeepEqual(got.Blocks, want) {
		t.Errorf("blocks = %+v, want %+v", got.Blocks, want)
	}
	wantProblem(t, a.get("/api/levels/nope", ""), 404)
}

func TestLevelResponsesLeakNoTuning(t *testing.T) { // item 7
	a := newAPI(t, game.Config{})
	for _, path := range []string{"/api/levels", "/api/levels/sample-linear", "/api/levels/sample-parallel"} {
		r := a.get(path, "")
		if r.status != 200 {
			t.Fatalf("GET %s: %d", path, r.status)
		}
		body := strings.ToLower(string(r.body))
		for _, name := range []string{
			"catch", "flaky", "bug_mix", "bugmix", "incident_delay", "incidentdelay", "penalty", "star",
			"balance_pipelines", "balancepipelines", "seed",
		} {
			if strings.Contains(body, name) {
				t.Errorf("GET %s leaks %q", path, name)
			}
		}
	}
}

func TestStartRun(t *testing.T) { // items 8, 9
	a := newAPI(t, game.Config{})
	got := a.startRun(linearRun, a.guest())
	if !regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`).MatchString(got.ID) || got.Level != "sample-linear" || !got.AttachBy.Equal(testEpoch.Add(30*time.Second)) {
		t.Errorf("run = %+v, want a 22-character id, sample-linear, attachBy 30 s from now", got)
	}
	if a.reg.Active() != 0 {
		t.Error("a new run is waiting, not live")
	}
	r := a.do("POST", "/api/runs", linearRun, "", map[string]string{"Content-Type": "application/json; charset=utf-8"})
	if r.status != 201 || r.cookie == nil {
		t.Errorf("first request with no cookie: status %d, cookie %v; want 201 and a cookie", r.status, r.cookie)
	}
	padded := linearRun + strings.Repeat(" ", 16<<10-len(linearRun))
	if r := a.post(padded, "", map[string]string{"CF-Connecting-IP": "192.0.2.50"}); r.status != 201 {
		t.Errorf("a body of exactly 16 KiB: status %d, want 201", r.status)
	}
}

func TestStartRunRefusesBadRequests(t *testing.T) { // items 9, 10
	a := newAPI(t, game.Config{})
	pipeline := func(blocks, edges string) string {
		return `{"level":"sample-linear","pipeline":{"blocks":` + blocks + `,"edges":` + edges + `}}`
	}
	cases := []struct {
		name, body, contentType string
		status                  int
		field                   string
	}{
		{"not JSON content", linearRun, "text/plain", 415, ""},
		{"no content type", linearRun, "", 415, ""},
		{"over 16 KiB", linearRun + strings.Repeat(" ", 16<<10), "application/json", 413, ""},
		{"invalid JSON", `{"level":`, "application/json", 400, ""},
		{"no level", `{"pipeline":{"blocks":[],"edges":[]}}`, "application/json", 400, "level"},
		{"no pipeline", `{"level":"sample-linear"}`, "application/json", 400, "pipeline"},
		{"unknown field", `{"level":"sample-linear","pipeline":{"blocks":[],"edges":[]},"colour":1}`, "application/json", 400, "colour"},
		{"bad level id", `{"level":"BAD ID","pipeline":{"blocks":[],"edges":[]}}`, "application/json", 400, "level"},
		{"unknown block kind", pipeline(`["teleport"]`, `[]`), "application/json", 400, "pipeline.blocks"},
		{"eight blocks", pipeline(`["lint","lint","lint","lint","lint","lint","lint","lint"]`, `[]`), "application/json", 400, "pipeline.blocks"},
		{"edge of three", pipeline(`["prod"]`, `[["start","prod","prod"]]`), "application/json", 400, "pipeline.edges"},
		{"no edges", `{"level":"sample-linear","pipeline":{"blocks":["prod"]}}`, "application/json", 400, "edges"},
		{"unknown level", `{"level":"nope","pipeline":{"blocks":["prod"],"edges":[["start","prod"]]}}`, "application/json", 404, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := map[string]string{}
			if c.contentType != "" {
				h["Content-Type"] = c.contentType
			}
			p := wantProblem(t, a.do("POST", "/api/runs", c.body, "", h), c.status)
			if c.field != "" && !strings.Contains(p.Field, c.field) {
				t.Errorf("field = %q, want it to name %q", p.Field, c.field)
			}
		})
	}
}

func TestStartRunRefusesAPipelineTheEngineRefuses(t *testing.T) { // items 8, 10
	a := newAPI(t, game.Config{})
	_, cause := sim.New(a.levels[0].Level, sim.Pipeline{
		Blocks: []sim.BlockKind{sim.Build}, Edges: []sim.Edge{{From: sim.Start, To: "build"}},
	}, 1)
	if cause == nil {
		t.Fatal("the engine accepted a pipeline without prod")
	}
	p := wantProblem(t, a.post(`{"level":"sample-linear","pipeline":{"blocks":["build"],"edges":[["start","build"]]}}`, "", nil), 422)
	// The validator refuses it first; its errors carry the cause (spec 0006 item 10, D30, D31).
	if p.Detail == "" || p.Field != "pipeline" {
		t.Errorf("detail = %q, field = %q; want a detail and field pipeline", p.Detail, p.Field)
	}
}

func TestEveryAPIErrorIsAProblem(t *testing.T) { // items 9, 10
	a := newAPI(t, game.Config{})
	wantProblem(t, a.get("/api/nothing", ""), 404)
	wantProblem(t, a.do("DELETE", "/api/runs", "", "", nil), 405)
	r := a.do("GET", "/api/levels", "", "", map[string]string{"Origin": "https://evil.example"})
	if r.status != 200 || r.header.Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("status %d, Access-Control-Allow-Origin %q; want 200 and no CORS", r.status, r.header.Get("Access-Control-Allow-Origin"))
	}
}

func TestGuestCookie(t *testing.T) { // item 11
	a := newAPI(t, game.Config{})
	first := a.get("/api/levels", "")
	c := first.cookie
	if c == nil {
		t.Fatal("no shipit_guest cookie on the first /api/ response")
	}
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge != 30*24*60*60 {
		t.Errorf("cookie attributes: %s", first.header.Get("Set-Cookie"))
	}
	if other := a.guest(); other == c.Value {
		t.Error("two guests got the same cookie")
	}
	if r := a.get("/api/levels", c.Value); r.cookie != nil {
		t.Error("a valid cookie was replaced")
	}
	if r := a.get("/api/nothing", ""); r.cookie == nil {
		t.Error("no cookie on an error response")
	}
	for name, bad := range map[string]string{"first character": flip(c.Value, 0), "middle": flip(c.Value, len(c.Value)/2), "junk": "junk"} {
		if r := a.get("/api/levels", bad); r.cookie == nil || r.cookie.Value == bad {
			t.Errorf("tampered cookie (%s) was accepted", name)
		}
	}
	a.clk.Advance(30*24*time.Hour - time.Second)
	if r := a.get("/api/levels", c.Value); r.cookie != nil {
		t.Error("cookie refused before 30 days")
	}
	a.clk.Advance(2 * time.Second)
	if r := a.get("/api/levels", c.Value); r.cookie == nil {
		t.Error("cookie over 30 days old was accepted")
	}
}

// flip changes one character of s to another that stays valid in a cookie.
func flip(s string, i int) string {
	to := byte('A')
	if s[i] == 'A' {
		to = 'B'
	}
	return s[:i] + string(to) + s[i+1:]
}

func TestPerIPAndServerCaps(t *testing.T) { // item 14
	a := newAPI(t, game.Config{MaxRuns: 4})
	for range 3 {
		a.startRun(linearRun, a.guest()) // no header: the connection's address
	}
	wantProblem(t, a.post(linearRun, a.guest(), nil), 429)
	cf := map[string]string{"CF-Connecting-IP": "198.51.100.7"}
	if r := a.post(linearRun, a.guest(), cf); r.status != 201 {
		t.Fatalf("another client IP: status %d, want 201", r.status)
	}
	wantProblem(t, a.post(linearRun, a.guest(), map[string]string{"CF-Connecting-IP": "198.51.100.8"}), 503)
}

func TestLogsHoldNoCookieOrIP(t *testing.T) { // item 32
	a := newAPI(t, game.Config{})
	cookie := a.guest()
	r := a.post(linearRun, cookie, map[string]string{"CF-Connecting-IP": "203.0.113.88"})
	if r.status != 201 {
		t.Fatalf("status %d", r.status)
	}
	for _, secret := range []string{cookie, "203.0.113.88"} {
		if strings.Contains(a.logs.String(), secret) {
			t.Errorf("the logs contain %q", secret)
		}
	}
}

func TestPerIPCapKeysIPv6OnItsSlash64(t *testing.T) { // item 14, T6 (review of PR #29)
	a := newAPI(t, game.Config{})
	start := func(ip string) reply {
		t.Helper()
		return a.post(linearRun, a.guest(), map[string]string{"CF-Connecting-IP": ip})
	}
	for _, ip := range []string{"2001:db8:1:2::1", "2001:db8:1:2::2", "2001:db8:1:2:ffff:ffff:ffff:ffff"} {
		if r := start(ip); r.status != http.StatusCreated {
			t.Fatalf("%s: status %d, want 201", ip, r.status)
		}
	}
	wantProblem(t, start("2001:db8:1:2:abcd::9"), http.StatusTooManyRequests)
	if r := start("2001:db8:1:3::1"); r.status != http.StatusCreated {
		t.Errorf("another /64: status %d, want 201", r.status)
	}
	// IPv4 keys on the whole address; an IPv4-mapped IPv6 address is the same IPv4 host.
	for _, ip := range []string{"198.51.100.20", "::ffff:198.51.100.20", "198.51.100.20"} {
		if r := start(ip); r.status != http.StatusCreated {
			t.Fatalf("%s: status %d, want 201", ip, r.status)
		}
	}
	wantProblem(t, start("::ffff:198.51.100.20"), http.StatusTooManyRequests)
	if r := start("198.51.100.21"); r.status != http.StatusCreated {
		t.Errorf("the next IPv4 address: status %d, want 201", r.status)
	}
}

func TestClientIPKey(t *testing.T) { // item 14 (review of PR #29)
	for _, c := range []struct{ header, remote, want string }{
		{"203.0.113.5", "10.0.0.1:1234", "203.0.113.5"},
		{"2001:db8:a:b:c:d:e:f", "", "2001:db8:a:b::/64"},
		{"::ffff:203.0.113.5", "", "203.0.113.5"},
		{"", "203.0.113.6:5555", "203.0.113.6"},
		{"", "[2001:db8:a:b::1]:5555", "2001:db8:a:b::/64"},
		{"not an ip", "203.0.113.7:1", "invalid"},
		{"", "garbage", "invalid"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.header != "" {
			r.Header.Set("CF-Connecting-IP", c.header)
		}
		if got := clientIP(r); got != c.want {
			t.Errorf("header %q remote %q: key %q, want %q", c.header, c.remote, got, c.want)
		}
	}
}
