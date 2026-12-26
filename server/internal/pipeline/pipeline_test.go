package pipeline_test

// Spec 0006 section A, items 1-7: the validator. Every expected value comes from the spec.
// check compares the blocks and connections inside one Problem as sorted lists; their order
// has its own test (TestBlocksAndConnectionsInsideOneProblemAreOrdered, D30).

import (
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/vschetko/ship-it/server/internal/level"
	"github.com/vschetko/ship-it/server/internal/pipeline"
	"github.com/vschetko/ship-it/server/internal/sim"
)

// The UI's block names (spec 0006 item 7).
const (
	nLint        = "Lint"
	nUnit        = "Unit tests"
	nIntegration = "Integration tests"
	nBuild       = "Build"
	nSecurity    = "Security scan"
	nCanary      = "Canary"
	nProd        = "Prod deploy"
)

type blocks = []sim.BlockKind

func sample(t *testing.T, name string) sim.Level {
	t.Helper()
	f, err := level.Load(filepath.Join("..", "..", "..", "levels", "samples", name+".yaml"))
	if err != nil {
		t.Fatalf("Load(%s): %v", name, err)
	}
	return f.Level
}

func linear(t *testing.T) sim.Level   { t.Helper(); return sample(t, "sample-linear") }
func parallel(t *testing.T) sim.Level { t.Helper(); return sample(t, "sample-parallel") }

// handLevel builds a level for rules the samples can't show. Every block has numbers, each
// 1 minute and 1 runner, whether or not the level offers it.
func handLevel(runners int, available, required blocks, needs map[sim.BlockKind]int) sim.Level {
	specs := map[sim.BlockKind]sim.BlockSpec{}
	for _, b := range sim.BlockOrder() {
		specs[b] = sim.BlockSpec{Minutes: 1, Runners: 1}
	}
	for b, n := range needs {
		specs[b] = sim.BlockSpec{Minutes: 1, Runners: n}
	}
	return sim.Level{
		Name: "hand", Brief: "b", RunMinutes: 10, Runners: runners,
		Available: available, Required: required, Blocks: specs,
		CommitIntervalMin: 1, CommitIntervalMax: 1,
	}
}

func everything(t *testing.T) sim.Level {
	t.Helper()
	return handLevel(3, sim.BlockOrder(), blocks{sim.Build, sim.Prod}, nil)
}

// edges parses "from>to" words.
func edges(words string) []sim.Edge {
	var out []sim.Edge
	for _, w := range strings.Fields(words) {
		from, to, _ := strings.Cut(w, ">")
		out = append(out, sim.Edge{From: from, To: to})
	}
	return out
}

func pipe(kinds, conns string) sim.Pipeline {
	p := sim.Pipeline{Edges: edges(conns)}
	for _, k := range strings.Fields(kinds) {
		p.Blocks = append(p.Blocks, sim.BlockKind(k))
	}
	return p
}

type want struct {
	code   pipeline.Code
	blocks string   // space-separated kinds
	edges  string   // "from>to" words
	names  []string // UI block names the message must use
}

func sortedBlocks(in []sim.BlockKind) []string {
	out := []string{}
	for _, b := range in {
		out = append(out, string(b))
	}
	slices.Sort(out)
	return out
}

func sortedEdges(in []sim.Edge) []string {
	out := []string{}
	for _, e := range in {
		out = append(out, e.From+">"+e.To)
	}
	slices.Sort(out)
	return out
}

func describe(got []pipeline.Problem) string {
	var b strings.Builder
	for _, p := range got {
		fmt.Fprintf(&b, "\n  %s blocks=%v edges=%v %q", p.Code, p.Blocks, sortedEdges(p.Edges), p.Message)
	}
	if len(got) == 0 {
		return " (none)"
	}
	return b.String()
}

// check compares the problems, in order, with want.
func check(t *testing.T, got []pipeline.Problem, wants []want) {
	t.Helper()
	if len(got) != len(wants) {
		t.Fatalf("got %d problems, want %d %v; got:%s", len(got), len(wants), wants, describe(got))
	}
	for i, w := range wants {
		g := got[i]
		if g.Code != w.code {
			t.Errorf("problem %d: code %q, want %q; all:%s", i, g.Code, w.code, describe(got))
			continue
		}
		wantBlocks := strings.Fields(w.blocks)
		slices.Sort(wantBlocks)
		if have := sortedBlocks(g.Blocks); !slices.Equal(have, wantBlocks) {
			t.Errorf("problem %d (%s): blocks %v, want %v", i, g.Code, have, wantBlocks)
		}
		if have, exp := sortedEdges(g.Edges), sortedEdges(edges(w.edges)); !slices.Equal(have, exp) {
			t.Errorf("problem %d (%s): edges %v, want %v", i, g.Code, have, exp)
		}
		if strings.TrimSpace(g.Message) == "" {
			t.Errorf("problem %d (%s): empty message", i, g.Code)
		}
		for _, n := range w.names {
			if !strings.Contains(g.Message, n) {
				t.Errorf("problem %d (%s): message %q doesn't use the block name %q", i, g.Code, g.Message, n)
			}
		}
	}
}

type ruleCase struct {
	name  string
	level func(*testing.T) sim.Level
	p     sim.Pipeline
	want  []want // nil means valid
}

func run(t *testing.T, cases []ruleCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			check(t, pipeline.Validate(c.level(t), c.p), c.want)
		})
	}
}

func missing(kind string) want {
	names := map[string]string{
		"lint": nLint, "unit": nUnit, "integration": nIntegration, "build": nBuild,
		"security": nSecurity, "canary": nCanary, "prod": nProd,
	}
	return want{code: pipeline.MissingBlock, names: []string{names[kind]}}
}

func lone(code pipeline.Code, block, name string) want {
	return want{code: code, blocks: block, names: []string{name}}
}

func bad(edge string) want { return want{code: pipeline.BadConnection, edges: edge} }

// linearBase is valid on sample-linear.
const (
	linearBlocks = "lint unit build prod"
	linearEdges  = "start>lint lint>unit unit>build build>prod"
)

func TestCodesAreTheContractsNames(t *testing.T) { // items 1, 2
	for got, exp := range map[pipeline.Code]string{
		pipeline.MissingBlock: "missing_block", pipeline.NotConnected: "not_connected",
		pipeline.Cycle: "cycle", pipeline.CanaryNotLast: "canary_not_last",
		pipeline.TooManyRunners: "too_many_runners", pipeline.NotAvailable: "not_available",
		pipeline.BadConnection: "bad_connection", pipeline.DuplicateBlock: "duplicate_block",
	} {
		if string(got) != exp {
			t.Errorf("code %q, want %q", got, exp)
		}
	}
}

func TestMissingBlock(t *testing.T) { // items 1, 2, 7
	run(t, []ruleCase{
		{"empty pipeline: Build and Prod deploy", linear, pipe("", ""),
			[]want{missing("build"), missing("prod")}},
		{"one error per required block", parallel, pipe("", ""),
			[]want{missing("build"), missing("security"), missing("prod")}},
		{"a block the level requires", parallel, pipe("build prod", "start>build build>prod"),
			[]want{missing("security")}},
		{"Build and Prod deploy even when the level doesn't list them as required",
			func(*testing.T) sim.Level { return handLevel(2, sim.BlockOrder(), nil, nil) },
			pipe("lint", "start>lint"),
			[]want{missing("build"), missing("prod")}},
		{"every block by its UI name",
			func(*testing.T) sim.Level { return handLevel(2, sim.BlockOrder(), sim.BlockOrder(), nil) },
			pipe("", ""),
			[]want{missing("lint"), missing("unit"), missing("integration"), missing("build"),
				missing("security"), missing("canary"), missing("prod")}},
	})
}

func TestNotConnected(t *testing.T) { // items 2, 7
	nc := func(block, name string) want { return lone(pipeline.NotConnected, block, name) }
	run(t, []ruleCase{
		{"no path from start", linear, pipe("unit build prod", "start>build build>prod unit>prod"),
			[]want{nc("unit", nUnit)}},
		{"no path to Prod", linear, pipe("unit build prod", "start>build build>prod start>unit"),
			[]want{nc("unit", nUnit)}},
		{"neither path is still one error", linear, pipe("unit build prod", "start>build build>prod"),
			[]want{nc("unit", nUnit)}},
		{"one error per block of a hanging chain", linear,
			pipe(linearBlocks, "start>build build>prod lint>unit"),
			[]want{nc("lint", nLint), nc("unit", nUnit)}},
		{"Prod deploy with no path from start", linear, pipe("build prod", "start>build"),
			[]want{nc("build", nBuild), nc("prod", nProd)}},
		{"integration tests can't reach Prod deploy", parallel,
			pipe("integration security build prod", "start>security security>build build>prod start>integration"),
			[]want{nc("integration", nIntegration)}},
	})
}

func TestCycle(t *testing.T) { // item 2
	run(t, []ruleCase{
		{"the group and the connections inside it", linear,
			pipe(linearBlocks, "start>lint lint>unit unit>lint unit>build build>prod"),
			[]want{{code: pipeline.Cycle, blocks: "lint unit", edges: "lint>unit unit>lint"}}},
		{"a loop with a chord is one group", linear,
			pipe(linearBlocks, "start>lint lint>unit unit>build build>lint unit>lint build>prod"),
			[]want{{code: pipeline.Cycle, blocks: "lint unit build", edges: "lint>unit unit>build build>lint unit>lint"}}},
		{"two loops through one block are one group", linear,
			pipe(linearBlocks, "start>lint lint>unit unit>lint unit>build build>unit build>prod"),
			[]want{{code: pipeline.Cycle, blocks: "lint unit build", edges: "lint>unit unit>lint unit>build build>unit"}}},
		{"one error per group", parallel,
			pipe("lint unit integration security build prod",
				"start>lint lint>unit unit>lint unit>integration integration>security security>integration security>build build>prod"),
			[]want{
				{code: pipeline.Cycle, blocks: "lint unit", edges: "lint>unit unit>lint"},
				{code: pipeline.Cycle, blocks: "integration security", edges: "integration>security security>integration"},
			}},
	})
}

func TestCanaryNotLast(t *testing.T) { // item 2
	const kinds = "security build canary prod"
	const chain = "start>security security>build build>canary canary>prod"
	cnl := func(into string) want {
		return want{code: pipeline.CanaryNotLast, blocks: "canary", edges: into, names: []string{nCanary}}
	}
	run(t, []ruleCase{
		{"another block also leads directly to Prod", parallel, pipe(kinds, chain+" build>prod"),
			[]want{cnl("build>prod")}},
		{"start also leads directly to Prod", parallel, pipe(kinds, chain+" start>prod"),
			[]want{cnl("start>prod")}},
		{"one error for every connection into Prod that isn't from Canary", parallel,
			pipe(kinds, chain+" build>prod start>prod security>prod"),
			[]want{cnl("build>prod start>prod security>prod")}},
		{"Canary reaches Prod only through another block", parallel,
			pipe("unit security build canary prod", "start>security security>build build>canary canary>unit unit>prod"),
			[]want{cnl("unit>prod")}},
		{"Canary last, several blocks before it", parallel,
			pipe("unit security build canary prod", "start>security security>build start>unit unit>canary build>canary canary>prod"),
			nil},
	})
}

func TestTooManyRunners(t *testing.T) { // item 2
	withPool := func(pool int) func(*testing.T) sim.Level {
		return func(*testing.T) sim.Level {
			return handLevel(pool, sim.BlockOrder(), blocks{sim.Build, sim.Prod},
				map[sim.BlockKind]int{sim.Integration: 3})
		}
	}
	p := pipe("integration build prod", "start>integration integration>build build>prod")
	run(t, []ruleCase{
		{"more runners than the pool", withPool(2), p,
			[]want{lone(pipeline.TooManyRunners, "integration", nIntegration)}},
		{"as many runners as the pool", withPool(3), p, nil},
	})
}

func TestNotAvailable(t *testing.T) { // item 2
	run(t, []ruleCase{
		{"the level doesn't offer the block", linear,
			pipe("security build prod", "start>security security>build build>prod"),
			[]want{lone(pipeline.NotAvailable, "security", nSecurity)}},
	})
}

func TestBadConnection(t *testing.T) { // item 2
	var cases []ruleCase
	for name, edge := range map[string]string{
		"into start":                "lint>start",
		"from start into start":     "start>start",
		"out of Prod":               "prod>build",
		"Prod to itself":            "prod>prod",
		"a block to itself":         "lint>lint",
		"to a block not placed":     "unit>integration",
		"from a block not placed":   "integration>build",
		"from an unrecognised name": "teleport>build",
		"to an unrecognised name":   "start>teleport",
	} {
		cases = append(cases, ruleCase{name, linear, pipe(linearBlocks, linearEdges+" "+edge), []want{bad(edge)}})
	}
	slices.SortFunc(cases, func(a, b ruleCase) int { return strings.Compare(a.name, b.name) })
	cases = append(cases, ruleCase{"one error per connection", linear,
		pipe(linearBlocks, linearEdges+" lint>start prod>unit"),
		[]want{bad("lint>start"), bad("prod>unit")}})
	run(t, cases)
}

func TestDuplicateBlock(t *testing.T) { // item 2
	dup := func(block, name string) want { return lone(pipeline.DuplicateBlock, block, name) }
	run(t, []ruleCase{
		{"placed twice", linear, pipe("build build prod", "start>build build>prod"),
			[]want{dup("build", nBuild)}},
		{"placed three times is one error", linear, pipe("build prod build build", "start>build build>prod"),
			[]want{dup("build", nBuild)}},
		{"Prod deploy placed twice", linear, pipe("build prod prod", "start>build build>prod"),
			[]want{dup("prod", nProd)}},
		{"a duplicated block is blamed once by the other rules", linear,
			pipe("unit unit build prod", "start>build build>prod"),
			[]want{lone(pipeline.NotConnected, "unit", nUnit), dup("unit", nUnit)}},
	})
}

func TestValidPipelines(t *testing.T) { // items 1, 3, 4
	run(t, []ruleCase{
		{"item 3: tests run beside Build", linear,
			pipe("unit build prod", "start>unit unit>prod start>build build>prod"), nil},
		{"item 3: Build after the tests", linear, pipe(linearBlocks, linearEdges), nil},
		{"item 4: a repeated connection counts once", linear,
			pipe("build prod", "start>build start>build build>prod build>prod"), nil},
		{"item 4: a redundant connection is allowed", linear,
			pipe(linearBlocks, linearEdges+" lint>build start>prod"), nil},
		{"only the required blocks", parallel,
			pipe("security build prod", "start>security security>build build>prod"), nil},
		{"every block, branches and Canary", parallel,
			pipe("lint unit integration build security canary prod",
				"start>lint lint>unit lint>integration lint>security unit>build integration>build security>build build>canary canary>prod"),
			nil},
	})
}

func TestARepeatedBadConnectionCountsOnce(t *testing.T) { // items 2, 4
	run(t, []ruleCase{
		{"to itself, twice", linear, pipe(linearBlocks, linearEdges+" lint>lint lint>lint"),
			[]want{bad("lint>lint")}},
		{"inside a cycle, listed once", linear,
			pipe(linearBlocks, "start>lint lint>unit unit>lint lint>unit unit>build build>prod"),
			[]want{{code: pipeline.Cycle, blocks: "lint unit", edges: "lint>unit unit>lint"}}},
	})
}

func TestNoKnockOnFromBadConnections(t *testing.T) { // item 5
	run(t, []ruleCase{
		{"no path runs through a block that isn't placed", linear,
			pipe("build prod", "start>unit unit>build build>prod"),
			[]want{lone(pipeline.NotConnected, "build", nBuild), lone(pipeline.NotConnected, "prod", nProd),
				bad("start>unit"), bad("unit>build")}},
		{"no cycle through start", linear, pipe(linearBlocks, linearEdges+" lint>start"),
			[]want{bad("lint>start")}},
		{"no cycle out of Prod", linear, pipe(linearBlocks, linearEdges+" prod>lint"),
			[]want{bad("prod>lint")}},
		{"no cycle through a block that isn't placed", linear,
			pipe("lint build prod", "start>lint lint>build build>prod lint>unit unit>lint"),
			[]want{bad("lint>unit"), bad("unit>lint")}},
		{"a connection to itself is no cycle", linear, pipe(linearBlocks, linearEdges+" unit>unit"),
			[]want{bad("unit>unit")}},
		{"a connection from a block not placed into Prod doesn't break the Canary rule", parallel,
			pipe("security build canary prod", "start>security security>build build>canary canary>prod unit>prod"),
			[]want{bad("unit>prod")}},
	})
}

func TestNoKnockOnAroundACycle(t *testing.T) { // item 5
	run(t, []ruleCase{
		{"a block in a cycle gets no not_connected", linear,
			pipe(linearBlocks, "start>build build>prod lint>unit unit>lint"),
			[]want{{code: pipeline.Cycle, blocks: "lint unit", edges: "lint>unit unit>lint"}}},
		{"paths pass through a cycle", linear,
			pipe(linearBlocks, "start>lint lint>unit unit>lint unit>build build>prod"),
			[]want{{code: pipeline.Cycle, blocks: "lint unit", edges: "lint>unit unit>lint"}}},
		{"blocks before a cycle reach Prod through it", parallel,
			pipe("lint unit integration security build prod",
				"start>security security>lint lint>unit unit>integration integration>unit integration>build build>prod"),
			[]want{{code: pipeline.Cycle, blocks: "unit integration", edges: "unit>integration integration>unit"}}},
	})
}

func TestABlockStartCantReachIsReportedBehindACycle(t *testing.T) { // item 5, D29
	run(t, []ruleCase{
		{"the cycle's blocks get only cycle, the blocks after it not_connected", linear,
			pipe(linearBlocks, "lint>unit unit>lint unit>build build>prod"),
			[]want{
				lone(pipeline.NotConnected, "build", nBuild), lone(pipeline.NotConnected, "prod", nProd),
				{code: pipeline.Cycle, blocks: "lint unit", edges: "lint>unit unit>lint"},
			}},
	})
}

func TestBlocksAndConnectionsInsideOneProblemAreOrdered(t *testing.T) { // item 6, D30
	got := pipeline.Validate(linear(t),
		pipe("prod build unit lint", "build>lint unit>build start>lint lint>unit build>prod"))
	if len(got) != 1 || got[0].Code != pipeline.Cycle {
		t.Fatalf("want one cycle, got:%s", describe(got))
	}
	if want := (blocks{sim.Lint, sim.Unit, sim.Build}); !slices.Equal(got[0].Blocks, want) {
		t.Errorf("blocks %v, want block order %v", got[0].Blocks, want)
	}
	if want := edges("build>lint unit>build lint>unit"); !slices.Equal(got[0].Edges, want) {
		t.Errorf("edges %v, want request order %v", got[0].Edges, want)
	}
}

func TestNoKnockOnWithoutProd(t *testing.T) { // item 5
	run(t, []ruleCase{
		{"no block is reported for having no path to Prod", linear,
			pipe("lint build", "start>lint lint>build"),
			[]want{missing("prod")}},
		{"a block with no path from start is still reported", linear,
			pipe("unit build", "start>build"),
			[]want{missing("prod"), lone(pipeline.NotConnected, "unit", nUnit)}},
	})
}

func TestNoKnockOnForALoneProd(t *testing.T) { // item 5, D26
	run(t, []ruleCase{
		{"the starting canvas on sample-linear", linear, pipe("prod", ""),
			[]want{missing("build")}},
		{"the starting canvas on sample-parallel", parallel, pipe("prod", ""),
			[]want{missing("build"), missing("security")}},
	})
}

func TestNoKnockOnForCanary(t *testing.T) { // item 5
	nc := lone(pipeline.NotConnected, "canary", nCanary)
	run(t, []ruleCase{
		{"a Canary that isn't connected", parallel,
			pipe("security build canary prod", "start>security security>build build>prod"),
			[]want{nc}},
		{"a Canary with no path to Prod", parallel,
			pipe("security build canary prod", "start>security security>build build>prod build>canary"),
			[]want{nc}},
		{"a Canary with no path from start", parallel,
			pipe("security build canary prod", "start>security security>build build>prod canary>prod"),
			[]want{nc}},
		{"a Canary in a cycle", parallel,
			pipe("unit security build canary prod",
				"start>security security>build build>prod build>canary canary>unit unit>canary unit>prod"),
			[]want{{code: pipeline.Cycle, blocks: "unit canary", edges: "canary>unit unit>canary"}}},
	})
}

func TestNoTooManyRunnersForABlockNotAvailable(t *testing.T) { // item 5
	lvl := func(*testing.T) sim.Level {
		return handLevel(2, blocks{sim.Build, sim.Prod}, blocks{sim.Build, sim.Prod},
			map[sim.BlockKind]int{sim.Integration: 5})
	}
	run(t, []ruleCase{
		{"only not_available", lvl,
			pipe("integration build prod", "start>integration integration>build build>prod"),
			[]want{lone(pipeline.NotAvailable, "integration", nIntegration)}},
	})
}

func TestProblemsComeInTheTablesOrder(t *testing.T) { // items 1, 2, 6: all eight codes at once
	lvl := handLevel(2,
		blocks{sim.Lint, sim.Unit, sim.Integration, sim.Build, sim.Canary, sim.Prod},
		blocks{sim.Lint, sim.Build, sim.Prod},
		map[sim.BlockKind]int{sim.Integration: 3})
	// The request lists things in an order unlike the expected one.
	p := pipe("security security prod canary integration unit build",
		"build>build build>prod canary>prod build>canary integration>canary start>integration unit>build build>unit start>build")
	check(t, pipeline.Validate(lvl, p), []want{
		missing("lint"),
		lone(pipeline.NotConnected, "security", nSecurity),
		{code: pipeline.Cycle, blocks: "unit build", edges: "unit>build build>unit"},
		{code: pipeline.CanaryNotLast, blocks: "canary", edges: "build>prod", names: []string{nCanary}},
		lone(pipeline.TooManyRunners, "integration", nIntegration),
		lone(pipeline.NotAvailable, "security", nSecurity),
		bad("build>build"),
		lone(pipeline.DuplicateBlock, "security", nSecurity),
	})
}

func TestProblemsOfOneCodeComeInBlockOrder(t *testing.T) { // item 6
	small := func(*testing.T) sim.Level {
		return handLevel(1, sim.BlockOrder(), blocks{sim.Build, sim.Prod},
			map[sim.BlockKind]int{sim.Lint: 2, sim.Integration: 2, sim.Security: 2})
	}
	none := func(*testing.T) sim.Level {
		return handLevel(2, blocks{sim.Build, sim.Prod}, blocks{sim.Build, sim.Prod}, nil)
	}
	const fan = "start>security security>build start>integration integration>build start>lint lint>build build>prod"
	run(t, []ruleCase{
		{"not_connected", everything, pipe("security integration lint build prod", "start>build build>prod"),
			[]want{lone(pipeline.NotConnected, "lint", nLint), lone(pipeline.NotConnected, "integration", nIntegration),
				lone(pipeline.NotConnected, "security", nSecurity)}},
		{"too_many_runners", small, pipe("security integration lint build prod", fan),
			[]want{lone(pipeline.TooManyRunners, "lint", nLint), lone(pipeline.TooManyRunners, "integration", nIntegration),
				lone(pipeline.TooManyRunners, "security", nSecurity)}},
		{"not_available", none, pipe("security integration lint build prod", fan),
			[]want{lone(pipeline.NotAvailable, "lint", nLint), lone(pipeline.NotAvailable, "integration", nIntegration),
				lone(pipeline.NotAvailable, "security", nSecurity)}},
		{"duplicate_block", everything, pipe("security security lint lint build prod", fan),
			[]want{
				// integration is connected but not placed here
				bad("start>integration"), bad("integration>build"),
				lone(pipeline.DuplicateBlock, "lint", nLint), lone(pipeline.DuplicateBlock, "security", nSecurity)}},
		{"cycle: by the group's blocks, not the request", everything,
			pipe("security integration unit lint build prod",
				"start>security security>integration integration>security integration>unit unit>lint lint>unit lint>build build>prod"),
			[]want{
				{code: pipeline.Cycle, blocks: "lint unit", edges: "lint>unit unit>lint"},
				{code: pipeline.Cycle, blocks: "integration security", edges: "integration>security security>integration"},
			}},
	})
}

func TestBadConnectionsComeInTheRequestsOrder(t *testing.T) { // item 6
	run(t, []ruleCase{
		{"by place in the request", linear,
			pipe(linearBlocks, "prod>lint build>build "+linearEdges+" unit>unit lint>start"),
			[]want{bad("prod>lint"), bad("build>build"), bad("unit>unit"), bad("lint>start")}},
		{"the other way round", linear,
			pipe(linearBlocks, "lint>start unit>unit "+linearEdges+" build>build prod>lint"),
			[]want{bad("lint>start"), bad("unit>unit"), bad("build>build"), bad("prod>lint")}},
	})
}

func TestTheSameRequestGivesTheSameProblems(t *testing.T) { // item 6
	lvl := everything(t)
	p := pipe("security integration unit lint canary prod prod",
		"lint>unit unit>lint integration>security security>integration start>prod start>lint lint>canary canary>prod lint>start x>y")
	first := pipeline.Validate(lvl, p)
	if len(first) == 0 {
		t.Fatal("Validate found no problem in a pipeline without Build")
	}
	for i := range 100 {
		if again := pipeline.Validate(lvl, p); !reflect.DeepEqual(again, first) {
			t.Fatalf("call %d differs:%s\nfirst:%s", i, describe(again), describe(first))
		}
	}
}

func TestMessagesNeverQuoteUnrecognisedNames(t *testing.T) { // item 7
	cases := map[string]sim.Pipeline{
		"in connections":    pipe(linearBlocks, linearEdges+" zz-teleport>build start>zz-warp zz-a>zz-b"),
		"as a placed block": pipe(linearBlocks+" zz-teleport", linearEdges+" start>zz-teleport zz-teleport>prod"),
		"placed twice":      pipe(linearBlocks+" zz-teleport zz-teleport", linearEdges),
		"unconnected":       pipe(linearBlocks+" zz-teleport", linearEdges),
	}
	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			got := pipeline.Validate(linear(t), p)
			if len(got) == 0 {
				t.Fatal("Validate accepted a pipeline with an unrecognised name")
			}
			for _, pr := range got {
				if strings.TrimSpace(pr.Message) == "" {
					t.Errorf("%s: empty message", pr.Code)
				}
				if strings.Contains(strings.ToLower(pr.Message), "zz-") {
					t.Errorf("%s: message %q quotes a name from the request", pr.Code, pr.Message)
				}
			}
		})
	}
}

func TestMessagesNeverMentionHiddenTuning(t *testing.T) { // item 7
	got := pipeline.Validate(parallel(t), pipe("unit unit integration canary", "start>unit unit>unit integration>canary canary>integration"))
	if len(got) == 0 {
		t.Fatal("Validate accepted a pipeline without Build")
	}
	for _, p := range got {
		m := strings.ToLower(p.Message)
		for _, word := range []string{"flaky", "catch rate", "bug mix", "penalty", "star threshold", "balance"} {
			if strings.Contains(m, word) {
				t.Errorf("%s: message %q mentions hidden tuning (%q)", p.Code, p.Message, word)
			}
		}
	}
}
