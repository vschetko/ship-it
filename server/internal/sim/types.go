// Package sim is the deterministic simulation core (ADR 0001, spec 0003): the run phase of
// a level as a discrete-event engine on an integer clock. Given a level, a pipeline, a seed
// and a command log, it produces the same events and result, byte for byte, on any machine.
//
// The core only computes: no time, no goroutines, no I/O. All randomness derives from the
// seed through keyed streams (streams.go). Inside this package: integer maths only, no map
// ranging without sorted keys, and a fixed order for everything that happens in one tick.
package sim

// Tick is the simulation's unit of time: 100 ms of real time during live play.
type Tick int64

// EngineVersion is bumped whenever simulation behaviour changes. Golden files record it, and
// `go test -update` refuses to rewrite changed events without a bump (spec 0003 item 34).
const EngineVersion = 1

// TicksPerMinute converts game minutes (level files, the UI) to ticks.
const TicksPerMinute = 10

// BlockKind names a pipeline block.
type BlockKind string

// Block kinds.
const (
	Lint        BlockKind = "lint"
	Unit        BlockKind = "unit"
	Integration BlockKind = "integration"
	Build       BlockKind = "build"
	Security    BlockKind = "security"
	Canary      BlockKind = "canary"
	Prod        BlockKind = "prod"
)

// blockOrder is the fixed order of block kinds: it breaks ties in the runner queue and
// keys the random streams. An array, unexported, so nothing outside can reorder it.
var blockOrder = [...]BlockKind{Lint, Unit, Integration, Build, Security, Canary, Prod}

// BlockOrder returns the block kinds in their fixed order, as a fresh slice.
func BlockOrder() []BlockKind { return append([]BlockKind(nil), blockOrder[:]...) }

// Start is the pipeline's start node (the commit) in edges.
const Start = "start"

// BugType names a kind of bug a commit may carry.
type BugType string

// Bug types.
const (
	Style          BugType = "style"
	Logic          BugType = "logic"
	IntegrationBug BugType = "integration"
	Vulnerability  BugType = "vulnerability"
	ProductionOnly BugType = "production-only"
)

// bugTypes is the fixed order of bug types, used when drawing a commit's bug. An array,
// unexported, so nothing outside can reorder it.
var bugTypes = [...]BugType{Style, Logic, IntegrationBug, Vulnerability, ProductionOnly}

// BugTypes returns the bug types in their fixed order, as a fresh slice.
func BugTypes() []BugType { return append([]BugType(nil), bugTypes[:]...) }

// BlockSpec is a level's numbers for one block.
type BlockSpec struct {
	Minutes int             // duration, game minutes
	Runners int             // runners held while the job runs
	Catch   map[BugType]int // thousandths; a missing type means 0
	Flaky   int             // thousandths
}

// Level is one scenario, public fields and tuning together. The level package loads it.
type Level struct {
	Name                     string
	Brief                    string
	RunMinutes               int
	Runners                  int
	Available                []BlockKind
	Required                 []BlockKind
	Blocks                   map[BlockKind]BlockSpec
	CommitIntervalMin        int // game minutes
	CommitIntervalMax        int
	BugMix                   map[BugType]int // thousandths; the rest of 1000 is clean
	FlakyTimeoutMinutes      int
	IncidentDelayMinutes     map[BugType]int
	DeployPoints             int
	BugPenalty               map[BugType]int
	DowntimePenaltyPerMinute int
	StarThresholds           [3]int
}

// Edge connects two pipeline nodes: Start or a block kind.
type Edge struct{ From, To string }

// Pipeline is the player's graph of blocks, from Start to Prod.
type Pipeline struct {
	Blocks []BlockKind
	Edges  []Edge
}

// CommitID numbers commits from 1, in arrival order.
type CommitID int

// JobID names one block's job for one commit, across its attempts.
type JobID struct {
	Commit CommitID  `json:"commit"`
	Block  BlockKind `json:"block"`
}

// CommandKind names a player action.
type CommandKind string

// Command kinds: the player's only two actions.
const (
	CmdRetry    CommandKind = "retry"
	CmdRollback CommandKind = "rollback"
)

// Command is a player action, applied at its tick.
type Command struct {
	Tick Tick        `json:"tick"`
	Kind CommandKind `json:"kind"`
	Job  JobID       `json:"job,omitzero"`
}

// Retry retries a failed job at tick at.
func Retry(at Tick, job JobID) Command { return Command{Tick: at, Kind: CmdRetry, Job: job} }

// Rollback reverts the latest live deploy at tick at.
func Rollback(at Tick) Command { return Command{Tick: at, Kind: CmdRollback} }

// EventKind names something the simulation emits.
type EventKind string

// Event kinds.
const (
	EvCommitArrived    EventKind = "commit_arrived"
	EvJobQueued        EventKind = "job_queued"
	EvJobStarted       EventKind = "job_started"
	EvJobCompleted     EventKind = "job_completed"
	EvJobFailed        EventKind = "job_failed"
	EvJobCancelled     EventKind = "job_cancelled"
	EvCommitRejected   EventKind = "commit_rejected"
	EvCommitDeployed   EventKind = "commit_deployed"
	EvCommitDropped    EventKind = "commit_dropped"
	EvIncidentStarted  EventKind = "incident_started"
	EvIncidentResolved EventKind = "incident_resolved"
	EvRollback         EventKind = "rollback"
	EvRetry            EventKind = "retry"
	EvCommandRejected  EventKind = "command_rejected"
	EvRunEnded         EventKind = "run_ended"
)

// Event is one thing that happened. Fields not relevant to its kind are zero and omitted
// from JSON; the struct's field order fixes the JSON field order.
type Event struct {
	Seq      uint64    `json:"seq"`
	Tick     Tick      `json:"tick"`
	Kind     EventKind `json:"kind"`
	Commit   CommitID  `json:"commit,omitempty"`
	Block    BlockKind `json:"block,omitempty"`
	Attempt  int       `json:"attempt,omitempty"`
	Bug      BugType   `json:"bug,omitempty"`
	Incident int       `json:"incident,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Result   *Result   `json:"result,omitempty"`
}

// Result is the outcome of a run (spec 0003 item 31).
type Result struct {
	Score           int               `json:"score"`
	Stars           int               `json:"stars"`
	Deploys         int               `json:"deploys"`
	RevertedDeploys int               `json:"reverted_deploys"`
	Rejected        int               `json:"rejected"`
	Dropped         int               `json:"dropped"`
	DowntimeMinutes int               `json:"downtime_minutes"`
	BugsInProd      map[BugType]int   `json:"bugs_in_prod"`
	Caught          map[BlockKind]int `json:"caught"`
	// DORA metrics. A nil pointer means "none": nothing to measure.
	DeployFrequency      int  `json:"deploy_frequency"`
	LeadTimeMinutes      *int `json:"lead_time_minutes"`
	ChangeFailureRate    *int `json:"change_failure_rate"`
	TimeToRestoreMinutes *int `json:"time_to_restore_minutes"`
}
