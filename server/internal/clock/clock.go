// Package clock is the injectable clock of the game goroutines (spec 0005 item 18): the real
// clock in production, and a manual one in tests, so a test moves time instead of waiting.
package clock

import (
	"sort"
	"sync"
	"time"
)

// Clock tells the time and makes tickers and timers.
type Clock interface {
	Now() time.Time
	NewTicker(d time.Duration) Ticker
	NewTimer(d time.Duration) Timer
}

// Ticker delivers the time every period until stopped.
type Ticker interface {
	C() <-chan time.Time
	Stop()
}

// Timer delivers the time once.
type Timer interface {
	C() <-chan time.Time
	// Stop stops the timer; it reports whether the timer was still active.
	Stop() bool
}

// Real returns the system clock.
func Real() Clock { return realClock{} }

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) NewTicker(d time.Duration) Ticker { return realTicker{time.NewTicker(d)} }

func (realClock) NewTimer(d time.Duration) Timer { return realTimer{time.NewTimer(d)} }

type realTicker struct{ t *time.Ticker }

func (r realTicker) C() <-chan time.Time { return r.t.C }
func (r realTicker) Stop()               { r.t.Stop() }

type realTimer struct{ t *time.Timer }

func (r realTimer) C() <-chan time.Time { return r.t.C }
func (r realTimer) Stop() bool          { return r.t.Stop() }

// Fake is a clock that moves only on Advance. Its channels are unbuffered: Advance delivers
// each due tick or timer in time order (ties in creation order) and waits until it is
// received, so when Advance returns, every receiver has seen its time. Stopping a ticker or
// timer releases an Advance blocked on it.
type Fake struct {
	mu      sync.Mutex
	now     time.Time
	nextID  uint64
	waiters map[uint64]*waiter
}

type waiter struct {
	id      uint64
	at      time.Time
	period  time.Duration // 0 for a timer
	c       chan time.Time
	stopped chan struct{}
	stop    sync.Once
}

// NewFake returns a fake clock reading start.
func NewFake(start time.Time) *Fake {
	return &Fake{now: start, waiters: map[uint64]*waiter{}}
}

// Now returns the fake time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Waiters returns how many tickers and timers are active.
func (f *Fake) Waiters() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.waiters)
}

func (f *Fake) add(d, period time.Duration) *waiter {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	w := &waiter{id: f.nextID, at: f.now.Add(d), period: period, c: make(chan time.Time), stopped: make(chan struct{})}
	f.waiters[w.id] = w
	return w
}

// remove reports whether w was still active.
func (f *Fake) remove(w *waiter) bool {
	f.mu.Lock()
	_, ok := f.waiters[w.id]
	delete(f.waiters, w.id)
	f.mu.Unlock()
	w.stop.Do(func() { close(w.stopped) })
	return ok
}

// NewTicker returns a ticker with period d.
func (f *Fake) NewTicker(d time.Duration) Ticker {
	if d <= 0 {
		panic("clock: non-positive ticker period")
	}
	return fakeTicker{f, f.add(d, d)}
}

// NewTimer returns a timer that fires after d.
func (f *Fake) NewTimer(d time.Duration) Timer { return fakeTimer{f, f.add(d, 0)} }

// Advance moves the clock on by d, delivering everything due on the way.
func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	end := f.now.Add(d)
	f.mu.Unlock()
	for {
		f.mu.Lock()
		w := f.due(end)
		if w == nil {
			f.now = end
			f.mu.Unlock()
			return
		}
		at := w.at
		f.now = at
		if w.period > 0 {
			w.at = at.Add(w.period)
		} else {
			delete(f.waiters, w.id)
		}
		f.mu.Unlock()
		select {
		case w.c <- at:
		case <-w.stopped:
		}
	}
}

// due returns the earliest waiter due by end, ties broken by creation order. f.mu is held.
func (f *Fake) due(end time.Time) *waiter {
	ws := make([]*waiter, 0, len(f.waiters))
	for _, w := range f.waiters {
		if !w.at.After(end) {
			ws = append(ws, w)
		}
	}
	if len(ws) == 0 {
		return nil
	}
	sort.Slice(ws, func(i, j int) bool {
		if !ws[i].at.Equal(ws[j].at) {
			return ws[i].at.Before(ws[j].at)
		}
		return ws[i].id < ws[j].id
	})
	return ws[0]
}

type fakeTicker struct {
	f *Fake
	w *waiter
}

func (t fakeTicker) C() <-chan time.Time { return t.w.c }
func (t fakeTicker) Stop()               { t.f.remove(t.w) }

type fakeTimer struct {
	f *Fake
	w *waiter
}

func (t fakeTimer) C() <-chan time.Time { return t.w.c }
func (t fakeTimer) Stop() bool          { return t.f.remove(t.w) }
