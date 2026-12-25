package game_test

// Spec 0005 items 16-19, 22, 29: messages, the clock, commands, the end, replay.

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vschetko/ship-it/server/internal/game"
	"github.com/vschetko/ship-it/server/internal/protocol"
	"github.com/vschetko/ship-it/server/internal/sim"
)

func TestStartReturnsAnUnguessableIDAndAttachBy(t *testing.T) { // items 8, 25, 27
	e := newEnv(t, game.Config{})
	a := e.start("s1", "clean")
	b := e.start("s2", "clean")
	id := regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
	if !id.MatchString(a.ID) || !id.MatchString(b.ID) || a.ID == b.ID {
		t.Errorf("ids %q, %q: want two different 22-character base64url ids", a.ID, b.ID)
	}
	if a.Level != "clean" || !a.AttachBy.Equal(epoch.Add(30*time.Second)) {
		t.Errorf("RunInfo = %+v, want level clean, attachBy 30 s after now", a)
	}
}

func TestStartRefusesAnUnknownLevelAndABadPipeline(t *testing.T) { // item 8
	e := newEnv(t, game.Config{})
	if _, err := e.reg.Start("s", "192.0.2.1", "nope", lintProd); !errors.Is(err, game.ErrUnknownLevel) {
		t.Errorf("unknown level: err = %v, want ErrUnknownLevel", err)
	}
	bad := sim.Pipeline{Blocks: []sim.BlockKind{sim.Lint}, Edges: []sim.Edge{{From: sim.Start, To: "lint"}}}
	_, cause := sim.New(testLevel("clean", 0, 0).Level, bad, 7)
	_, err := e.reg.Start("s", "192.0.2.1", "clean", bad)
	if err == nil || cause == nil {
		t.Fatalf("Start accepted a pipeline without prod (err %v, cause %v)", err, cause)
	}
	switch v := any(err).(type) {
	case game.PipelineError:
		if v.Unwrap() == nil {
			t.Error("PipelineError.Unwrap() = nil")
		}
	case *game.PipelineError:
		if v.Unwrap() == nil {
			t.Error("PipelineError.Unwrap() = nil")
		}
	default:
		t.Errorf("err is %T, want a PipelineError", err)
	}
	if !strings.Contains(err.Error(), cause.Error()) {
		t.Errorf("err %q does not say why: %q", err, cause)
	}
}

func TestFirstMessagesAreRunStartedThenOneTickPerTick(t *testing.T) { // items 16, 22
	e := newEnv(t, game.Config{})
	info := e.start("s", "clean")
	c := e.attach("s", info.ID, 0)
	msgs := e.toEnd(c)
	if len(msgs) != 102 { // run_started, then ticks 0..100
		t.Fatalf("got %d messages, want 102", len(msgs))
	}
	contiguous(t, msgs, 1)
	first := msgs[0]
	wantPipeline := protocol.Pipeline{Blocks: []string{"lint", "prod"}, Edges: [][2]string{{"start", "lint"}, {"lint", "prod"}}}
	p := first.Payload
	if first.Type != "run_started" || first.Tick != 0 || p.RunID != info.ID || p.Level != "clean" || p.EndTick != 100 || p.TicksPerMinute != 10 {
		t.Errorf("run_started = %s", first.raw)
	}
	if !reflect.DeepEqual(p.Pipeline, wantPipeline) {
		t.Errorf("pipeline = %+v, want %+v", p.Pipeline, wantPipeline)
	}
	for i, m := range msgs[1:] {
		if m.Type != "tick" || m.Tick != int64(i) || m.Payload.Score == nil || m.Payload.Events == nil {
			t.Fatalf("message %d = %s, want tick %d with events (maybe empty) and a score", i+2, m.raw, i)
		}
	}
	// One clean commit: deployed at tick 20 (two one-minute blocks), worth 10 points.
	for tick, want := range map[int]int{0: 0, 19: 0, 20: 10, 100: 10} {
		if got := *msgs[tick+1].Payload.Score; got != want {
			t.Errorf("score at tick %d = %d, want %d", tick, got, want)
		}
	}
	end, ok := find(msgs[101], "run_ended")
	if !ok || end.Result == nil || end.Result.Score != 10 {
		t.Errorf("last tick = %s, want run_ended with result score 10", msgs[101].raw)
	}
	if got := e.done(c); got != game.ReasonEnded {
		t.Errorf("reason = %v, want ReasonEnded", got)
	}
}

func TestClockStartsAtFirstAttachAndTicksEvery100ms(t *testing.T) { // item 18
	e := newEnv(t, game.Config{})
	info := e.start("s", "clean")
	e.advance(10 * time.Second)
	c := e.attach("s", info.ID, 0)
	if got := e.drain(c); len(got) > 2 {
		t.Fatalf("%d messages right after the first attach: the clock ran before it", len(got))
	}
	e.read(c, 3)
	e.drain(c)
	e.advance(99 * time.Millisecond)
	if got := e.drain(c); len(got) != 0 {
		t.Errorf("%d messages after 99 ms, want none", len(got))
	}
	e.advance(time.Millisecond)
	if got := e.drain(c); len(got) != 1 {
		t.Errorf("%d messages at 100 ms, want 1", len(got))
	}
}

func command(kind string, commit int, block string) protocol.CommandPayload {
	if block == "" {
		return protocol.CommandPayload{Kind: kind}
	}
	return protocol.CommandPayload{Kind: kind, Job: &protocol.JobID{Commit: commit, Block: block}}
}

// sendAndSee sends a command while the game is between ticks, returns the tick message that
// holds the outcome, and checks the command was applied and recorded at the next tick.
func (e *env) sendAndSee(c *game.Conn, id string, cmd protocol.CommandPayload, outcome string) message {
	e.t.Helper()
	e.drain(c)
	before := int64(e.logLen(id)) - 2 // seq 1 is run_started, seq 2 is tick 0
	if err := c.Send(cmd); err != nil {
		e.t.Fatalf("Send(%+v): %v", cmd, err)
	}
	m := e.until(c, outcome)
	if m.Tick != before+1 {
		e.t.Errorf("%s arrived at tick %d, want the next tick %d", outcome, m.Tick, before+1)
	}
	rec, _ := e.reg.Record(id)
	if n := len(rec.Commands); n == 0 || int64(rec.Commands[n-1].Tick) != m.Tick {
		e.t.Errorf("command log %+v, want its last entry stamped tick %d", rec.Commands, m.Tick)
	}
	return m
}

func TestRetryIsAppliedAtTheNextTick(t *testing.T) { // items 19, 29
	e := newEnv(t, game.Config{})
	info := e.start("s", "flaky")
	c := e.attach("s", info.ID, 0)
	e.until(c, "job_failed")
	m := e.sendAndSee(c, info.ID, command("retry", 1, "lint"), "retry")
	got, _ := find(m, "retry")
	if want := (protocol.Event{Kind: "retry", Commit: 1, Block: "lint", Attempt: 2}); !reflect.DeepEqual(got, want) {
		t.Errorf("retry event = %+v, want %+v", got, want)
	}
}

func TestRollbackRevertsTheDeploy(t *testing.T) { // item 19
	e := newEnv(t, game.Config{})
	info := e.start("s", "buggy")
	c := e.attach("s", info.ID, 0)
	e.until(c, "incident_started")
	m := e.sendAndSee(c, info.ID, command("rollback", 0, ""), "rollback")
	if _, ok := find(m, "incident_resolved"); !ok {
		t.Errorf("tick %s: want incident_resolved with the rollback", m.raw)
	}
}

func TestInvalidCommandsAreRejectedByTheEngineNotBySend(t *testing.T) { // item 19
	e := newEnv(t, game.Config{})
	info := e.start("s", "clean")
	c := e.attach("s", info.ID, 0)
	e.read(c, 2)
	for name, cmd := range map[string]protocol.CommandPayload{
		"nothing to roll back": command("rollback", 0, ""),
		"no such job":          command("retry", 99, "lint"),
		"retry without a job":  command("retry", 0, ""),
		"unknown kind":         command("pause", 0, ""),
	} {
		t.Log(name)
		e.sendAndSee(c, info.ID, cmd, "command_rejected")
	}
}

func TestLiveRunsReplayToTheSameEvents(t *testing.T) { // items 16, 29
	for _, f := range sampleLevels(t) {
		t.Run(f.Level.Name, func(t *testing.T) {
			e := newEnv(t, game.Config{Levels: sampleLevels(t)})
			p, _ := f.Pipeline("reasonable")
			info, err := e.reg.Start("s", "192.0.2.1", f.Level.Name, p.Pipeline)
			if err != nil {
				t.Fatal(err)
			}
			c := e.attach("s", info.ID, 0)
			var msgs []message
			reconnected := false
			for range 2000 {
				m, ok := e.next(c)
				if !ok {
					break
				}
				msgs = append(msgs, m)
				for _, ev := range m.Payload.Events {
					switch ev.Kind {
					case "job_failed":
						_ = c.Send(command("retry", ev.Commit, ev.Block))
					case "incident_started":
						_ = c.Send(command("rollback", 0, ""))
					}
				}
				if m.Tick == 250 && !reconnected {
					reconnected = true
					c.Close()
					e.done(c)
					c = e.attach("s", info.ID, m.Seq)
				}
			}
			if len(msgs) != 602 {
				t.Fatalf("got %d messages, want run_started and ticks 0..600", len(msgs))
			}
			contiguous(t, msgs, 1)

			rec, ok := e.reg.Record(info.ID)
			if !ok {
				t.Fatal("no record of the finished run")
			}
			if rec.Level != f.Level.Name || rec.Seed != f.Seed || !reflect.DeepEqual(rec.Pipeline, p.Pipeline) {
				t.Errorf("record level %q seed %d pipeline %+v", rec.Level, rec.Seed, rec.Pipeline)
			}
			if len(rec.Commands) == 0 {
				t.Fatal("no commands recorded: the run exercised nothing")
			}
			if len(rec.Messages) != len(msgs) {
				t.Fatalf("record holds %d messages, sent %d", len(rec.Messages), len(msgs))
			}
			g, err := sim.New(f.Level, rec.Pipeline, rec.Seed)
			if err != nil {
				t.Fatal(err)
			}
			cmds := rec.Commands
			for tick := sim.Tick(0); tick <= g.End(); tick++ {
				var now []sim.Command
				for len(cmds) > 0 && cmds[0].Tick == tick {
					now, cmds = append(now, cmds[0]), cmds[1:]
				}
				events, err := g.Advance(tick, now)
				if err != nil {
					t.Fatalf("replay tick %d: %v", tick, err)
				}
				want := []protocol.Event{}
				for _, ev := range events {
					w, err := game.WireEvent(ev)
					if err != nil {
						t.Fatal(err)
					}
					want = append(want, w)
				}
				m := msgs[tick+1]
				got, _ := json.Marshal(m.Payload.Events)
				expected, _ := json.Marshal(want)
				if string(got) != string(expected) {
					t.Fatalf("tick %d: live events %s, replay %s", tick, got, expected)
				}
				if *m.Payload.Score != g.Score() {
					t.Fatalf("tick %d: live score %d, replay %d", tick, *m.Payload.Score, g.Score())
				}
			}
			if len(cmds) != 0 {
				t.Errorf("%d recorded commands were not replayed (out of order or past the end)", len(cmds))
			}
		})
	}
}

// engineEventKinds reads every EventKind constant from the engine's source, so a new kind
// without a wire mapping fails here (item 17).
func engineEventKinds(t *testing.T) []sim.EventKind {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "sim", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var kinds []sim.EventKind
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			v, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			if id, ok := v.Type.(*ast.Ident); !ok || id.Name != "EventKind" {
				return true
			}
			for _, val := range v.Values {
				if lit, ok := val.(*ast.BasicLit); ok {
					s, err := strconv.Unquote(lit.Value)
					if err != nil {
						t.Fatal(err)
					}
					kinds = append(kinds, sim.EventKind(s))
				}
			}
			return true
		})
	}
	return kinds
}

func TestEveryEngineEventKindHasAWireMapping(t *testing.T) { // item 17
	kinds := engineEventKinds(t)
	if len(kinds) < 15 {
		t.Fatalf("found %d event kinds, want at least 15", len(kinds))
	}
	for _, k := range kinds {
		w, err := game.WireEvent(sim.Event{Kind: k})
		if err != nil || w.Kind != string(k) {
			t.Errorf("WireEvent(%q) = %+v, %v", k, w, err)
		}
	}
	if _, err := game.WireEvent(sim.Event{Kind: "teleported"}); err == nil {
		t.Error("WireEvent accepted an unmapped kind")
	}
}

func TestWireEventAndResultKeepEveryField(t *testing.T) { // item 17
	lead, cfr, ttr := 3, 500, 2
	r := sim.Result{
		Score: 1, Stars: 2, Deploys: 3, RevertedDeploys: 4, Rejected: 5, Dropped: 6, DowntimeMinutes: 7,
		BugsInProd: map[sim.BugType]int{sim.Logic: 8}, Caught: map[sim.BlockKind]int{sim.Unit: 9},
		DeployFrequency: 10, LeadTimeMinutes: &lead, ChangeFailureRate: &cfr, TimeToRestoreMinutes: &ttr,
	}
	want := protocol.Result{
		Score: 1, Stars: 2, Deploys: 3, RevertedDeploys: 4, Rejected: 5, Dropped: 6, DowntimeMinutes: 7,
		BugsInProd: map[string]int{"logic": 8}, Caught: map[string]int{"unit": 9},
		DeployFrequency: 10, LeadTimeMinutes: &lead, ChangeFailureRate: &cfr, TimeToRestoreMinutes: &ttr,
	}
	if got := game.WireResult(r); !reflect.DeepEqual(got, want) {
		t.Errorf("WireResult = %+v, want %+v", got, want)
	}
	empty := game.WireResult(sim.Result{})
	if empty.LeadTimeMinutes != nil || empty.ChangeFailureRate != nil || empty.TimeToRestoreMinutes != nil {
		t.Errorf("metrics with nothing to measure = %+v, want nil", empty)
	}
	got, err := game.WireEvent(sim.Event{
		Seq: 9, Tick: 9, Kind: sim.EvRunEnded, Commit: 1, Block: sim.Unit, Attempt: 2,
		Incident: 3, Reason: "why", Result: &r,
	})
	wantEvent := protocol.Event{Kind: "run_ended", Commit: 1, Block: "unit", Attempt: 2, Incident: 3, Reason: "why", Result: &want}
	if err != nil || !reflect.DeepEqual(got, wantEvent) {
		t.Errorf("WireEvent = %+v, %v; want %+v", got, err, wantEvent)
	}
}

func TestTheBugIsSentOnlyWhenTheGameRevealsIt(t *testing.T) { // item 17, D50
	// A bug type is hidden until a block catches it or it reaches prod as an incident;
	// sending it earlier would show it in the browser's network tab.
	revealed := map[string]bool{"commit_rejected": true, "incident_started": true, "incident_resolved": true}
	for _, k := range engineEventKinds(t) {
		w, err := game.WireEvent(sim.Event{Kind: k, Commit: 1, Bug: sim.Logic})
		if err != nil {
			t.Fatal(err)
		}
		if want := map[bool]string{true: "logic"}[revealed[string(k)]]; w.Bug != want {
			t.Errorf("%s: bug %q on the wire, want %q", k, w.Bug, want)
		}
	}
}
