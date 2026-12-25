# ADR 0001 — Deterministic, single-threaded simulation core inside a concurrent server

- **Status:** Accepted
- **Date:** 2026-12-12
- **Deciders:** project owner (decided in a grilling session; written up with Claude Code)
- **Related docs:** [ship-it-game.md](../ship-it-game.md), [tech-stack.md](../tech-stack.md),
  [decisions-log.md](../decisions-log.md) (Q16, Q42)
- **Updated:** 2026-12-12, after the consistency review: the worker pool's role (Q42),
  integer-only maths, how randomness is used, `engine_version` discipline
- **Amended:** 2026-12-23 by spec 0003 (D3): keyed random streams, see "Amendment" below
- **Amended:** 2026-12-25 by spec 0004 (D21, D24, D36): golden files and level retunes, see "Amendment 2" below
- **Amended:** 2026-12-25 by spec 0005 (D5, D18): where the socket lives and how backpressure works, see "Amendment 3" below

## Context

Ship It! runs a server-authoritative simulation. In the run phase, simulated commits flow
through the pipeline the player built. Jobs take time, use runners, catch or miss bugs, and
cause incidents. The player sends two kinds of command: *retry a flaky job* and *roll back
an incident*.

The original design docs made two promises that conflict:

1. **Determinism:** "Seeded, deterministic simulation: same seed → same game. Enables
   replays and reproducible tests."
2. **Concurrency in the simulation itself:** "Worker pool with backpressure: a real goroutine
   pool, resized live when the player scales runners" and "`context` cancellation:
   cancelling a job really stops downstream goroutines."

Promise 2 breaks promise 1. The Go scheduler does not guarantee any ordering between
goroutines. If simulated jobs run as goroutines on wall-clock timers:

- two jobs that finish "at the same time" can finish in either order, and the order changes
  between runs;
- a player command (such as rollback) can land before or after a deploy event, depending on
  scheduling, network timing and timer jitter;
- the event log for a given seed and command list is therefore **not reproducible**.

Several decisions already taken depend on determinism:

| Decision | What it needs from the simulation |
|---|---|
| Golden-file tests | Same seed + commands → the same event log, byte for byte |
| Q42: every finished run is re-simulated as a determinism check in production | Re-simulation must reproduce the live score exactly |
| Q14: the landing page plays back a recorded bot run | A reproducible run that can be regenerated whenever the engine changes |
| Q21: pause on disconnect, resume within 30 s | The simulation clock must be stoppable without races |

The project also has constraints of its own:

- **It is built AI-first.** Agents write most of the code. Agents work well when a failure
  can be reproduced: a seed plus a command log becomes a failing test, the fix makes it pass,
  and the test proves the fix. Agents work badly with flaky, timing-dependent tests; they
  tend to "fix" them with sleeps, retries and looser assertions, which produces code the
  owner can't defend.
- **The owner must be able to defend every line in an interview** (the CV claim). Reviewers
  will notice the conflict between the two promises.
- **The timebox is 2 weeks, solo.** Concurrency bugs inside game logic are the most
  expensive kind of bug to chase.

## Decision drivers

1. Determinism, for tests, replays, re-runs and pause/resume.
2. Bugs that agents can reproduce and debug.
3. Concurrency that is honest and defensible: each goroutine has a real reason to exist.
4. Fits a 2-week timebox.
5. Still shows Go concurrency skills, which are part of the backend-role pitch.

## Options considered

### A. Fully concurrent simulation

Each job is a goroutine taken from a real worker pool. Durations use `time.Timer` and
`time.Sleep`. Cancellation uses `context`.

- ✅ Matches the original CV bullets literally; concurrency sits at the centre of the game.
- ❌ Not deterministic: no golden tests, no seed replays, no server re-run.
- ❌ Tests depend on timing: slow (a 60 s round takes 60 s, or needs a fake clock threaded
  everywhere) and flaky.
- ❌ Pausing means coordinating every goroutine and timer.
- ❌ Concurrency for show: a handful of jobs per game gets nothing from parallelism.
  "Why are these goroutines?" has no good answer.

### B. Deterministic single-threaded core, concurrent server around it (chosen)

The simulation (`internal/sim`) is an engine that jumps from one scheduled event to the
next on a **virtual clock**. It runs single-threaded. Runners are logical capacity slots,
not goroutines. It is a pure-ish state machine:

```
Step(state, commands up to tick T) → (new state, events)
```

All randomness comes from one seed owned by the game (amended: through keyed streams, see
"Amendment" below).

Concurrency lives in the server around the core (`internal/game`, `internal/ws`, and so on;
amended: the socket is in `internal/httpapi`, see "Amendment 3" below):

| Concern | Concurrency mechanism |
|---|---|
| One running game | **One goroutine per game**. It owns the sim state and receives commands on a channel. Shares no memory. |
| WebSocket connection | Separate **reader and writer goroutines**. The writer has a bounded send buffer; a slow client gets dropped messages and a resync, or is disconnected (**backpressure**). |
| Lifecycle | A **`context` tree**: server → game → connection. Disconnect, end of round or shutdown cancels the right subtree. |
| Pacing | A wall-clock ticker in the game goroutine advances the virtual clock in real time during live play. Tests skip the ticker and run at full speed. |
| Determinism check in production (Q42) | A **bounded worker pool** re-simulates every finished run from (seed, command log), with a queue and backpressure. A mismatch raises a Sentry alert, and that seed and command log become a new golden test. |
| Shutdown | Graceful drain: stop accepting games, cancel contexts, wait on a `sync.WaitGroup` or `errgroup`. |

- ✅ Fully deterministic: golden tests, seed replays, re-runs and pause all work.
- ✅ Fast: a 60 s round simulates in milliseconds, so thousands of seeds can be tested.
  This is also the balancing tool for tuning block numbers.
- ✅ No data races inside the core by construction; `go test -race` covers the server around it.
- ✅ A bug report is (seed, command log). Agents and humans reproduce it exactly.
- ✅ Every goroutine has a real job, which makes the design easy to defend.
- ✅ This is the standard pattern for authoritative game servers, deterministic lockstep
  netcode and event-sourced systems.
- ❌ The CV can no longer say "goroutine worker pool inside the simulation". The
  concurrency story moves to the server around it, which reads less flashily.
- ❌ The core needs discipline: no `go`, no `time.*`, no global random source, no unsorted
  map iteration. Enforced by tooling (see below).
- ❌ Only one core of CPU per game. Irrelevant at this scale.

### C. Concurrent but deterministic: lockstep with a tick barrier

Runner goroutines process their work for a tick in parallel. A barrier waits for all of
them, then results are merged in a fixed, sorted order.

- ✅ Real goroutines in the core and determinism.
- ❌ The most complex option: ordering bugs at the barrier and merge are subtle, and agents
  are likely to introduce them.
- ❌ Still no performance gain at a few jobs per game, so it's concurrency for show, only
  better hidden. A senior reviewer will still ask "why?".
- ❌ Several days of work the timebox can't afford.

### D. Concurrent core, record the events, play the log back

Run concurrently, log every emitted event, and make a "replay" a playback of the log.

- ✅ Concurrent core; landing-page replays still possible.
- ❌ The server can't re-run a submitted run, only trust the log.
- ❌ No golden tests, and bugs can't be reproduced from a seed.
- ❌ Gives up most of the value of determinism in exchange for a CV line.

### Summary

| | A | **B** | C | D |
|---|---|---|---|---|
| Golden tests and seed replays | ❌ | ✅ | ✅ | ❌ |
| Server re-runs submitted runs | ❌ | ✅ | ✅ | ❌ |
| Pause/resume | hard | trivial | medium | medium |
| Agents can reproduce bugs | ❌ | ✅ | ✅ | ❌ |
| Where concurrency shows | core | server around it | core | core |
| Defensible in an interview | ⚠️ | ✅✅ | ⚠️ | ⚠️ |
| Fits 2 weeks | ⚠️ | ✅ | ❌ | ⚠️ |

## Decision

**Option B.** The simulation core is deterministic and single-threaded on a virtual clock.
All real concurrency lives in the server around it: one goroutine per game,
WebSocket reader/writer goroutines with backpressure, a `context` cancellation tree, and a
bounded worker pool for re-running submitted runs.

## Consequences

### Positive

- Golden-file tests become the main safety net for the core: `testdata/*.golden` event logs
  for fixed seeds and command scripts.
- Thousands of seeds can be simulated in CI to catch regressions, and offline to tune level
  balance.
- The landing-page bot replay (Q14) can be regenerated whenever the engine changes, from the
  same seed and bot script.
- Disconnect handling (Q21) is simple: the game goroutine stops advancing the clock. On
  reconnect, it re-sends events after the client's last `seq`.
- The README and interview story: *"deterministic core, concurrent server around it, and
  here is why"*. This is a stronger senior signal than "I used goroutines".

### Negative and mitigations

| Risk | Mitigation |
|---|---|
| An agent or a human slips nondeterminism into `internal/sim` | Lint rules + determinism test in CI (below) |
| Re-simulating runs is mistaken for anti-cheat | Present it as a **determinism check in production**. The server is authoritative, so the live score is already trusted. Players hit far more seeds and command timings than CI does, so a re-run can catch nondeterminism that slipped past the tests (the FoundationDB idea on a small scale). |
| Engine changes invalidate stored runs | Store an `engine_version` with each run. Golden files change only with an `engine_version` bump or a level retune, and CI fails a retune that carries an engine change (Amendment 2). A new `engine_version` starts a new leaderboard season (Q36). |
| A big game state per tick could slow the writer | Send diffs/events, not snapshots. The bounded buffer and resync-on-overflow protect the server. |

### Changes to the CV and README wording

- ~~"Goroutine worker pool resized live when the player scales runners"~~ (runner scaling
  is also cut in hybrid-lite)
- ~~"Cancelling a job really stops downstream goroutines"~~
- **New:** "Deterministic discrete-event simulation engine (seeded, replayable, golden-tested)
  inside a concurrent Go server: goroutine-per-game actors, WebSocket fan-out with
  backpressure, context-based lifecycle, and a bounded worker pool that checks determinism
  in production."

## Enforcement (keeping agents and humans on the rails)

1. **Rules in `AGENTS.md`/`CLAUDE.md`** for `internal/sim`:
   - no `go` statements, channels or `sync` primitives;
   - no `time` package (time is a `Tick` integer);
   - all randomness from keyed streams derived from the game's seed (see "Amendment");
     never the global source;
   - never range over a map without sorting the keys first; prefer slices;
   - no I/O, no logging side effects; return events instead;
   - **integer maths only** (ticks, probabilities in thousandths). Go may fuse float
     operations differently on arm64, such as Apple Silicon, so float results can differ
     between machines;
   - take raw numbers from the seeded `rand.PCG` source and do the range maths in our own
     code. I couldn't confirm that Go keeps `IntN`'s output stable between versions. The Go
     toolchain is also pinned in `go.mod`.
2. **`golangci-lint`**, set up for `internal/sim/...`:
   - `depguard`: deny imports of `time`, `sync`, `net/*`, `os`, `log/*`, and the global
     `math/rand` functions;
   - `forbidigo`: forbid the package-level `math/rand/v2` functions such as `rand.IntN`,
     which use a global unseeded source.
   - **Corrected on day 1:** no linter reports `go` statements or float types. An AST test
     checks for both, and for channels and `select`. **Placed by spec 0002 (item 17):** in
     its own package, `internal/simrules`, so a change to the core can't weaken its checks. Also, `depguard` matches package paths by
     prefix, so `math` and `math/rand` are denied as exact matches (`math$`, `math/rand$`),
     to keep `math/rand/v2` allowed. Checked with a probe file on day 1 (`server/.golangci.yml`).
3. **Determinism test in CI:** for N seeds (say 500) × a few scripted command logs, run
   the simulation twice and compare the event logs byte for byte. Also run once with
   `GOMAXPROCS=1` and once with the default, to catch hidden dependence on scheduling.
4. **Golden files** for named scenarios on the public **sample levels**, so anyone who
   clones the repo can run them without the SOPS key. Updated only with `-update`, reviewed
   in the PR diff, and paired with an `engine_version` bump (checked in CI). CI also runs
   the determinism test on the decrypted real levels.
5. **`go test -race ./...`** across the server around the core.

## When to revisit

- When one game's simulation gets CPU-heavy enough that parallelism inside it pays off
  (thousands of entities): consider option C, behind the same deterministic interface.
- When the server goes multi-instance: the actor model carries over, and game ownership
  moves to sticky routing or a coordinator (see the future "why no Redis" ADR).

## References and further reading

- Glenn Fiedler, *Deterministic Lockstep* (gafferongames.com).
- Discrete-event simulation: event queue + virtual clock (any DES textbook or the SimPy docs).
- Go blog: *Go Concurrency Patterns: Context*; *Share Memory By Communicating*.
- FoundationDB's deterministic simulation testing (talk by Will Wilson, "Testing Distributed
  Systems w/ Deterministic Simulation").

## Amendment (2026-12-23, spec 0003 D3): keyed random streams

"One injected source" becomes **one injected seed, from which keyed streams are derived**.
Each stream is a `math/rand/v2` PCG seeded from the game seed and a key, with our own range
maths on its raw output:
- the **commits** stream gives arrival gaps and each commit's bug;
- one stream per **job attempt**, keyed by (commit, block, attempt), gives its flaky roll and
  then its catch roll.

Why:
- **Fairness.** With one sequential source, a different pipeline makes a different number of
  draws, so two players with the same seed would get different commits and bugs. The
  "fixed seed per level per season" (Q36) would promise the same conditions and not deliver
  them. With keyed streams, the commits are identical whatever the pipeline and the
  commands, and the same commit meets the same roll in the same block for every player.
- **Robustness.** An outcome depends only on its key, not on the order code happens to draw
  in. Reordering the engine's internals can't shift every later draw, so determinism bugs of
  that kind can't happen.

Changing a key or the range maths changes behaviour, so it needs an `EngineVersion` bump
like any other behaviour change.

## Amendment 2 (2026-12-25, spec 0004 D21, D24, D36): golden files and level retunes

A golden file can change for two reasons: the engine changed, or a sample level was
retuned. Only the first should bump `engine_version`, because a bump starts a new season
(Q36) and a level change already does that through the level version. So:

- each golden header records `level_sha256`, a fingerprint of the loaded level, and the
  `-update` guard rewrites changed events after an `engine_version` bump **or** a fingerprint
  change;
- one golden file, `fixture-strict`, uses a level written in Go in the test, so it never
  changes with a retune: for it, changed events always need a bump;
- `scripts/check_golden_bump.py`, run in CI on every pull request, fails a change that
  rewrites golden files without a bump while also changing non-test code in
  `server/internal/sim` or `server/go.mod`/`go.sum` (the toolchain is part of the engine).

Together these let a retune skip the bump without letting an engine change ride along with it.

## Amendment 3 (2026-12-25, spec 0005 D5, D18): the run socket and backpressure

Spec 0005 built the concurrency around the core:

- the run socket lives in `internal/httpapi`, with no separate `internal/ws` package;
  `internal/game` holds the run registry and one goroutine per game;
- of the two backpressure options above, only **disconnect** is used: a connection whose
  bounded send buffer overflows is closed with 4001, the game pauses, and the client resumes
  from the last `seq` it saw. There are no dropped messages and no snapshots (D5, T1).
