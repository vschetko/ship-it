package protocol

// The run messages (spec 0005, section D). Draft contract, reviewed by the owner with the
// spec: the WebSocket at /ws?run=<id>&after=<seq> carries a run_started message, then one
// tick message per tick; the client sends commands.
//
// These are wire types, kept apart from the engine's (D16): internal/game maps sim.Event
// to Event, and a test requires a mapping for every engine event kind.

// Server and client message types.
const (
	TypeRunStarted MessageType = "run_started" // first message of every run, seq 1
	TypeTick       MessageType = "tick"        // one per tick, events possibly empty
	TypeCommand    MessageType = "command"     // client → server
)

// Close codes the server uses on the run socket, besides 1000 (run over, after its last
// tick), 1001 (server updated) and 1008 (policy violation: bad message, too big, too many
// commands).
const (
	CloseTooSlow  = 4001 // the send buffer overflowed: resume from the last seq
	CloseReplaced = 4002 // another connection attached to the same run
	CloseGone     = 4410 // unknown, abandoned or freed run, another session's, or after too far (D30)
)

// CloseReasonServerUpdated is the reason of the server's 1001 close at shutdown. A run doesn't
// survive a deploy, so the client shows "Server updated — this run won't count" instead of
// reconnecting (ADR 0002, spec 0005 D52). Another 1001, e.g. from a proxy, still reconnects.
const CloseReasonServerUpdated = "server updated"

// CloseReasonGonePrefix starts the reason of every 4410 close; the server's instance id
// follows it. A run doesn't outlive its server process, and kamal-proxy cuts WebSockets
// without a close frame when a deploy drains the old container, so the 1001 above never
// arrives then. A client whose run_started named another instance shows "Server updated"
// instead of "This run is gone" (ADR 0002, spec 0005 D53). The reason is the same for every
// run id, so it still says nothing about which ids exist (D30).
const CloseReasonGonePrefix = "run gone; instance="

// RunStartedPayload describes the run. It carries public fields only.
type RunStartedPayload struct {
	RunID    string   `json:"runId"`
	Level    string   `json:"level"`
	Pipeline Pipeline `json:"pipeline"`
	EndTick  int64    `json:"endTick"`
	// TicksPerMinute converts ticks to the 09:00–10:00 game clock.
	TicksPerMinute int64 `json:"ticksPerMinute"`
	// Instance names the server process that holds the run (D53).
	Instance string `json:"instance"`
}

// Pipeline is the run's pipeline, as the client sent it.
type Pipeline struct {
	Blocks []string    `json:"blocks"`
	Edges  [][2]string `json:"edges"`
}

// TickPayload holds the engine events of one tick, in their order, and the score so far
// (spec 0005 D29): the client can't compute it, because it depends on hidden tuning.
type TickPayload struct {
	Events []Event `json:"events"`
	Score  int     `json:"score"`
}

// Event is the wire form of an engine event. Optional fields are omitted when empty.
type Event struct {
	Kind     string  `json:"kind"`
	Commit   int     `json:"commit,omitempty"`
	Block    string  `json:"block,omitempty"`
	Attempt  int     `json:"attempt,omitempty"`
	Bug      string  `json:"bug,omitempty"`
	Incident int     `json:"incident,omitempty"`
	Reason   string  `json:"reason,omitempty"`
	Result   *Result `json:"result,omitempty"` // on run_ended
}

// Result is the outcome of a run. DORA metrics are null when there was nothing to measure.
type Result struct {
	Score                int            `json:"score"`
	Stars                int            `json:"stars"`
	Deploys              int            `json:"deploys"`
	RevertedDeploys      int            `json:"revertedDeploys"`
	Rejected             int            `json:"rejected"`
	Dropped              int            `json:"dropped"`
	DowntimeMinutes      int            `json:"downtimeMinutes"`
	BugsInProd           map[string]int `json:"bugsInProd"`
	Caught               map[string]int `json:"caught"`
	DeployFrequency      int            `json:"deployFrequency"`
	LeadTimeMinutes      *int           `json:"leadTimeMinutes"`
	ChangeFailureRate    *int           `json:"changeFailureRate"`
	TimeToRestoreMinutes *int           `json:"timeToRestoreMinutes"`
}

// CommandPayload is a player action. The server stamps the tick it applies at (the next
// one); the result arrives as engine events (retry, rollback or command_rejected).
type CommandPayload struct {
	Kind string `json:"kind"`          // "retry" or "rollback"
	Job  *JobID `json:"job,omitempty"` // for retry
}

// JobID names a job: one block of one commit.
type JobID struct {
	Commit int    `json:"commit"`
	Block  string `json:"block"`
}

// ClientMessage is what the client sends. It has no seq or tick: the server stamps both.
type ClientMessage struct {
	Type    MessageType    `json:"type"`
	Payload CommandPayload `json:"payload"`
}
