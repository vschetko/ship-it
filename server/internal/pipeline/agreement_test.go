package pipeline_test

// Spec 0006 item 8 (D5): sim.New accepts every pipeline the validator accepts.

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/vschetko/ship-it/server/internal/pipeline"
	"github.com/vschetko/ship-it/server/internal/sim"
)

const (
	generated = 4000
	// Fewer accepted pipelines than this and the test means nothing.
	minValid    = generated / 4
	minDistinct = 30
)

// cleanPipeline draws a graph that breaks no rule of item 2, as long as it holds every
// required block and Build (complete): blocks in a random order, each fed by start or an
// earlier block, every dead end led to Canary if placed (which alone leads to Prod), else to
// Prod.
func cleanPipeline(r *rand.Rand, lvl sim.Level) (p sim.Pipeline, complete bool) {
	complete = true
	var order []sim.BlockKind
	canary := false
	for _, b := range lvl.Available {
		if b == sim.Prod {
			continue
		}
		needed := b == sim.Build || slices.Contains(lvl.Required, b)
		include := r.IntN(2) == 0
		if needed {
			include = r.IntN(20) != 0
			complete = complete && include
		}
		switch {
		case !include:
		case b == sim.Canary:
			canary = true
		default:
			order = append(order, b)
		}
	}
	r.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	last := sim.Prod
	if canary {
		order = append(order, sim.Canary)
		last = sim.Canary
	}
	fed := map[string]bool{}
	connect := func(from string, to sim.BlockKind) {
		p.Edges = append(p.Edges, sim.Edge{From: from, To: string(to)})
		fed[from] = true
	}
	nodes := []string{sim.Start}
	for _, b := range order {
		connect(nodes[r.IntN(len(nodes))], b)
		for _, n := range nodes {
			if r.IntN(5) == 0 {
				connect(n, b) // sometimes redundant, sometimes repeated: both allowed (item 4)
			}
		}
		nodes = append(nodes, string(b))
	}
	for _, b := range order {
		if !fed[string(b)] && b != last {
			connect(string(b), last)
		}
	}
	if canary {
		connect(string(sim.Canary), sim.Prod)
	} else if len(order) == 0 {
		connect(sim.Start, sim.Prod)
	}
	p.Blocks = append(order, sim.Prod)
	r.Shuffle(len(p.Blocks), func(i, j int) { p.Blocks[i], p.Blocks[j] = p.Blocks[j], p.Blocks[i] })
	r.Shuffle(len(p.Edges), func(i, j int) { p.Edges[i], p.Edges[j] = p.Edges[j], p.Edges[i] })
	return p, complete
}

// mutate damages p, or sometimes leaves it valid.
func mutate(r *rand.Rand, p *sim.Pipeline) {
	kinds := sim.BlockOrder()
	nodes := []string{sim.Start, "teleport"}
	for _, k := range kinds {
		nodes = append(nodes, string(k))
	}
	// Prefer nodes that are placed, so that most damage is to the graph's shape.
	node := func() string {
		if r.IntN(4) != 0 && len(p.Blocks) > 0 {
			return string(p.Blocks[r.IntN(len(p.Blocks))])
		}
		return nodes[r.IntN(len(nodes))]
	}
	for range 1 + r.IntN(2) {
		switch r.IntN(6) {
		case 0:
			p.Edges = append(p.Edges, sim.Edge{From: node(), To: node()})
		case 1:
			if len(p.Edges) > 0 {
				i := r.IntN(len(p.Edges))
				p.Edges = slices.Delete(p.Edges, i, i+1)
			}
		case 2:
			if len(p.Edges) > 0 {
				i := r.IntN(len(p.Edges))
				p.Edges[i].From, p.Edges[i].To = p.Edges[i].To, p.Edges[i].From
			}
		case 3:
			p.Blocks = append(p.Blocks, kinds[r.IntN(len(kinds))])
		case 4:
			if len(p.Blocks) > 0 {
				i := r.IntN(len(p.Blocks))
				p.Blocks = slices.Delete(p.Blocks, i, i+1)
			}
		case 5:
			if len(p.Edges) > 0 {
				p.Edges = append(p.Edges, p.Edges[r.IntN(len(p.Edges))])
			}
		}
	}
}

func TestSimNewAcceptsEveryPipelineTheValidatorAccepts(t *testing.T) { // item 8
	for _, name := range []string{"sample-linear", "sample-parallel"} {
		t.Run(name, func(t *testing.T) {
			lvl := sample(t, name)
			r := rand.New(rand.NewPCG(6, 8))
			valid := 0
			distinct := map[string]bool{}
			for i := range generated {
				p, complete := cleanPipeline(r, lvl)
				clean := complete && r.IntN(2) == 0
				if !clean {
					mutate(r, &p)
				}
				problems := pipeline.Validate(lvl, p)
				if clean && len(problems) != 0 {
					t.Fatalf("pipeline %d breaks no rule but was refused: %+v:%s", i, p, describe(problems))
				}
				if len(problems) != 0 {
					continue
				}
				valid++
				distinct[fmt.Sprint(sortedBlocks(p.Blocks), slices.Compact(sortedEdges(p.Edges)))] = true
				if _, err := sim.New(lvl, p, 1); err != nil {
					t.Fatalf("pipeline %d: the validator accepts %+v but sim.New refuses it: %v", i, p, err)
				}
			}
			if valid < minValid || len(distinct) < minDistinct {
				t.Errorf("%d of %d valid (%d distinct), want at least %d (%d distinct)",
					valid, generated, len(distinct), minValid, minDistinct)
			}
		})
	}
}
