package clock_test

// Spec 0005 item 18: the injectable clock, real in production and manual in tests.

import (
	"testing"
	"time"

	"github.com/vschetko/ship-it/server/internal/clock"
)

var start = time.Date(2026, 1, 2, 9, 0, 0, 0, time.UTC)

// advance runs f.Advance(d) and returns a channel closed when it returns.
func advance(f *clock.Fake, d time.Duration) <-chan struct{} {
	done := make(chan struct{})
	go func() { f.Advance(d); close(done) }()
	return done
}

func receive(t *testing.T, c <-chan time.Time, what string) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(2 * time.Second):
		t.Fatalf("%s did not deliver", what)
	}
}

func finished(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Advance did not return")
	}
}

func TestFakeNowMovesOnlyOnAdvance(t *testing.T) { // item 18
	f := clock.NewFake(start)
	if !f.Now().Equal(start) {
		t.Fatalf("Now = %v, want %v", f.Now(), start)
	}
	f.Advance(90 * time.Second)
	if want := start.Add(90 * time.Second); !f.Now().Equal(want) {
		t.Errorf("Now = %v, want %v", f.Now(), want)
	}
}

func TestFakeDeliversInTimeOrderThenCreationOrder(t *testing.T) { // item 18
	f := clock.NewFake(start)
	tick := f.NewTicker(100 * time.Millisecond)
	tm := f.NewTimer(200 * time.Millisecond)
	early := f.NewTimer(50 * time.Millisecond)
	if got := f.Waiters(); got != 3 {
		t.Fatalf("Waiters = %d, want 3", got)
	}
	done := advance(f, 200*time.Millisecond)
	for i, want := range []<-chan time.Time{early.C(), tick.C(), tick.C(), tm.C()} {
		// The other channels; the expected one must not also be an "out of order" case, or
		// select would pick between the two at random.
		var others []<-chan time.Time
		for _, c := range []<-chan time.Time{early.C(), tick.C(), tm.C()} {
			if c != want {
				others = append(others, c)
			}
		}
		select {
		case <-want:
		case <-others[0]:
			t.Fatalf("delivery %d out of order", i)
		case <-others[1]:
			t.Fatalf("delivery %d out of order", i)
		case <-time.After(2 * time.Second):
			t.Fatalf("delivery %d never came", i)
		}
	}
	finished(t, done)
	if got := f.Waiters(); got != 1 {
		t.Errorf("Waiters = %d, want 1: fired timers no longer wait", got)
	}
}

func TestFakeAdvanceBlocksUntilReceived(t *testing.T) { // item 18
	f := clock.NewFake(start)
	tm := f.NewTimer(time.Second)
	done := advance(f, time.Second)
	select {
	case <-done:
		t.Fatal("Advance returned before the delivery was received")
	case <-time.After(20 * time.Millisecond):
	}
	receive(t, tm.C(), "timer")
	finished(t, done)
}

func TestFakeSkipsStoppedOnes(t *testing.T) { // item 18
	f := clock.NewFake(start)
	tick := f.NewTicker(time.Second)
	tm := f.NewTimer(time.Second)
	tick.Stop()
	if !tm.Stop() {
		t.Error("Stop of an active timer = false, want true")
	}
	if got := f.Waiters(); got != 0 {
		t.Errorf("Waiters = %d, want 0", got)
	}
	finished(t, advance(f, time.Hour))
}

func TestRealClockTicks(t *testing.T) { // item 18
	c := clock.Real()
	before := time.Now()
	if c.Now().Before(before) {
		t.Error("Real().Now() is behind time.Now()")
	}
	tick := c.NewTicker(time.Millisecond)
	defer tick.Stop()
	receive(t, tick.C(), "real ticker")
	receive(t, c.NewTimer(time.Millisecond).C(), "real timer")
}
