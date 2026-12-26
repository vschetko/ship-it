# Ship It! — a 5-minute release-engineering game

Portfolio project for **fullstack / backend developer / product engineer** roles, built
**AI-first**: AI agents write most of the code, and the owner designs, reviews and can
defend every line.

- Stack: see [tech-stack.md](tech-stack.md)
- Every decision and its reasoning: [decisions-log.md](decisions-log.md)
- ADRs: [0001 deterministic simulation core](adr/0001-deterministic-simulation-core.md),
  [0002 hosting on the shared VPS](adr/0002-hosting-on-the-shared-vps.md),
  [0003 how agents build Ship It!](adr/0003-how-agents-build-ship-it.md)

Status: design settled in the grilling session of 2026-12-12. Built so far: the engine
(spec 0003), the bot and balance check (spec 0004), live play over WebSocket (spec 0005), and
the pipeline editor and validator (spec 0006).

## Concept

You run the delivery pipeline at a startup. Simulated developers push commits at you, and
some of them carry hidden bugs. Build a pipeline that catches them, then keep production
alive while the commits flow through it.

Tagline: **"Ship It! Build the pipeline. Survive the deploys."** One full play-through
takes about 5 minutes.

## Framing

| | Decision |
|---|---|
| What "AI-first" means | **How it's built**: agents write the code; the process is part of the showcase. No LLM inside the game in v1. |
| CV claim | "I designed the system and steered agents to build it. I can explain and defend every line, and here is the process." The simulation core gets the closest review. |
| Main audience | The **hiring engineer** (code, ADRs, agent workflow). The landing page only has to not lose the recruiter. |
| Timebox | Solo, **2 weeks full-time** at most. |

### Process artifacts (the proof of the AI-first claim)

- Public repo from the first commit, MIT licence.
- One pull request per vertical slice. Each PR description records the spec, what the agent
  produced, and where the owner stepped in or rejected its work. Messy history isn't squashed away.
- `AGENTS.md`/`CLAUDE.md`: rules agents follow, including the determinism rules for
  `internal/sim` (ADR 0001); per-folder `CLAUDE.md` files in `/server` and `/web`.
- `GLOSSARY.md`: one meaning per word (run, season, runner, tick, …), shared by the owner and agents.
- `.claude/agents/`: `test-writer`, `sim-auditor`, `doc-keeper` (and `balance-analyst` from
  day 9), with a shared hook enforcing path rules (ADR 0003).
- A per-PR log (agent-written vs rewritten, rejected attempts, time) that feeds the retrospective.
- `/docs/specs/`: one short spec per slice, approved before an agent starts.
- `/docs/adr/`: architecture decision records.
- `/docs/how-it-was-built.md`: a retrospective covering the workflow, **where agents failed**,
  what to do differently, and rough numbers (PRs, hours, share of code written by agents).
- **Needs the owner's review:** `internal/sim`, `/api/openapi.yaml` and the WebSocket types,
  migrations, CI/deploy config, and golden-file updates (every `-update` says why the output
  changed). Agents never touch secrets. GitHub won't let a solo owner approve their own PR,
  so this is a **PR-template checklist** plus CODEOWNERS for visibility, not branch protection.
- Tooling: Claude Code in one main session (plus subagents) until the API contract is
  settled, then parallel git worktrees for frontend and backend slices.
- Each slice: grill → spec → tests first (`test-writer`) → implement → self-check →
  `code-review` skill (+ `sim-auditor` for sim changes) → owner review → merge →
  `doc-keeper` records it. Full reasoning: [ADR 0003](adr/0003-how-agents-build-ship-it.md).

## Player experience

### Landing page: the game first

- **Hero:** a recorded bot run playing in the background, labelled "replay of a bot run".
  The run is generated in CI from the real levels with a fixed seed and the shared `bot`
  package, then played back through the same run view the game uses (the frontend reads
  events from a source interface: live WebSocket or recorded file).
- **One headline and one button:** the tagline, then **[Play]**.
- **Secondary:** the top 5 of the leaderboard, links to "How it's built" and GitHub.

### Sessions: no accounts

- An anonymous **signed guest cookie** is set on the first visit. It's needed for the game
  to work, so no consent banner.
- **Nickname only when submitting to the leaderboard**: 3–16 characters (letters, digits,
  `_`, `-`), checked against a banned-word list.
- **Rate limits** per session and per IP. The IP comes from `CF-Connecting-IP`, because all
  traffic arrives through the Cloudflare Tunnel. IPs are used in memory only, never stored.

### Tutorial = level 1

- "Hello Prod": learn by playing, **unscored**, about 25 s run phase, under 60 s in total,
  skippable ("I know CI/CD, skip").
- Pattern: highlight one element → one instruction → the player does it.
  E.g. "Drag *Unit tests* before *Deploy*" → "Hit *Run*" → "A test is flaky: *Retry*" →
  "A bug slipped through! Click *Rollback*." The flaky job and the incident are scripted.

### Devices

- **v1: desktop-only play.** On a phone: the landing replay, the leaderboard, links, and
  "Play on a desktop".
- **v2:** playable on mobile, with a slot-based editor (tap to add blocks).

## Gameplay: hybrid-lite

Each level has two phases, then a results screen.

### Time scale

**1 real second = 1 game minute.** A 60-second run phase is shown as a "deploy hour", a game
clock running from **09:00 to 10:00**, with a small countdown of real seconds remaining.
Durations and DORA metrics are shown in game minutes, so "lead time 21 min" reads like a
real metric.

### 1. Build phase (puzzle, sync)

The level gives requirements and constraints. The player drags blocks from a palette onto a
graph editor (React Flow) and connects them.

**Blocks** (first-draft numbers, tuned with `cmd/balance`):

| Block | Duration (game min) | Runners | Catches |
|---|---|---|---|
| Lint | 1 | 1 | style 90% |
| Unit tests | 3 | 1 | logic 80% |
| Integration tests | 6 | 2 | integration 75%, logic 20% |
| Build | 4 | 1 | — (required before any deploy) |
| Security scan | 5 | 1 | vulnerability 85% |
| Canary deploy | 5 | 1 | production-only 60% |
| Prod deploy | 2 | 1 | — |

The UI shows cost, duration and a plain-words description of what each block catches.
Exact rates are hidden (see *Level data*).

**What a graph means:**
- A block with several inputs waits for **all** of them (AND-join).
- A bug counts as caught if **any** branch catches it.
- "A comes before B" means A lies on **some** path to B: B waits for all its inputs, so that
  is enough. Tests may run beside Build (spec 0006 D1).

**The validator** runs only on the server, about 300 ms after the player stops editing, and
again when a run starts. It reports every error at once, without knock-on errors, and each
points to the blocks or connections that caused it (spec 0006 items 1–7). It rejects:
- a missing Build, Prod deploy or block the level requires;
- blocks not on a path from the start to Prod;
- cycles;
- a Canary, when placed, that isn't the only block directly before Prod;
- a block needing more runners than the level's pool, or that the level doesn't offer;
- connections that make no sense (into the start, out of Prod, a block to itself, to a block
  that isn't placed), and a block placed twice.

**The editor** starts with Commit and Prod deploy, unconnected. Run is enabled only while the
server approves exactly the pipeline on screen. After a run the player can edit the pipeline or
run it again; each level's pipeline is kept in memory until the page reloads.

### 2. Run phase (simulation, async)

Commits arrive every 1–3 game minutes (set per level) and flow through the player's
pipeline. The server runs the simulation and streams events over WebSocket.

- **Runners are slots in use at the same time.** The level gives a pool of N; a job holds
  its block's runner count while it runs and queues when none are free. Parallel branches
  are faster but compete for runners. That's the trade-off.
- **5 bug types:** style, logic, integration, vulnerability, production-only. A commit may
  carry one; each block catches certain types at certain rates.
- **Canary** catches 60% of production-only bugs (the commit is stopped and rejected, with
  no incident). The 40% it misses go to prod.
- **Every bug that reaches prod** starts an **incident** after a delay. Downtime accrues
  until the player **rolls back**, which reverts the latest deploy. In Payments, a
  vulnerability in prod carries a heavy penalty.
- **Flaky jobs** fail at random. The failed commit is blocked until the player **retries**
  the job; after N game minutes the commit is dropped.
- **Player actions: exactly two**, retry a flaky job and roll back an incident.
  Runner scaling, runner crashes and registry outages are cut (they could come later).
**Exact rules** (spec 0003; the engine's tests trace to these):
- **Time:** at each tick, in order: commands apply; jobs completing at that tick finish;
  incidents whose delay ends start; a commit arriving at that tick enters; then the runner
  queue starts jobs while runners are free. A runner freed at a tick can be reused at that tick.
- **Commits:** the first arrives at the run's first tick; each next gap is uniform, in ticks,
  over the level's interval. Each commit carries at most one bug, drawn from the bug mix.
  Commits and their bugs come from their own random stream, so every player with the same
  seed gets the same ones, whatever their pipeline.
- **Jobs:** a block's job starts waiting when all its inputs have finished for that commit.
  One queue per game, **strict FIFO** by (ready tick, commit, block order): if the head
  needs more runners than are free, nothing behind it starts.
- **Catching:** when a job finishes and its commit carries a bug, the block rolls its catch
  rate for that bug type. A clean commit is never caught. A caught commit is rejected at
  once: its other jobs are cancelled and free their runners.
- **Deploys:** a commit is deployed when its Prod deploy job finishes. Commits deploy
  independently, so a later one may deploy first. Canary is an ordinary job that catches.
- **Incidents:** a buggy deploy starts an incident after its bug type's delay. Downtime
  counts every tick with at least one active incident.
- **Rollback:** reverts the latest deploy not yet reverted; each further rollback goes one
  further back. Reverting a deploy ends its incident, pending or active. A reverted deploy
  no longer counts, but its bug still counts as having reached prod.
- **Flaky jobs:** a finishing job fails at the block's flaky rate, before any catch roll. It
  frees its runners and blocks its commit. Retry puts it at the back of the queue as a new
  attempt with fresh rolls; with no retry within the level's timeout, the commit is dropped
  (no penalty).
- **Commands** carry the tick they apply at; one that can't apply is logged as rejected.
- **End:** the run stops hard at its length. Jobs in flight are discarded with no penalty.

- **Disconnects** pause the game. Reconnecting within 30 s resumes from the last `seq` the
  client saw; after that the run is abandoned and doesn't count.

**Live play** (spec 0005):
- **Starting:** the player picks a level and builds a pipeline; `POST /api/runs {level, pipeline}` creates a
  **waiting** run and returns its id. The clock starts when the player first attaches at
  `/ws?run=<id>&after=<seq>`; a run nobody attaches to within 30 s is abandoned.
- **Messages:** `run_started` (seq 1), then one `tick` message per tick from 0 to the end,
  with that tick's engine events and the score so far. A command applies at the next tick.
- **States:** waiting, live (attached), paused (the connection dropped: the clock stops),
  finished (kept 5 minutes for a reattach), abandoned (freed at once).
- **Limits:** one active run per guest session (a new one abandons the old), 3 per IP,
  200 per server; 20 commands a second per connection; messages up to 4 KiB.
- **Close codes:** 1000 run over; 1001 server updated; 1008 policy violation; 4001 too slow
  (resume from the last seq); 4002 replaced by a newer connection; 4410 run gone (unknown,
  abandoned, freed or another session's; its reason names the server instance, so a client
  whose run started on another one shows "Server updated", spec 0005 D53).

### 3. Results

- **Level score** = (deploys that reached prod and weren't reverted × points per deploy) −
  (each bug that reached prod × its type's penalty) − (minutes of downtime × penalty). It may
  go negative. Points and penalties are per level (spec 0003).
- **Stars** come from thresholds on the score.
- **DORA metrics** are shown as the explanation, not used in the formula:
  deployment frequency, lead time for changes, change failure rate, time to restore service.
- A precise hint, e.g. "4 integration bugs reached prod; consider integration tests".

### Levels (3 in v1)

1. **Hello Prod** (tutorial, unscored): Lint → Unit → Build → Deploy, one right answer,
   scripted flaky job and incident, ~25 s run.
2. **Payments:** security scan required, a pool of 3 runners, parallel branches rewarded,
   several valid solutions, 60 s run.
3. **Black Friday:** high commit rate, tight runner pool, production-only bugs, so canary is
   what makes it winnable. The goal is a good trade-off, not a perfect run. 60 s run.

**Balance acceptance:** for every level, `cmd/balance` plays a bare `minimum` pipeline and
a `reasonable` one with the `bot` package (best play: Attentive, 1-tick reaction) on 1,000
**held-out seeds** (from 100001; tuning and reports use seeds from 1). The level passes when
`reasonable` scores strictly higher on at least 80% of the seeds, compared seed by seed, and
has the higher median and the higher mean (spec 0004 items 17–18). CI runs this check on
every level; for the encrypted real levels it prints only PASS or FAIL, because CI logs are
public.

### Level data

- **Public**, YAML in the repo: name, brief, available and required blocks, runner pool,
  block cost and duration, run length. Every level must require Build and Prod deploy, or it
  can't load (spec 0006 D28).
- **Hidden tuning**, encrypted in the repo with **SOPS + age**: catch rates, bug mix, commit
  rate, event scripts, star thresholds. The key is in GitHub Actions secrets and Kamal secrets.
- **Made-up sample levels** stay readable in the repo. Tests and golden files use them, and
  the app falls back to them when there's no key, so `docker compose up` works for anyone who
  clones it. CI decrypts the real levels and runs determinism and balance checks on them too.
- An editor for levels stored in the database is v2.

### Seeds, seasons, leaderboard

- **A fixed seed per level per season.** Everyone plays the same conditions, and memorising
  the events counts as skill.
- A **season** = (level version, `engine_version`). Any balance or engine change starts a
  new season.
- **Leaderboard = Payments + Black Friday**, one global board per season. Players may replay
  the levels; their best result counts.
- When a round ends, the game goroutine **saves the run** to Postgres: seed, command log,
  score, `engine_version`. Submitting a nickname only attaches a name to a stored run, so it
  works on any container.
- Removing bad entries: a token-protected `DELETE /admin/scores/{id}` (stretch goal), otherwise SQL.

## Sync vs async

| Sync (REST) | Async (WebSocket) |
|---|---|
| List levels and get a level | Job state changes |
| Validate the pipeline graph | Queue depth, runner usage |
| Start a run | Commits, bugs caught, incidents, flaky failures |
| Submit a nickname for a stored run | Score updates, game clock |
| View the leaderboard | Player commands: retry, rollback |

Every WebSocket message uses one envelope, `{type, seq, tick, payload}`. A tick is
**100 ms**; commands take effect at the next tick, and the log records that tick. The server
pings every 5 s and gives up after 3 s without a pong, which keeps Cloudflare from closing
idle WebSockets and notices a silent drop within about 8 s (spec 0005 D51). The handshake
checks `Origin`.

## Architecture in one paragraph

A **deterministic, single-threaded simulation core** (`internal/sim`) runs on a virtual
clock: integer maths only, keyed random streams from one seed, no goroutines, no `time`. All real
concurrency lives in the server around it: **one goroutine per game**, WebSocket reader and
writer goroutines with **backpressure**, a **`context` tree** for lifecycles, and a **bounded
worker pool** that re-simulates every finished run as a **determinism check in production**.
A mismatch raises a Sentry alert, and its seed and command log become a new golden test.
Why: [ADR 0001](adr/0001-deterministic-simulation-core.md).

## Skills it shows

### Backend (Go)

- A deterministic discrete-event simulation engine: seeded, replayable, golden-tested, with
  a balance tool that simulates thousands of seeds in seconds.
- DAG validation: cycle detection, path rules, errors pinned to the offending node or edge.
- A concurrent server: goroutine-per-game actors, WebSocket backpressure, `context`
  cancellation, a bounded worker pool, graceful shutdown.
- Server-authoritative game loop: the client only renders and sends commands.
- Contract first: OpenAPI with generated server and client code; WebSocket types generated
  from Go structs.
- Postgres with `sqlc`; seasons and versioned runs.

### Frontend (TS / React)

- A drag-and-drop pipeline editor (React Flow) with server-side validation.
- A high-frequency event stream feeding the UI without needless re-renders (Zustand), from
  a live or recorded source.
- Animations for jobs, queues, failures and incidents (CSS transitions).

### Showcase extras

- **"Under the hood" panel:** a collapsible view of the live command and event stream
  (seq, tick, type).
- Playwright end-to-end tests, `go test -race`, a determinism test in CI.
- `docker compose up` starts everything; a live demo at `shipit.shchetkov.dev`.
- README with an architecture diagram, ADRs, and the "how it was built" retrospective.

## Trade-offs vs. a booking-app idea

- **Wins:** memorable, Go concurrency on display, fun to click through.
- **Weaker:** classic business backend patterns (transactions, row locking, payments). The
  leaderboard, seasons and versioned runs cover part of that.
- **Main risk:** balancing becoming a rabbit hole. Mitigated by keeping scope tight (3
  levels, 7 blocks, 2 actions), `cmd/balance`, and a half-day tuning slot.

## Plan (2 weeks)

| Day | Work |
|---|---|
| 1 | Create the repo, move these docs to `/docs`, deploy a walking skeleton through Kamal and the tunnel, `AGENTS.md`, `GLOSSARY.md`, agents + hook + dry runs, test kamal-proxy with WebSockets and test `tygo` |
| 2–4 | Simulation core (integers only, golden files), `bot`, `cmd/balance`, determinism CI |
| 5–6 | WebSocket with pings, event-source interface, run view, disconnect and resume |
| 7–8 | Pipeline editor and validator |
| 9 | SOPS-encrypted levels, tutorial script, `balance-analyst` agent, balance tuning (half a day) |
| 10 | Leaderboard, seasons, saved runs, nicknames, rate limits, backup accessory, results screen |
| 11 | Landing replay (generated in CI), mobile view, "Under the hood" panel, Sentry |
| 12–14 | Docs, retrospective, buffer (untouchable) |

If day 1 slips, the tests move to the morning of day 2; the simulation work doesn't depend
on them.

## Out of scope for v1

Playable mobile, a level editor, runner scaling and other run-phase events, a replay
viewer, an LLM postmortem on the results screen (later, outside the simulation), Rails
admin, Redis/NATS, Prometheus (first stretch goal), OpenTelemetry, staging, accounts.
