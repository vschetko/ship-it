# Spec 0003 — Simulation core (day 2)

- **Status:** Approved (owner, 2026-12-23)
- **Slice:** day 2, the first half of issue #11 (days 2–4). `bot` and `cmd/balance` follow in
  spec 0004.
- **Related:** ADR 0001 (amended by this spec), [ship-it-game.md](../ship-it-game.md)
  "Gameplay", [GLOSSARY.md](../../GLOSSARY.md), decisions-log Q16, Q32–Q36, Q42; grilling
  session of 2026-12-23 (decisions D1–D30 below)

## Goal

Build the deterministic simulation core in `server/internal/sim`: the run phase of a level as
a discrete-event engine on an integer clock. Given a level, a pipeline, a seed and a command
log, it produces the same event log and result, byte for byte, on any machine (ADR 0001).
Sample levels, a level loader, golden files and the determinism test come with it, so
`bot`, `cmd/balance` (spec 0004) and the WebSocket run phase (days 5–6) build on a core that
is already proven.

## Behaviour

Numbers in **thousandths** are rates (`750` = 75%). Durations in level files are whole
**game minutes**; inside the engine they are **ticks** (1 game minute = 10 ticks, glossary).
Every numbered item that is code maps to at least one test. Rule tests use small levels
written in Go with rates of `0` or `1000`, so expected values follow from this spec and not
from random draws.

### A. Levels

1. **Sample levels** live in `levels/samples/`, each split as the real levels will be (D19):
   `<name>.yaml` (public fields) and `<name>.tuning.yaml` (the fields real levels keep
   encrypted, here readable). Two samples (D24), with made-up names and numbers that
   resemble no real level:
   - `sample-linear`: Lint → Unit tests → Build → Prod deploy, a pool of 2 runners;
   - `sample-parallel`: parallel test branches, Security scan and Canary deploy, a pool of 3
     runners.
2. **Fields** (D20), all integers:
   - public: `name`, `brief`, `run_minutes`, `runners`, `available_blocks`,
     `required_blocks`, and per block `minutes` and `runners`;
   - tuning: `commit_interval_minutes` (`min`, `max`), `bug_mix` (thousandths per bug type;
     the rest of 1000 is clean commits), per block `catch` (thousandths per bug type) and
     `flaky` (thousandths), `flaky_timeout_minutes`, `incident_delay_minutes` per bug type,
     `deploy_points`, `bug_penalty` per bug type, `downtime_penalty_per_minute`, and
     `star_thresholds` (three scores, ascending).
3. **Loader:** `internal/level` reads a public file and its tuning file into one
   `sim.Level` (D4). It returns an error naming the file and field for an unknown field, a
   missing field, a negative number, a rate above 1000, a `bug_mix` summing above 1000,
   `min` above `max`, non-ascending star thresholds, or a block unknown to the engine. It uses
   `go.yaml.in/yaml/v3`, the only new dependency. `internal/sim` never reads files or YAML.
4. Both samples load without error, and `sim.New` accepts each sample with the pipeline its
   brief describes.

### B. The engine API

5. `sim.New(level Level, pipeline Pipeline, seed uint64) (*Game, error)` (D2). A pipeline is
   a set of blocks plus edges, from a `start` node (the commit) to `prod`. Block kinds:
   `lint`, `unit`, `integration`, `build`, `security`, `canary`, `prod`. Bug types: `style`,
   `logic`, `integration`, `vulnerability`, `production-only`.
6. `New` refuses only what the engine can't run (D5), with an error naming the cause:
   - a cycle;
   - no `start`, no `prod`, or more than one of either;
   - a block kind the engine doesn't know, or one the level doesn't make available;
   - the same block kind twice (D21);
   - a block not on a path from `start` to `prod`;
   - a block needing more runners than the level's pool (it could never start).

   The game rules (Build before deploy, Canary placement, required blocks) belong to the
   validator slice (days 7–8), not to `New`.
7. `(*Game).Advance(to Tick, cmds []Command) ([]Event, error)` processes every tick up to
   and including `to` and returns the events in order. It returns an error, and changes
   nothing, when `to` is before the current tick, or a command's tick is not after the
   current tick or is after `to`.
8. `(*Game).Result() (Result, bool)` returns the result once the run has ended, and `false`
   before.
9. `*Game` is not safe for concurrent use; its doc comment says so (D30). Only the game
   goroutine that owns it calls it (ADR 0001).
10. `sim.EngineVersion` is a constant, starting at `1` (D17).

### C. Randomness

11. All randomness derives from the one seed passed to `New`, through **keyed streams**
    (D3), each a `math/rand/v2` PCG seeded from the game seed and a key, with range maths
    done in our own code on the raw output (ADR 0001):
    - the **commits** stream: arrival gaps and each commit's bug;
    - one stream per **job attempt**, keyed by (commit, block, attempt): its catch roll
      and its flaky roll.
12. The commits a level produces for a seed (arrival ticks and bugs) are identical whatever
    the pipeline and the commands. Same seed, same conditions for every player.
13. A job attempt's outcome doesn't depend on any other commit, job or command. Two
    pipelines that run the same (commit, block, attempt) get the same rolls.
14. Changing how streams are derived changes simulation behaviour, so it needs an
    `EngineVersion` bump like any other behaviour change.

### D. Run-phase rules

15. **Ticks** (D27). At each tick `t`, in this order:
    1. commands stamped `t` apply;
    2. jobs completing at `t` finish (catch roll, flaky roll, deploy);
    3. incidents whose delay ends at `t` start;
    4. a commit arriving at `t` enters, and its first jobs join the runner queue;
    5. dispatch: the queue starts jobs while runners are free.

    Runners freed at `t` can start a waiting job at `t`. Within a phase, events are ordered
    by (kind, sequence id).
16. **Commits** (D22): the first arrives at tick 0. Each next gap is drawn uniformly, in
    ticks, from `commit_interval_minutes` [`min`, `max`] (×10). No commit arrives at or
    after the run's end.
17. **Bugs** (D10): each commit carries at most one bug, drawn from `bug_mix`.
18. **Jobs:** a block's job for a commit becomes ready when that commit's jobs for all the
    block's inputs have completed (AND-join). Blocks directly after `start` are ready when
    the commit arrives.
19. **Runner queue** (D8): ready jobs wait in one queue per game, in order of (ready tick,
    commit id, block kind order as in item 5). Dispatch is **strict FIFO**: while the head fits
    the free runners it starts; when it doesn't fit, nothing behind it starts. A job holds
    its block's runners for its block's duration.
20. **Catching** (D10): when a job completes and its commit carries a bug, the block rolls
    once against its `catch` rate for that bug type. A clean commit is never caught.
21. **A caught commit** (D9) is rejected at once: its other running jobs are cancelled and
    free their runners, and its queued jobs leave the queue. It doesn't reach prod and costs
    no penalty.
22. **Deploys** (D11): a commit is deployed when its `prod` job completes. Commits deploy
    independently, so a later commit may deploy first. `canary` is a job like any other: it
    rolls its catch at completion, and a caught commit is rejected (item 21).
23. **Incidents** (D12): a deployed commit carrying a bug starts an incident after
    `incident_delay_minutes` for its bug type. **Downtime** accrues for every tick in which at
    least one incident is active.
24. **Rollback** (D12) reverts the latest deploy that hasn't been reverted; each further
    rollback goes one deploy further back. Reverting a deploy ends its incident, whether
    pending or active. A reverted deploy no longer counts as a deploy in the score, but its
    bug still counts as having reached prod.
25. **Flaky jobs** (D13): when a job completes, it fails with its block's `flaky` rate, rolled
    before the catch roll. A failed job frees its runners, makes no catch roll, and blocks
    its commit. **Retry** puts the job at the back of the runner queue, as a new attempt with
    its full duration and fresh rolls. With no retry within `flaky_timeout_minutes` of the
    failure, the commit is **dropped**: it isn't deployed, and it costs no penalty.
26. **Commands** (D14): `Retry(job)` names a failed job; `Rollback()` takes no arguments.
    Each command carries the tick it applies at. A command that can't apply (no such failed
    job, or no live deploy to revert) emits `command_rejected` with a reason, and changes
    nothing else.
27. **End of run** (D15): at `run_minutes` × 10 ticks the run stops. No commit arrives, jobs
    in flight are discarded with no penalty, downtime is counted up to the end, and
    `run_ended` carries the result.

### E. Events

28. Event kinds (D16): `commit_arrived`, `job_queued`, `job_started`, `job_completed`,
    `job_failed`, `job_cancelled`, `commit_rejected` (with the block and the bug),
    `commit_deployed`, `commit_dropped`, `incident_started`, `incident_resolved`,
    `rollback`, `retry`, `command_rejected` (with a reason), `run_ended` (with the result).
29. Every event has its tick and a sequence number counting from 1 per game. Events marshal
    to JSON with a fixed field order.
30. Events are `sim` types only. Mapping them to WebSocket messages in `internal/protocol`
    is the day 5–6 slice.

### F. Results

31. `Result` (D7, D28) holds:
    - **score** = deploy_points × counted deploys − Σ bug_penalty for each bug that reached
      prod − downtime_penalty_per_minute × downtime minutes (downtime ticks ÷ 10, rounded
      down). It may be negative;
    - **stars**: 0–3, one per `star_thresholds` value the score reaches;
    - **counts**: deploys (counted and reverted), commits rejected, commits dropped, bugs
      that reached prod per bug type, bugs caught per block;
    - **DORA metrics** (D23), integers over the run, each "none" when there is nothing to
      measure:
      - deployment frequency: counted deploys per game hour;
      - lead time: mean (deploy tick − arrival tick) over counted deploys, in game minutes,
        rounded down;
      - change failure rate: deploys carrying a bug ÷ all deploys (reverted ones included),
        in thousandths;
      - time to restore: mean (resolved − started) over incidents that started, in game
        minutes, rounded down. An incident still active counts until the end of the run.
32. Hint text ("4 integration bugs reached prod…") is the results-screen slice (day 10). It
    is built from the counts in item 31.

### G. Proof

33. **Golden files** (D16, D25) in `server/internal/sim/testdata/`: JSON Lines, a header line
    with `engine_version`, the level and the seed, then one event per line. Four scenarios:
    each sample level × (one fixed seed with a policy that retries every failure and rolls
    back on every incident at once; the same seed with no commands). The expected files are
    generated with `-update` once the engine exists and reviewed by the owner in the PR diff.
34. **`-update` guard** (D17): `go test ./internal/sim -update` refuses to rewrite a golden
    file whose events changed while its header's `engine_version` equals
    `sim.EngineVersion`. Unchanged files are left alone.
35. **Determinism test** (D18, D29), named `TestDeterminism…`: for 500 seeds × both sample
    levels × three command policies (no commands; retry every failure at once; roll back on
    every incident at once), run each game twice and compare the event logs byte for byte.
    Under the race detector, a `race`-tagged file drops it to 50 seeds. CI adds two steps
    without `-race`: the full 500 seeds, and the same with `GOMAXPROCS=1`.
36. The AST check (`internal/simrules`, spec 0002) and the `depguard`/`forbidigo` rules pass
    on `internal/sim`.

### H. Docs in the same PR

37. `docs/ship-it-game.md` "Run phase" states the exact rules of D (D26).
38. `GLOSSARY.md` gains **Deploy** (including reverted deploys), **Bug mix** and **Keyed
    stream**.
39. ADR 0001 gets an amendment: "one injected seed, from which keyed streams are derived"
    replaces "one injected source", with the fairness and robustness reasons (D3).
40. `AGENTS.md` "Commands": the determinism-test row loses "(from day 2)".

## Out of scope

- `bot` and `cmd/balance`: spec 0004 (D1).
- Scripted events for the tutorial: day 9 (D6). Outcomes are rolled in one place per job
  attempt, so a script can override them later.
- The pipeline validator's game rules and per-block messages: days 7–8.
- WebSocket messages, the game goroutine, the ticker, pause and resume: days 5–6.
- Encrypted levels and real levels: day 9. Saved runs and seasons: day 10.

## Acceptance

- Every item holds. Items 3–36 are covered by tests or by CI.
- `sim-auditor` passes on the PR, and its verdict is in the PR description.
- The owner reviews the four golden files in the PR diff.
- `bin/check` passes on the owner's machine, and CI is green on the pull request.

## Decisions (owner, grilling session of 2026-12-23)

Recommended answers, all accepted by the owner.

| # | Decision |
|---|---|
| D1 | Two slices: 0003 is the core; `bot` and `cmd/balance` are 0004 |
| D2 | API: `New` / `Advance(to, cmds)` / `Result`, with a tick-keyed event queue inside |
| D3 | Keyed random streams derived from one seed, for fairness across pipelines and robustness; ADR 0001 amended |
| D4 | Sample YAML levels, a loader in `internal/level` and `go.yaml.in/yaml/v3` now; the core takes a plain struct |
| D5 | The core refuses only pipelines it can't run; the game rules are the validator's |
| D6 | Scripted events deferred to day 9, with outcomes overridable later |
| D7 | Score, stars and DORA computed in the core |
| D8 | Strict FIFO runner queue |
| D9 | A caught commit is rejected at once; its jobs are cancelled and its runners freed |
| D10 | At most one bug per commit from the bug mix; catch rolls at job completion; no false positives |
| D11 | Independent, out-of-order deploys; Canary is an ordinary job |
| D12 | Incidents after a per-type delay; downtime while at least one is active; rollback reverts the latest live deploy; a reverted deploy doesn't count, its bug does |
| D13 | Flaky: fails at completion, frees runners; retry re-queues with fresh rolls; dropped after the timeout, no penalty |
| D14 | Commands carry their tick; invalid ones emit `command_rejected` and stay in the log |
| D15 | Hard stop at the end of the run |
| D16 | The event kinds of E28; JSON Lines golden files; protocol mapping later |
| D17 | `EngineVersion` starts at 1; `-update` refuses to rewrite changed events without a bump |
| D18 | Determinism: 500 seeds × each sample × 3 policies, twice, byte for byte; plus `GOMAXPROCS=1` |
| D19 | Sample files mirror the real public/tuning split |
| D20 | The level fields of A2, including `deploy_points` and per-type bug penalties |
| D21 | Each block kind at most once per pipeline |
| D22 | The first commit at tick 0; gaps uniform in ticks |
| D23 | The DORA definitions of F31 |
| D24 | Two samples: `sample-linear` and `sample-parallel` |
| D25 | Four golden files |
| D26 | The clarified rules, the glossary terms and the ADR amendment land in the same PR |
| D27 | Tick order: commands → completions → incidents → arrivals → dispatch |
| D28 | `Result` contents; the score may go negative; hint text is day 10 |
| D29 | 50 seeds under `-race`; a full 500-seed step without it |
| D30 | `*Game` is not safe for concurrent use |

### Decided during implementation (owner, 2026-12-24)

Questions from `test-writer`, the implementation and the reviews, where the spec was silent.
All accepted as implemented.

| # | Decision |
|---|---|
| D31 | Dropping a commit cancels its other running and queued jobs, freeing their runners, as a rejection does (item 21) |
| D32 | A retry of a job whose commit was dropped emits `command_rejected` |
| D33 | A rollback that ends a pending incident emits `incident_resolved` (incident ids are assigned at deploy); the `rollback` event names the reverted commit |
| D34 | Lead time and time to restore are means over ticks, then ÷10 rounded down; deployment frequency is rounded down |
| D35 | A command stamped at End emits `command_rejected` before `run_ended`; one stamped after End makes `Advance` return an error, so the log doesn't depend on how calls are split |
| D36 | `New` also refuses a block under 1 minute, a minimum commit interval under 1 minute, and a run length outside 1–2^20 minutes (keeps stream keys unique) |
| D37 | The golden `-update` guard also rewrites the header after a bump with unchanged events, so a later change can't skip a bump |
| D38 | `depguard`'s sim-core rule exempts `_test.go` files (golden file I/O); the core stays covered |
| D39 | The sample levels run below capacity, so commits flow and queues stay finite |
| D40 | Golden files regenerated at `engine_version` 1 after review fixes, not bumped: new in this PR, nothing on `main` was produced at v1 |

## Open questions

None. The questions raised while building were answered as D31–D40.
