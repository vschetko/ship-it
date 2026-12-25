package game

import (
	"fmt"

	"github.com/vschetko/ship-it/server/internal/protocol"
	"github.com/vschetko/ship-it/server/internal/sim"
)

// wireKinds lists every engine event kind the wire carries. A new engine kind must be added
// here; a test reads the engine's constants and fails for any kind missing (spec 0005 item 17).
var wireKinds = map[sim.EventKind]bool{
	sim.EvCommitArrived: true, sim.EvJobQueued: true, sim.EvJobStarted: true,
	sim.EvJobCompleted: true, sim.EvJobFailed: true, sim.EvJobCancelled: true,
	sim.EvCommitRejected: true, sim.EvCommitDeployed: true, sim.EvCommitDropped: true,
	sim.EvIncidentStarted: true, sim.EvIncidentResolved: true, sim.EvRollback: true,
	sim.EvRetry: true, sim.EvCommandRejected: true, sim.EvRunEnded: true,
}

// revealsBug lists the events on which the game shows a commit's bug type: a block caught
// it, or it reached prod. Everywhere else the bug stays hidden from the wire (D50), so the
// browser's network tab can't tell a buggy commit before the game does.
var revealsBug = map[sim.EventKind]bool{
	sim.EvCommitRejected: true, sim.EvIncidentStarted: true, sim.EvIncidentResolved: true,
}

// WireEvent maps an engine event to the wire. The engine's seq and tick are dropped: the
// envelope carries the tick, and the wire's order is the engine's order.
func WireEvent(e sim.Event) (protocol.Event, error) {
	if !wireKinds[e.Kind] {
		return protocol.Event{}, fmt.Errorf("game: engine event kind %q has no wire mapping", e.Kind)
	}
	w := protocol.Event{
		Kind: string(e.Kind), Commit: int(e.Commit), Block: string(e.Block), Attempt: e.Attempt,
		Incident: e.Incident, Reason: e.Reason,
	}
	if revealsBug[e.Kind] {
		w.Bug = string(e.Bug)
	}
	if e.Result != nil {
		r := WireResult(*e.Result)
		w.Result = &r
	}
	return w, nil
}

// WireResult maps an engine result to the wire.
func WireResult(r sim.Result) protocol.Result {
	w := protocol.Result{
		Score: r.Score, Stars: r.Stars, Deploys: r.Deploys, RevertedDeploys: r.RevertedDeploys,
		Rejected: r.Rejected, Dropped: r.Dropped, DowntimeMinutes: r.DowntimeMinutes,
		BugsInProd: map[string]int{}, Caught: map[string]int{}, DeployFrequency: r.DeployFrequency,
		LeadTimeMinutes: copyInt(r.LeadTimeMinutes), ChangeFailureRate: copyInt(r.ChangeFailureRate),
		TimeToRestoreMinutes: copyInt(r.TimeToRestoreMinutes),
	}
	for k, v := range r.BugsInProd {
		w.BugsInProd[string(k)] = v
	}
	for k, v := range r.Caught {
		w.Caught[string(k)] = v
	}
	return w
}

func copyInt(p *int) *int {
	if p == nil {
		return nil
	}
	n := *p
	return &n
}

func wirePipeline(p sim.Pipeline) protocol.Pipeline {
	w := protocol.Pipeline{Blocks: make([]string, 0, len(p.Blocks)), Edges: make([][2]string, 0, len(p.Edges))}
	for _, b := range p.Blocks {
		w.Blocks = append(w.Blocks, string(b))
	}
	for _, e := range p.Edges {
		w.Edges = append(w.Edges, [2]string{e.From, e.To})
	}
	return w
}
