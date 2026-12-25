// Package bot plays the run phase of a level for a given pipeline (spec 0004 items 1–7).
// cmd/balance measures levels with it, and the landing replay (day 11) records one of its
// runs.
//
// The bot decides which commands go into replays and balance results, so it follows the
// simulation core's determinism rules (ADR 0001): no time, no randomness, no goroutines, no
// ranging over maps. depguard and the simrules AST check enforce them here too.
package bot

import (
	"fmt"

	"github.com/vschetko/ship-it/server/internal/sim"
)

// Policy decides a player's commands. Decide is called after every tick, from 0 to End, with
// that tick's events (possibly none); each command it returns must have a Tick after now.
// A policy may keep state, so give Play a fresh one for every run.
type Policy interface {
	Decide(now sim.Tick, events []sim.Event) []sim.Command
}

// Run is one played run: everything a replay needs.
type Run struct {
	Seed     uint64        `json:"seed"`
	Commands []sim.Command `json:"commands"` // in tick order, then the order Decide returned them
	Events   []sim.Event   `json:"events"`
	Result   sim.Result    `json:"result"`
}

// Play runs a game tick by tick and lets pol react after each tick. Commands stamped after
// End can never apply, so they are dropped, and not logged.
func Play(lvl sim.Level, p sim.Pipeline, seed uint64, pol Policy) (Run, error) {
	g, err := sim.New(lvl, p, seed)
	if err != nil {
		return Run{}, fmt.Errorf("bot: %w", err)
	}
	run := Run{Seed: seed, Commands: []sim.Command{}, Events: []sim.Event{}}
	var pending []sim.Command // sorted by tick; equal ticks keep the order they came in
	for t := sim.Tick(0); t <= g.End(); t++ {
		n := 0
		for n < len(pending) && pending[n].Tick == t {
			n++
		}
		due := pending[:n:n]
		pending = pending[n:]
		evs, err := g.Advance(t, due)
		if err != nil {
			return Run{}, fmt.Errorf("bot: tick %d: %w", t, err)
		}
		run.Commands = append(run.Commands, due...)
		run.Events = append(run.Events, evs...)
		for _, c := range pol.Decide(t, evs) {
			if c.Tick <= t {
				return Run{}, fmt.Errorf("bot: Decide(%d) returned a %s command stamped %d, want a tick after %d", t, c.Kind, c.Tick, t)
			}
			if c.Tick > g.End() {
				continue
			}
			pending = insertByTick(pending, c)
		}
	}
	res, ok := g.Result()
	if !ok {
		return Run{}, fmt.Errorf("bot: the run did not end at tick %d", g.End())
	}
	run.Result = res
	return run, nil
}

// insertByTick inserts c after every command with a tick at or before c's.
func insertByTick(cmds []sim.Command, c sim.Command) []sim.Command {
	i := len(cmds)
	for i > 0 && cmds[i-1].Tick > c.Tick {
		i--
	}
	cmds = append(cmds, sim.Command{})
	copy(cmds[i+1:], cmds[i:])
	cmds[i] = c
	return cmds
}

type idle struct{}

func (idle) Decide(sim.Tick, []sim.Event) []sim.Command { return nil }

// Idle never acts: the baseline.
func Idle() Policy { return idle{} }

// Attentive reacts to every failure and incident after a fixed delay (spec 0004 item 4): it
// retries each failed job, and on an incident sends as many rollbacks as it takes to revert
// the deploy behind it. It panics if delay < 1.
func Attentive(delay sim.Tick) Policy {
	if delay < 1 {
		panic(fmt.Sprintf("bot: Attentive delay %d, want at least 1 tick", delay))
	}
	return &attentive{delay: delay}
}

type reaction struct {
	due    sim.Tick
	retry  bool
	job    sim.JobID
	commit sim.CommitID // the incident's commit, for a rollback reaction
}

type attentive struct {
	delay   sim.Tick
	pending []reaction     // in event order; due ticks never decrease, as the delay is fixed
	live    []sim.CommitID // deploys not yet reverted, oldest first, as the bot believes
}

// Decide learns from this tick's events, then sends the reactions due at the next tick:
// deciding a tick ahead means a rollback count sees every deploy that landed before the
// rollbacks apply, and none after (commands apply before a tick's completions).
func (a *attentive) Decide(now sim.Tick, events []sim.Event) []sim.Command {
	for _, e := range events {
		switch e.Kind {
		case sim.EvJobFailed:
			a.pending = append(a.pending, reaction{due: e.Tick + a.delay, retry: true, job: sim.JobID{Commit: e.Commit, Block: e.Block}})
		case sim.EvIncidentStarted:
			a.pending = append(a.pending, reaction{due: e.Tick + a.delay, commit: e.Commit})
		case sim.EvCommitDeployed:
			a.live = append(a.live, e.Commit)
		case sim.EvRollback:
			a.forget(e.Commit)
		}
	}
	at := now + 1
	n := 0
	for n < len(a.pending) && a.pending[n].due <= at {
		n++
	}
	due := a.pending[:n]
	a.pending = a.pending[n:]
	var out []sim.Command
	for _, r := range due {
		if r.retry {
			out = append(out, sim.Retry(at, r.job))
		}
	}
	for _, r := range due {
		if r.retry {
			continue
		}
		i := a.indexOf(r.commit)
		if i < 0 {
			continue // already reverted, or about to be by an earlier reaction this tick
		}
		for range len(a.live) - i {
			out = append(out, sim.Rollback(at))
		}
		a.live = a.live[:i] // these rollbacks will revert them; later reactions mustn't count them again
	}
	return out
}

func (a *attentive) indexOf(c sim.CommitID) int {
	for i, l := range a.live {
		if l == c {
			return i
		}
	}
	return -1
}

func (a *attentive) forget(c sim.CommitID) {
	if i := a.indexOf(c); i >= 0 {
		a.live = append(a.live[:i], a.live[i+1:]...)
	}
}
