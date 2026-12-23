package sim

import (
	"errors"
	"fmt"
	"sort"
)

// Game is one run of one level. It is not safe for concurrent use: only the game goroutine
// that owns it calls it (ADR 0001).
type Game struct {
	lvl   Level
	seed  uint64
	end   Tick
	now   Tick
	seq   uint64
	ended bool

	succ      map[string][]BlockKind // node -> successor blocks, in BlockOrder
	preds     map[BlockKind][]string // block -> its input nodes
	commit    stream                 // the commits stream
	due       map[Tick][]scheduled   // the tick-keyed event queue; looked up, never ranged
	queue     []JobID                // the runner queue, sorted by queueKey
	free      int                    // free runners
	nextAt    Tick                   // tick of the next arrival, or -1 when none
	nextID    CommitID               // id of the next commit
	commits   map[CommitID]*commitState
	jobs      map[JobID]*jobState
	deploys   []CommitID // in deploy order
	incidents []*incident
	caught    map[BlockKind]int
	rejected  int
	dropped   int
	blocks    []BlockKind // the pipeline's blocks, in BlockOrder

	downtime int    // ticks with at least one active incident
	dueSeq   uint64 // counts scheduled items
	out      []Event
	result   *Result
}

type commitStatus int

const (
	commitActive commitStatus = iota
	commitRejected
	commitDeployed
	commitDropped
)

type commitState struct {
	id       CommitID
	arrival  Tick
	bug      BugType
	status   commitStatus
	done     map[BlockKind]bool
	deployAt Tick
	reverted bool
	incident *incident
}

type jobStatus int

const (
	jobQueued jobStatus = iota
	jobRunning
	jobFailed
	jobCompleted
	jobCancelled
)

type jobState struct {
	id       JobID
	status   jobStatus
	attempt  int
	readyAt  Tick
	failedAt Tick
}

type incident struct {
	id         int
	commit     CommitID
	bug        BugType
	startAt    Tick
	started    bool
	resolved   bool
	resolvedAt Tick
}

// scheduled is something due at a tick: a job completion, a drop check or an incident
// start. Phase 2 runs completions, then drops, each in scheduling order (kind, sequence id);
// phase 3 runs incident starts.
type scheduled struct {
	seq      uint64 // scheduling order: the sequence id within a kind
	kind     scheduledKind
	job      JobID
	attempt  int
	incident *incident
}

type scheduledKind int

const (
	dueCompletion scheduledKind = iota
	dueDrop
	dueIncident
)

// New checks that the pipeline can run on the level and returns a game at tick -1.
func New(lvl Level, p Pipeline, seed uint64) (*Game, error) {
	if lvl.RunMinutes <= 0 || lvl.RunMinutes > maxRunMinutes {
		return nil, fmt.Errorf("sim: level run length must be 1 to %d minutes", maxRunMinutes)
	}
	if lvl.CommitIntervalMin < 1 || lvl.CommitIntervalMax < lvl.CommitIntervalMin {
		return nil, fmt.Errorf("sim: commit interval [%d, %d] minutes is not a valid range of at least 1", lvl.CommitIntervalMin, lvl.CommitIntervalMax)
	}
	g := &Game{
		lvl:     copyLevel(lvl),
		seed:    seed,
		end:     Tick(lvl.RunMinutes) * TicksPerMinute,
		now:     -1,
		succ:    map[string][]BlockKind{},
		preds:   map[BlockKind][]string{},
		commit:  newStream(seed, keyCommits),
		due:     map[Tick][]scheduled{},
		free:    lvl.Runners,
		nextAt:  0,
		nextID:  1,
		commits: map[CommitID]*commitState{},
		jobs:    map[JobID]*jobState{},
		caught:  map[BlockKind]int{},
	}
	if err := g.buildGraph(p); err != nil {
		return nil, err
	}
	return g, nil
}

func (g *Game) buildGraph(p Pipeline) error {
	available := map[BlockKind]bool{}
	for _, b := range g.lvl.Available {
		available[b] = true
	}
	in := map[string]bool{}
	for _, b := range p.Blocks {
		switch {
		case blockIndex(b) < 0:
			return fmt.Errorf("sim: unknown block %q", b)
		case in[string(b)]:
			return fmt.Errorf("sim: block %q appears twice", b)
		case !available[b]:
			return fmt.Errorf("sim: block %q is not available in level %q", b, g.lvl.Name)
		}
		spec, ok := g.lvl.Blocks[b]
		if !ok {
			return fmt.Errorf("sim: level %q has no numbers for block %q", g.lvl.Name, b)
		}
		if spec.Minutes < 1 {
			return fmt.Errorf("sim: block %q must last at least 1 minute", b)
		}
		if spec.Runners < 1 || spec.Runners > g.lvl.Runners {
			return fmt.Errorf("sim: block %q needs %d runners, the pool has %d", b, spec.Runners, g.lvl.Runners)
		}
		in[string(b)] = true
		g.blocks = append(g.blocks, b)
	}
	sortBlocks(g.blocks)
	if !in[string(Prod)] {
		return errors.New("sim: the pipeline has no prod block")
	}
	edges := map[Edge]bool{}
	for _, e := range p.Edges {
		if edges[e] {
			continue // the same edge twice means the same thing
		}
		edges[e] = true
		if e.From != Start && !in[e.From] {
			return fmt.Errorf("sim: edge from %q, which is not in the pipeline", e.From)
		}
		if !in[e.To] {
			return fmt.Errorf("sim: edge to %q, which is not in the pipeline", e.To)
		}
		if e.From == string(Prod) {
			return errors.New("sim: prod must be the end; it has an outgoing edge")
		}
		g.succ[e.From] = append(g.succ[e.From], BlockKind(e.To))
		g.preds[BlockKind(e.To)] = append(g.preds[BlockKind(e.To)], e.From)
	}
	if len(g.succ[Start]) == 0 {
		return errors.New("sim: nothing follows start")
	}
	sortBlocks(g.succ[Start])
	for _, b := range g.blocks {
		sortBlocks(g.succ[string(b)])
		sort.Strings(g.preds[b])
		if len(g.preds[b]) == 0 {
			return fmt.Errorf("sim: block %q has no input, so it is not on a path from start", b)
		}
	}
	return g.checkPaths()
}

// checkPaths refuses cycles and blocks not on a path from start to prod.
func (g *Game) checkPaths() error {
	// Kahn's algorithm from start: every block must be reached, and reaching all of them
	// means there is no cycle.
	indeg := map[BlockKind]int{}
	for _, b := range g.blocks {
		indeg[b] = len(g.preds[b])
	}
	ready := []string{Start}
	seen := 0
	for len(ready) > 0 {
		n := ready[0]
		ready = ready[1:]
		for _, s := range g.succ[n] {
			indeg[s]--
			if indeg[s] == 0 {
				ready = append(ready, string(s))
				seen++
			}
		}
	}
	if seen != len(g.blocks) {
		return errors.New("sim: the pipeline has a cycle, or a block that start can't reach")
	}
	for _, b := range g.blocks {
		if b != Prod && len(g.succ[string(b)]) == 0 {
			return fmt.Errorf("sim: block %q is not on a path to prod", b)
		}
	}
	return nil
}

// Now is the last processed tick; -1 before the first Advance.
func (g *Game) Now() Tick { return g.now }

// End is the tick at which the run stops.
func (g *Game) End() Tick { return g.end }

// Result returns the result once the run has ended.
func (g *Game) Result() (Result, bool) {
	if g.result == nil {
		return Result{}, false
	}
	return copyResult(*g.result), true
}

// Advance processes every tick up to and including to (at most End) and returns their
// events. It changes nothing and returns an error when to is in the past, a command's tick
// isn't in (Now, to], or the run has already ended.
func (g *Game) Advance(to Tick, cmds []Command) ([]Event, error) {
	if g.ended {
		return nil, errors.New("sim: the run has ended")
	}
	if to < g.now {
		return nil, fmt.Errorf("sim: can't advance to tick %d, already at %d", to, g.now)
	}
	for _, c := range cmds {
		if c.Tick <= g.now || c.Tick > to || c.Tick > g.end {
			return nil, fmt.Errorf("sim: command at tick %d is outside (%d, %d] or after the end (%d)", c.Tick, g.now, to, g.end)
		}
	}
	byTick := append([]Command(nil), cmds...)
	sort.SliceStable(byTick, func(i, j int) bool { return byTick[i].Tick < byTick[j].Tick })
	if to > g.end {
		to = g.end
	}
	g.out = nil
	for t := g.now + 1; t <= to; t++ {
		var now []Command
		for len(byTick) > 0 && byTick[0].Tick == t {
			now = append(now, byTick[0])
			byTick = byTick[1:]
		}
		g.step(t, now)
		if g.ended {
			break
		}
	}
	return g.out, nil
}

func (g *Game) step(t Tick, cmds []Command) {
	g.now = t
	if t == g.end {
		for range cmds {
			g.emit(Event{Tick: t, Kind: EvCommandRejected, Reason: "the run has ended"})
		}
		r := g.computeResult()
		g.result = &r
		g.ended = true
		inEvent := copyResult(r) // the event's maps aren't Result()'s maps
		g.emit(Event{Tick: t, Kind: EvRunEnded, Result: &inEvent})
		return
	}
	// 1. Commands.
	for _, c := range cmds {
		g.apply(t, c)
	}
	// 2. Completions, then drops, each in scheduling order: (kind, sequence id). Items
	// scheduled for this same tick while it runs (a zero delay or timeout) are sorted in too.
	var incidents []*incident
	for done := map[uint64]bool{}; ; {
		d, ok := nextDue(g.due[t], done)
		if !ok {
			break
		}
		done[d.seq] = true
		switch d.kind {
		case dueCompletion:
			g.complete(t, d.job, d.attempt)
		case dueDrop:
			g.dropIfStillFailed(t, d.job, d.attempt)
		case dueIncident:
			incidents = append(incidents, d.incident)
		}
	}
	delete(g.due, t)
	// 3. Incidents.
	for _, in := range incidents {
		if in.resolved {
			continue
		}
		in.started = true
		g.emit(Event{Tick: t, Kind: EvIncidentStarted, Commit: in.commit, Bug: in.bug, Incident: in.id})
	}
	// 4. Arrival.
	if g.nextAt == t {
		g.arrive(t)
	}
	// 5. Dispatch.
	g.dispatch(t)
	// Downtime: this tick counts if an incident is active at its end.
	for _, in := range g.incidents {
		if in.started && !in.resolved {
			g.downtime++
			break
		}
	}
}

func (g *Game) apply(t Tick, c Command) {
	switch c.Kind {
	case CmdRetry:
		j := g.jobs[c.Job]
		if j == nil || j.status != jobFailed || g.commits[c.Job.Commit].status != commitActive {
			g.emit(Event{Tick: t, Kind: EvCommandRejected, Commit: c.Job.Commit, Block: c.Job.Block, Reason: "no failed job to retry"})
			return
		}
		j.attempt++
		j.status = jobQueued
		j.readyAt = t
		g.emit(Event{Tick: t, Kind: EvRetry, Commit: j.id.Commit, Block: j.id.Block, Attempt: j.attempt})
		g.enqueue(t, j)
	case CmdRollback:
		for i := len(g.deploys) - 1; i >= 0; i-- {
			c := g.commits[g.deploys[i]]
			if c.reverted {
				continue
			}
			c.reverted = true
			g.emit(Event{Tick: t, Kind: EvRollback, Commit: c.id})
			if in := c.incident; in != nil && !in.resolved {
				in.resolved = true
				in.resolvedAt = t
				g.emit(Event{Tick: t, Kind: EvIncidentResolved, Commit: c.id, Bug: c.bug, Incident: in.id})
			}
			return
		}
		g.emit(Event{Tick: t, Kind: EvCommandRejected, Reason: "no live deploy to roll back"})
	default:
		g.emit(Event{Tick: t, Kind: EvCommandRejected, Reason: fmt.Sprintf("unknown command %q", c.Kind)})
	}
}

func (g *Game) complete(t Tick, id JobID, attempt int) {
	j := g.jobs[id]
	if j.status != jobRunning || j.attempt != attempt {
		return // cancelled meanwhile
	}
	spec := g.lvl.Blocks[id.Block]
	g.free += spec.Runners
	c := g.commits[id.Commit]
	rolls := newStream(g.seed, jobKey(id.Commit, id.Block, attempt))
	flaky := rolls.roll(spec.Flaky)
	caught := c.bug != "" && rolls.roll(spec.Catch[c.bug])
	if flaky {
		j.status = jobFailed
		j.failedAt = t
		g.emit(Event{Tick: t, Kind: EvJobFailed, Commit: id.Commit, Block: id.Block, Attempt: attempt})
		g.schedule(t+Tick(g.lvl.FlakyTimeoutMinutes)*TicksPerMinute, scheduled{kind: dueDrop, job: id, attempt: attempt})
		return
	}
	j.status = jobCompleted
	g.emit(Event{Tick: t, Kind: EvJobCompleted, Commit: id.Commit, Block: id.Block, Attempt: attempt})
	if caught {
		c.status = commitRejected
		g.emit(Event{Tick: t, Kind: EvCommitRejected, Commit: c.id, Block: id.Block, Bug: c.bug})
		g.caught[id.Block]++
		g.rejected++
		g.cancelRest(t, c)
		return
	}
	c.done[id.Block] = true
	if id.Block == Prod {
		g.deploy(t, c)
		return
	}
	for _, next := range g.succ[string(id.Block)] {
		if g.inputsDone(c, next) {
			g.ready(t, c, next)
		}
	}
}

func (g *Game) deploy(t Tick, c *commitState) {
	c.status = commitDeployed
	c.deployAt = t
	g.deploys = append(g.deploys, c.id)
	g.emit(Event{Tick: t, Kind: EvCommitDeployed, Commit: c.id, Bug: c.bug})
	if c.bug == "" {
		return
	}
	in := &incident{id: len(g.incidents) + 1, commit: c.id, bug: c.bug}
	in.startAt = t + Tick(g.lvl.IncidentDelayMinutes[c.bug])*TicksPerMinute
	c.incident = in
	g.incidents = append(g.incidents, in)
	g.schedule(in.startAt, scheduled{kind: dueIncident, incident: in})
}

func (g *Game) dropIfStillFailed(t Tick, id JobID, attempt int) {
	j := g.jobs[id]
	c := g.commits[id.Commit]
	if j.status != jobFailed || j.attempt != attempt || c.status != commitActive {
		return
	}
	c.status = commitDropped
	g.dropped++
	g.emit(Event{Tick: t, Kind: EvCommitDropped, Commit: c.id, Block: id.Block})
	g.cancelRest(t, c)
}

// cancelRest cancels a commit's running and queued jobs, in BlockOrder, freeing runners.
func (g *Game) cancelRest(t Tick, c *commitState) {
	for _, b := range blockOrder {
		j := g.jobs[JobID{c.id, b}]
		if j == nil || (j.status != jobRunning && j.status != jobQueued) {
			continue
		}
		if j.status == jobRunning {
			g.free += g.lvl.Blocks[b].Runners
		} else {
			g.unqueue(j.id)
		}
		j.status = jobCancelled
		g.emit(Event{Tick: t, Kind: EvJobCancelled, Commit: c.id, Block: b, Attempt: j.attempt})
	}
}

func (g *Game) arrive(t Tick) {
	c := &commitState{id: g.nextID, arrival: t, done: map[BlockKind]bool{}}
	g.nextID++
	x := int(g.commit.intn(1000))
	for _, bt := range bugTypes {
		x -= g.lvl.BugMix[bt]
		if x < 0 {
			c.bug = bt
			break
		}
	}
	span := uint64(g.lvl.CommitIntervalMax-g.lvl.CommitIntervalMin)*TicksPerMinute + 1
	gap := Tick(g.lvl.CommitIntervalMin)*TicksPerMinute + Tick(g.commit.intn(span))
	g.nextAt = t + gap
	g.commits[c.id] = c
	g.emit(Event{Tick: t, Kind: EvCommitArrived, Commit: c.id, Bug: c.bug})
	for _, b := range g.succ[Start] {
		if g.inputsDone(c, b) {
			g.ready(t, c, b)
		}
	}
}

func (g *Game) inputsDone(c *commitState, b BlockKind) bool {
	for _, p := range g.preds[b] {
		if p != Start && !c.done[BlockKind(p)] {
			return false
		}
	}
	return true
}

func (g *Game) ready(t Tick, c *commitState, b BlockKind) {
	j := &jobState{id: JobID{c.id, b}, attempt: 1, readyAt: t}
	g.jobs[j.id] = j
	g.enqueue(t, j)
}

func (g *Game) enqueue(t Tick, j *jobState) {
	j.status = jobQueued
	i := sort.Search(len(g.queue), func(i int) bool { return g.less(j, g.jobs[g.queue[i]]) })
	g.queue = append(g.queue, JobID{})
	copy(g.queue[i+1:], g.queue[i:])
	g.queue[i] = j.id
	g.emit(Event{Tick: t, Kind: EvJobQueued, Commit: j.id.Commit, Block: j.id.Block, Attempt: j.attempt})
}

// less orders the runner queue by (ready tick, commit id, block order).
func (g *Game) less(a, b *jobState) bool {
	if a.readyAt != b.readyAt {
		return a.readyAt < b.readyAt
	}
	if a.id.Commit != b.id.Commit {
		return a.id.Commit < b.id.Commit
	}
	return blockIndex(a.id.Block) < blockIndex(b.id.Block)
}

func (g *Game) unqueue(id JobID) {
	for i, q := range g.queue {
		if q == id {
			g.queue = append(g.queue[:i], g.queue[i+1:]...)
			return
		}
	}
}

// dispatch starts jobs in strict FIFO order while the head fits the free runners.
func (g *Game) dispatch(t Tick) {
	for len(g.queue) > 0 {
		j := g.jobs[g.queue[0]]
		spec := g.lvl.Blocks[j.id.Block]
		if spec.Runners > g.free {
			return
		}
		g.queue = g.queue[1:]
		g.free -= spec.Runners
		j.status = jobRunning
		g.emit(Event{Tick: t, Kind: EvJobStarted, Commit: j.id.Commit, Block: j.id.Block, Attempt: j.attempt})
		g.schedule(t+Tick(spec.Minutes)*TicksPerMinute, scheduled{kind: dueCompletion, job: j.id, attempt: j.attempt})
	}
}

func (g *Game) schedule(at Tick, s scheduled) {
	if at >= g.end {
		return // at or after the end: never happens
	}
	g.dueSeq++
	s.seq = g.dueSeq
	g.due[at] = append(g.due[at], s)
}

// nextDue returns the unprocessed item that comes first by (kind, sequence id).
func nextDue(items []scheduled, done map[uint64]bool) (scheduled, bool) {
	var best scheduled
	found := false
	for _, d := range items {
		if done[d.seq] {
			continue
		}
		if !found || d.kind < best.kind || (d.kind == best.kind && d.seq < best.seq) {
			best, found = d, true
		}
	}
	return best, found
}

func (g *Game) emit(e Event) {
	g.seq++
	e.Seq = g.seq
	g.out = append(g.out, e)
}

func blockIndex(b BlockKind) int {
	for i, k := range blockOrder {
		if k == b {
			return i
		}
	}
	return -1
}

func sortBlocks(bs []BlockKind) {
	sort.Slice(bs, func(i, j int) bool { return blockIndex(bs[i]) < blockIndex(bs[j]) })
}
