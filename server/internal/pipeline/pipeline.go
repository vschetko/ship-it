// Package pipeline checks a player's pipeline against the game's rules (spec 0006 items
// 1-8). It is the one validator: the editor asks it through the API, a run can't start
// without it, and the level loader holds the balance pipelines to it.
//
// The engine (internal/sim) refuses only what it can't run; this package refuses more, and
// says why in words a player can act on. Everything it accepts, sim.New accepts too.
package pipeline

import (
	"fmt"
	"slices"
	"strings"

	"github.com/vschetko/ship-it/server/internal/sim"
)

// Code names a rule, as in api/openapi.yaml's PipelineErrorCode.
type Code string

// The rules, in the order their problems are reported.
const (
	MissingBlock   Code = "missing_block"
	NotConnected   Code = "not_connected"
	Cycle          Code = "cycle"
	CanaryNotLast  Code = "canary_not_last"
	TooManyRunners Code = "too_many_runners"
	NotAvailable   Code = "not_available"
	BadConnection  Code = "bad_connection"
	DuplicateBlock Code = "duplicate_block"
)

// Problem is one broken rule and what it points at. Message is for the player; for
// MissingBlock it is just the block's name, which the editor shows after "Still needed:".
type Problem struct {
	Code    Code
	Message string
	Blocks  []sim.BlockKind // in block order
	Edges   []sim.Edge      // in the request's order
}

// The names the player sees (blockNames in web/src/components/RunView.tsx).
var names = map[sim.BlockKind]string{
	sim.Lint:        "Lint",
	sim.Unit:        "Unit tests",
	sim.Integration: "Integration tests",
	sim.Build:       "Build",
	sim.Security:    "Security scan",
	sim.Canary:      "Canary",
	sim.Prod:        "Prod deploy",
}

// name never returns an unrecognised name: messages don't quote the request.
func name(b sim.BlockKind) string {
	if n, ok := names[b]; ok {
		return n
	}
	return "An unknown block"
}

// Validate returns every rule the pipeline breaks on the level, in a fixed order and without
// problems that only follow from another one (item 5). None means the pipeline is valid.
func Validate(lvl sim.Level, p sim.Pipeline) []Problem {
	g := newGraph(p)
	var out []Problem
	add := func(code Code, message string, blocks []sim.BlockKind, edges []sim.Edge) {
		out = append(out, Problem{Code: code, Message: message, Blocks: blocks, Edges: edges})
	}

	for _, b := range sim.BlockOrder() {
		needed := b == sim.Build || b == sim.Prod || slices.Contains(lvl.Required, b)
		if needed && !g.placed(b) {
			add(MissingBlock, name(b), nil, nil)
		}
	}

	cycles := g.cycles()
	inCycle := func(b sim.BlockKind) bool {
		return slices.ContainsFunc(cycles, func(group []sim.BlockKind) bool { return slices.Contains(group, b) })
	}
	cutOff := map[sim.BlockKind]bool{}
	for _, b := range g.blocks {
		if message := g.cutOff(b); message != "" && !inCycle(b) {
			cutOff[b] = true
			add(NotConnected, message, []sim.BlockKind{b}, nil)
		}
	}
	for _, group := range cycles {
		add(Cycle, list(group)+" form a loop: each waits for the others", group, g.inside(group))
	}
	if g.placed(sim.Canary) && !cutOff[sim.Canary] && !inCycle(sim.Canary) {
		if around := g.aroundCanary(); len(around) > 0 {
			add(CanaryNotLast, "Canary must be the only block leading to Prod deploy", []sim.BlockKind{sim.Canary}, around)
		}
	}
	for _, b := range g.blocks {
		if need := lvl.Blocks[b].Runners; slices.Contains(lvl.Available, b) && need > lvl.Runners {
			add(TooManyRunners, fmt.Sprintf("%s: %d runners needed, but this level has %d", name(b), need, lvl.Runners),
				[]sim.BlockKind{b}, nil)
		}
	}
	for _, b := range g.blocks {
		if !slices.Contains(lvl.Available, b) {
			add(NotAvailable, name(b)+" isn't available on this level", []sim.BlockKind{b}, nil)
		}
	}
	for _, e := range g.bad {
		add(BadConnection, g.whyBad(e), nil, []sim.Edge{e})
	}
	for _, b := range g.blocks {
		if g.count[b] > 1 {
			add(DuplicateBlock, name(b)+" can be placed only once", []sim.BlockKind{b}, nil)
		}
	}
	return out
}

// graph is a pipeline with each block and connection counted once, and the connections that
// make no sense set aside so that no other rule sees them.
type graph struct {
	blocks []sim.BlockKind // in block order; unrecognised kinds last, as requested
	count  map[sim.BlockKind]int
	edges  []sim.Edge // in the request's order
	bad    []sim.Edge // in the request's order
	reach  map[string]map[string]bool
}

func newGraph(p sim.Pipeline) *graph {
	g := &graph{count: map[sim.BlockKind]int{}, reach: map[string]map[string]bool{}}
	for _, b := range p.Blocks {
		if g.count[b]++; g.count[b] == 1 {
			g.blocks = append(g.blocks, b)
		}
	}
	slices.SortStableFunc(g.blocks, func(a, b sim.BlockKind) int { return rank(a) - rank(b) })
	seen := map[sim.Edge]bool{}
	for _, e := range p.Edges {
		if seen[e] {
			continue
		}
		seen[e] = true
		if g.whyBad(e) != "" {
			g.bad = append(g.bad, e)
		} else {
			g.edges = append(g.edges, e)
		}
	}
	g.reach[sim.Start] = g.reachable(sim.Start)
	for _, b := range g.blocks {
		g.reach[string(b)] = g.reachable(string(b))
	}
	return g
}

func rank(b sim.BlockKind) int {
	order := sim.BlockOrder()
	if i := slices.Index(order, b); i >= 0 {
		return i
	}
	return len(order)
}

func (g *graph) placed(b sim.BlockKind) bool { return g.count[b] > 0 }

// whyBad says why a connection makes no sense, or "" when it does.
func (g *graph) whyBad(e sim.Edge) string {
	switch {
	case e.To == sim.Start:
		return "Nothing can lead into Commit"
	case e.From == string(sim.Prod):
		return "Nothing can follow Prod deploy"
	case e.From != sim.Start && !g.placed(sim.BlockKind(e.From)), !g.placed(sim.BlockKind(e.To)):
		return "A connection needs a placed block at both ends"
	case e.From == e.To:
		return name(sim.BlockKind(e.From)) + " can't lead to itself"
	}
	return ""
}

// reachable returns the nodes a path of at least one connection leads to.
func (g *graph) reachable(from string) map[string]bool {
	seen := map[string]bool{}
	next := []string{from}
	for len(next) > 0 {
		n := next[0]
		next = next[1:]
		for _, e := range g.edges {
			if e.From == n && !seen[e.To] {
				seen[e.To] = true
				next = append(next, e.To)
			}
		}
	}
	return seen
}

// cutOff says what a block's missing path is, or "" when it has both.
func (g *graph) cutOff(b sim.BlockKind) string {
	if b == sim.Prod && len(g.blocks) == 1 {
		return "" // the missing blocks say it all (D26)
	}
	fromStart := g.reach[sim.Start][string(b)]
	toProd := b == sim.Prod || !g.placed(sim.Prod) || g.reach[string(b)][string(sim.Prod)]
	switch {
	case fromStart && toProd:
		return ""
	case fromStart:
		return name(b) + " can't reach Prod deploy"
	case toProd:
		return name(b) + " has no path from Commit"
	}
	return name(b) + " isn't connected to Commit or Prod deploy"
}

// cycles returns the groups of blocks that can all reach each other, by their first block.
func (g *graph) cycles() [][]sim.BlockKind {
	var out [][]sim.BlockKind
	grouped := map[sim.BlockKind]bool{}
	for _, a := range g.blocks {
		if grouped[a] || !g.reach[string(a)][string(a)] {
			continue
		}
		var group []sim.BlockKind
		for _, b := range g.blocks {
			if g.reach[string(a)][string(b)] && g.reach[string(b)][string(a)] {
				grouped[b] = true
				group = append(group, b)
			}
		}
		out = append(out, group)
	}
	return out
}

// inside returns the connections between a group's blocks.
func (g *graph) inside(group []sim.BlockKind) []sim.Edge {
	var out []sim.Edge
	for _, e := range g.edges {
		if slices.Contains(group, sim.BlockKind(e.From)) && slices.Contains(group, sim.BlockKind(e.To)) {
			out = append(out, e)
		}
	}
	return out
}

// aroundCanary returns the connections into Prod that don't come from Canary.
func (g *graph) aroundCanary() []sim.Edge {
	var out []sim.Edge
	for _, e := range g.edges {
		if e.To == string(sim.Prod) && e.From != string(sim.Canary) {
			out = append(out, e)
		}
	}
	return out
}

// list joins at least two block names: "Lint, Unit tests and Build".
func list(blocks []sim.BlockKind) string {
	parts := make([]string, len(blocks))
	for i, b := range blocks {
		parts[i] = name(b)
	}
	last := len(parts) - 1
	return strings.Join(parts[:last], ", ") + " and " + parts[last]
}
