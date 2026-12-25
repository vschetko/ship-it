package game_test

// Spec 0005 items 13-15, 20-28, 30, 32: ownership, limits, resume, shutdown, logs.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vschetko/ship-it/server/internal/game"
)

func TestDefaults(t *testing.T) { // items 14, 18, 20, 22, 24-26
	if game.DefaultMaxRuns != 200 || game.DefaultMaxRunsPerIP != 3 || game.DefaultSendBuffer != 64 || game.DefaultMaxCommandsPerSecond != 20 {
		t.Error("limits: want 200 runs, 3 per IP, 64 messages, 20 commands a second")
	}
	if game.DefaultAttachTimeout != 30*time.Second || game.DefaultResumeTimeout != 30*time.Second ||
		game.DefaultFinishedTTL != 5*time.Minute || game.TickInterval != 100*time.Millisecond {
		t.Error("times: want 30 s to attach, 30 s to resume, 5 min kept, 100 ms a tick")
	}
}

func TestCloseCodes(t *testing.T) { // items 20-22, 26, 30
	for reason, code := range map[game.CloseReason]int{
		game.ReasonNone: 0, game.ReasonEnded: 1000, game.ReasonTooSlow: 4001,
		game.ReasonReplaced: 4002, game.ReasonShutdown: 1001, game.ReasonPolicy: 1008,
	} {
		if got := reason.Code(); got != code {
			t.Errorf("reason %d: Code() = %d, want %d", reason, got, code)
		}
	}
}

func TestOnlyTheOwnerCanAttach(t *testing.T) { // items 13, 15
	e := newEnv(t, game.Config{})
	info := e.start("owner", "clean")
	for name, try := range map[string]struct {
		session, id string
		after       uint64
	}{
		"another session":                   {"other", info.ID, 0},
		"another session, after too far on": {"other", info.ID, 1000},
		"unknown run":                       {"owner", "AAAAAAAAAAAAAAAAAAAAAA", 0},
	} {
		if _, err := e.reg.Attach(try.session, try.id, try.after); !errors.Is(err, game.ErrGone) {
			t.Errorf("%s: err = %v, want ErrGone", name, err)
		}
	}
	if _, err := e.reg.Attach("owner", info.ID, 1000); !errors.Is(err, game.ErrBadAfter) {
		t.Errorf("after beyond the last seq: err = %v, want ErrBadAfter", err)
	}
	e.attach("owner", info.ID, 0)
}

func TestStartingARunAbandonsTheSessionsPreviousRun(t *testing.T) { // item 14
	e := newEnv(t, game.Config{})
	waiting := e.start("s", "clean")
	live := e.start("s", "clean")
	e.gone("s", waiting.ID)
	c := e.attach("s", live.ID, 0)
	e.read(c, 3)
	e.start("s", "clean")
	e.gone("s", live.ID)
	e.drain(c)
	e.done(c)
	e.eventually("no live run", func() bool { return e.reg.Active() == 0 })
}

func TestAtMostThreeRunsPerIP(t *testing.T) { // item 14
	e := newEnv(t, game.Config{})
	for i := range 3 {
		if _, err := e.reg.Start(fmt.Sprint("s", i), "198.51.100.1", "clean", lintProd); err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
	}
	if _, err := e.reg.Start("s3", "198.51.100.1", "clean", lintProd); !errors.Is(err, game.ErrTooManyForIP) {
		t.Errorf("fourth run from one IP: err = %v, want ErrTooManyForIP", err)
	}
	if _, err := e.reg.Start("s3", "198.51.100.2", "clean", lintProd); err != nil {
		t.Errorf("another IP: %v", err)
	}
	if _, err := e.reg.Start("s0", "198.51.100.1", "clean", lintProd); err != nil {
		t.Errorf("restart of a session at the cap: %v, want its previous run abandoned first", err)
	}
}

func TestAtMost200RunsByDefault(t *testing.T) { // item 14
	e := newEnv(t, game.Config{})
	for i := range 200 {
		if _, err := e.reg.Start(fmt.Sprint("s", i), fmt.Sprint("ip", i), "clean", lintProd); err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
	}
	if _, err := e.reg.Start("s200", "ip200", "clean", lintProd); !errors.Is(err, game.ErrBusy) {
		t.Errorf("run 201: err = %v, want ErrBusy", err)
	}
}

func TestFinishedRunsDoNotCountTowardsTheLimits(t *testing.T) { // item 14
	e := newEnv(t, game.Config{MaxRuns: 1, MaxRunsPerIP: 1})
	first := e.start("a", "clean")
	c := e.attach("a", first.ID, 0)
	e.toEnd(c)
	e.eventually("no live run", func() bool { return e.reg.Active() == 0 })
	e.start("b", "clean")
	if _, err := e.reg.Start("c", "192.0.2.9", "clean", lintProd); !errors.Is(err, game.ErrBusy) {
		t.Errorf("err = %v, want ErrBusy", err)
	}
}

func TestASecondAttachReplacesTheFirst(t *testing.T) { // item 21
	e := newEnv(t, game.Config{})
	info := e.start("s", "clean")
	first := e.attach("s", info.ID, 0)
	seen := e.read(first, 5)
	second := e.attach("s", info.ID, seen[4].Seq)
	if got := e.done(first); got != game.ReasonReplaced {
		t.Errorf("first connection: reason %v, want ReasonReplaced", got)
	}
	first.Close() // the replaced socket going away must not pause the newer one
	contiguous(t, e.read(second, 5), 6)
	if e.reg.Active() != 1 {
		t.Errorf("Active = %d, want 1", e.reg.Active())
	}
}

func TestDisconnectPausesAndResumeSendsTheRest(t *testing.T) { // items 23, 24
	e := newEnv(t, game.Config{})
	info := e.start("s", "clean")
	c := e.attach("s", info.ID, 0)
	seen := e.read(c, 10)
	c.Close()
	e.done(c)
	before := e.logLen(info.ID)
	for range 100 {
		e.advance(game.TickInterval)
	}
	after := e.logLen(info.ID)
	if after > before+1 {
		t.Fatalf("the log grew from %d to %d messages over 10 s with no connection: the clock did not stop", before, after)
	}
	if e.reg.Active() != 1 {
		t.Errorf("Active = %d while paused, want 1", e.reg.Active())
	}

	c = e.attach("s", info.ID, seen[4].Seq)
	backlog := e.drain(c)
	if len(backlog) < after-5 {
		t.Fatalf("%d messages re-sent without moving the clock, want the %d after seq 5", len(backlog), after-5)
	}
	contiguous(t, backlog, 6)
	for i, m := range backlog[:5] {
		if string(m.raw) != string(seen[5+i].raw) {
			t.Errorf("re-sent seq %d = %s, first sent %s", m.Seq, m.raw, seen[5+i].raw)
		}
	}
	more := e.read(c, 3) // no countdown: the next ticks come at once
	contiguous(t, more, backlog[len(backlog)-1].Seq+1)
}

func TestResumeFromZeroGetsTheWholeRunEvenBeyondTheSendBuffer(t *testing.T) { // items 24, 26
	e := newEnv(t, game.Config{SendBuffer: 4})
	info := e.start("s", "clean")
	c := e.attach("s", info.ID, 0)
	seen := e.read(c, 30)
	c.Close()
	e.done(c)
	n := e.logLen(info.ID)
	c = e.attach("s", info.ID, 0)
	all := e.read(c, n)
	contiguous(t, all, 1)
	if string(all[29].raw) != string(seen[29].raw) {
		t.Errorf("seq 30 changed on resume: %s, was %s", all[29].raw, seen[29].raw)
	}
}

func TestASlowClientIsDisconnectedAndResumes(t *testing.T) { // item 26
	e := newEnv(t, game.Config{SendBuffer: 2})
	info := e.start("s", "clean")
	c := e.attach("s", info.ID, 0)
	for i := 0; ; i++ {
		select {
		case <-c.Done():
		case <-time.After(quiet):
			if i > 20 {
				t.Fatal("a client that reads nothing was never disconnected")
			}
			e.advance(game.TickInterval)
			continue
		}
		break
	}
	if c.Reason() != game.ReasonTooSlow {
		t.Fatalf("reason = %v, want ReasonTooSlow", c.Reason())
	}
	got := e.drain(c)
	contiguous(t, got, 1)
	before := e.logLen(info.ID)
	for range 20 {
		e.advance(game.TickInterval)
	}
	if after := e.logLen(info.ID); after > before+1 {
		t.Errorf("log grew from %d to %d: the game did not pause", before, after)
	}
	c = e.attach("s", info.ID, uint64(len(got)))
	contiguous(t, e.read(c, 10), uint64(len(got))+1)
}

func TestARunNeverAttachedIsAbandonedAfter30Seconds(t *testing.T) { // item 25
	e := newEnv(t, game.Config{MaxRuns: 1})
	info := e.start("s", "clean")
	e.advance(30 * time.Second)
	e.gone("s", info.ID)
	if _, ok := e.reg.Record(info.ID); ok {
		t.Error("the abandoned run is still in memory")
	}
	e.start("other", "clean") // its slot is free
}

func TestARunAttachedWithin30SecondsIsKept(t *testing.T) { // item 25
	e := newEnv(t, game.Config{})
	info := e.start("s", "clean")
	e.advance(29 * time.Second)
	e.attach("s", info.ID, 0)
}

func TestAPausedRunIsAbandonedAfter30Seconds(t *testing.T) { // item 25
	e := newEnv(t, game.Config{})
	info := e.start("s", "clean")
	c := e.attach("s", info.ID, 0)
	e.read(c, 5)
	c.Close()
	e.done(c)
	for range 29 {
		e.advance(time.Second)
	}
	if _, ok := e.reg.Record(info.ID); !ok || e.reg.Active() != 1 {
		t.Fatalf("freed before 30 s (active %d)", e.reg.Active())
	}
	for range 2 {
		e.advance(time.Second)
	}
	e.eventually("the run is freed", func() bool { return e.reg.Active() == 0 })
	e.gone("s", info.ID)
}

func TestAFinishedRunIsKeptFiveMinutes(t *testing.T) { // item 22
	e := newEnv(t, game.Config{})
	info := e.start("s", "clean")
	e.toEnd(e.attach("s", info.ID, 0))
	e.eventually("the run has a timer", func() bool { return e.clk.Waiters() >= 1 })
	e.advance(5*time.Minute - time.Second)
	c := e.attach("s", info.ID, 100)
	rest := e.toEnd(c)
	if len(rest) != 2 {
		t.Fatalf("reattach after=100: %d messages, want seq 101 and 102", len(rest))
	}
	contiguous(t, rest, 101)
	if got := e.done(c); got != game.ReasonEnded {
		t.Errorf("reason = %v, want ReasonEnded", got)
	}
	e.advance(2 * time.Second)
	e.eventually("the run is freed", func() bool { _, ok := e.reg.Record(info.ID); return !ok })
	e.gone("s", info.ID)
}

func TestTheTwentyFirstCommandWithinASecondClosesTheConnection(t *testing.T) { // item 20
	e := newEnv(t, game.Config{})
	info := e.start("s", "clean")
	c := e.attach("s", info.ID, 0)
	e.read(c, 2)
	send := func(n int) {
		t.Helper()
		for i := range n {
			if err := c.Send(command("rollback", 0, "")); err != nil {
				t.Fatalf("command %d: %v", i+1, err)
			}
		}
	}
	send(20)
	e.advance(1100 * time.Millisecond)
	e.drain(c)
	send(10)
	e.advance(900 * time.Millisecond)
	e.drain(c)
	send(10)
	if err := c.Send(command("rollback", 0, "")); !errors.Is(err, game.ErrTooManyCommands) {
		t.Fatalf("21st command within a second: err = %v, want ErrTooManyCommands", err)
	}
	e.drain(c)
	if got := e.done(c); got != game.ReasonPolicy {
		t.Errorf("reason = %v, want ReasonPolicy", got)
	}
	if err := c.Send(command("rollback", 0, "")); !errors.Is(err, game.ErrConnClosed) {
		t.Errorf("Send after the end: err = %v, want ErrConnClosed", err)
	}
}

func TestActiveCountsAttachedAndPausedRuns(t *testing.T) { // item 31
	e := newEnv(t, game.Config{})
	info := e.start("s", "clean")
	if got := e.reg.Active(); got != 0 {
		t.Errorf("waiting: Active = %d, want 0", got)
	}
	c := e.attach("s", info.ID, 0)
	e.eventually("attached counts", func() bool { return e.reg.Active() == 1 })
	c.Close()
	e.done(c)
	if got := e.reg.Active(); got != 1 {
		t.Errorf("paused: Active = %d, want 1", got)
	}
}

func TestCloseEndsEveryGameAndRefusesNewOnes(t *testing.T) { // items 28, 30
	e := newEnv(t, game.Config{})
	live := e.start("a", "clean")
	e.start("b", "clean") // waiting
	c := e.attach("a", live.ID, 0)
	e.read(c, 3)
	e.reg.Close()
	e.drain(c)
	if got := e.done(c); got != game.ReasonShutdown {
		t.Errorf("reason = %v, want ReasonShutdown", got)
	}
	if _, err := e.reg.Start("c", "192.0.2.1", "clean", lintProd); !errors.Is(err, game.ErrClosing) {
		t.Errorf("Start after Close: err = %v, want ErrClosing", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := e.reg.Wait(ctx); err != nil {
		t.Errorf("Wait: %v", err)
	}
}

func TestEveryRunEventIsLoggedWithoutSecrets(t *testing.T) { // item 32
	e := newEnv(t, game.Config{SendBuffer: 2})
	const session, ip = "SECRET-SESSION-ID", "203.0.113.77"
	info, err := e.reg.Start(session, ip, "clean", lintProd)
	if err != nil {
		t.Fatal(err)
	}
	e.eventually("timer", func() bool { return e.clk.Waiters() >= 1 })
	a := e.attach(session, info.ID, 0)
	e.drain(a)
	b := e.attach(session, info.ID, 0) // replaces a
	e.done(a)
	b.Close() // pauses
	e.done(b)
	slow := e.attach(session, info.ID, 0) // resumes
	for i := 0; i < 30; i++ {
		e.advance(game.TickInterval)
		select {
		case <-slow.Done(): // too slow
			i = 30
		case <-time.After(quiet):
		}
	}
	c := e.attach(session, info.ID, 0)
	e.toEnd(c) // ended
	other, err := e.reg.Start("another", ip, "clean", lintProd)
	if err != nil {
		t.Fatal(err)
	}
	e.eventually("timer", func() bool { return e.clk.Waiters() >= 2 })
	e.advance(31 * time.Second) // abandoned
	e.gone("another", other.ID)

	lines := func(id string) []string {
		var out []string
		for _, l := range strings.Split(e.logs.String(), "\n") {
			if strings.Contains(l, id) {
				out = append(out, strings.NewReplacer("_", " ", "-", " ").Replace(strings.ToLower(l)))
			}
		}
		return out
	}
	has := func(id, word string) {
		t.Helper()
		e.eventually(fmt.Sprintf("a %q log line with the run id and level", word), func() bool {
			for _, l := range lines(id) {
				if strings.Contains(l, word) && strings.Contains(l, "clean") {
					return true
				}
			}
			return false
		})
	}
	for _, word := range []string{"created", "attached", "replaced", "paused", "resumed", "too slow", "ended"} {
		has(info.ID, word)
	}
	has(other.ID, "abandoned")
	for _, secret := range []string{session, ip} {
		if strings.Contains(e.logs.String(), secret) {
			t.Errorf("the logs contain %q", secret)
		}
	}
}
