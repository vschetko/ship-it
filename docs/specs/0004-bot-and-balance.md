# Spec 0004 — Bot and balance tool (days 3–4)

- **Status:** Approved (owner, 2026-12-24)
- **Slice:** days 3–4, the second half of issue #11 (spec 0003 was the first)
- **Related:** spec 0003 (the simulation core), ADR 0001 and its keyed-streams amendment,
  ADR 0003 (`balance-analyst` proposes, never edits), [ship-it-game.md](../ship-it-game.md)
  "Balance acceptance", decisions-log Q14, Q25, Q36; grilling session and review of
  2026-12-24 (decisions D1–D27 and D21b, trade-offs T1–T12 below)

## Goal

Give the game a player that machines can run and a tool that measures levels with it.
`internal/bot` plays the run phase of a level for a given pipeline, deterministically.
`cmd/balance` runs it over many seeds and reports score distributions. Its `-check` mode is a
CI gate: on every level, a reasonable pipeline must clearly beat a bare minimum one. The gate
is built so that it can't be passed by tuning against it, and so that it leaks nothing when
day 9 runs it on the encrypted real levels.

## Behaviour

Rates are in thousandths and times in ticks, as in spec 0003. Every numbered item that is code
maps to at least one test. Rule tests use small levels written in Go with rates of `0` or
`1000`, so expected values follow from this spec.

### A. Bot

1. **API** (D3; the function is `Play` because Go can't name a function and a type `Run` in
   one package):

   ```go
   package bot

   // Policy decides a player's commands. Decide is called after every tick with that tick's
   // events (possibly none); each returned command has a Tick after now.
   type Policy interface {
       Decide(now sim.Tick, events []sim.Event) []sim.Command
   }

   func Idle() Policy
   func Attentive(delay sim.Tick) Policy // delay ≥ 1

   type Run struct {
       Seed     uint64
       Commands []sim.Command // the command log, in tick order
       Events   []sim.Event
       Result   sim.Result
   }

   func Play(lvl sim.Level, p sim.Pipeline, seed uint64, pol Policy) (Run, error)
   ```
2. `Play` drives a game tick by tick from tick 0 to the end. It passes each command to
   `Advance` at its tick, and returns an error if `sim.New` fails, if a policy returns a
   command whose tick isn't after `now`, or if `Advance` fails.
3. **Idle** (D2) never returns a command.
4. **Attentive** (D2, D14), with reaction delay `d`:
   - on `job_failed` at tick `t`, it retries that job at `t + d`;
   - on `incident_started` at tick `t`, at `t + d` it counts the deploys not yet reverted
     from the incident's commit onwards (its own record of `commit_deployed` and `rollback`
     events) and sends that many rollbacks. If that deploy is already reverted by then, it
     sends nothing;
   - reactions due at the same tick: retries in the order of their events, then rollbacks.
5. `Play` is deterministic: the same level, pipeline, seed and policy give the same `Run`,
   byte for byte as JSON (D16).
6. Replaying a `Run`'s command log through `sim.New` and `Advance` reproduces its events and
   result. That is what the landing replay (day 11) and the production determinism check
   (Q42) rely on (D8).
7. **Determinism rules** (D15): `internal/bot` follows the core's rules (no `time`, no
   randomness, no goroutines, channels or `select`, no ranging over maps). The `depguard`
   sim-core rule and the `simrules` AST check cover `internal/bot` as well as `internal/sim`.

### B. Levels

8. **`balance_pipelines`** (D4, D10) is a new field of the tuning file:

   ```yaml
   balance_pipelines:
     minimum:
       blocks: [build, prod]
       edges: [[start, build], [build, prod]]
     reasonable:
       blocks: [lint, unit, build, prod]
       edges: [[start, lint], [lint, unit], [unit, build], [build, prod]]
   ```

   `minimum` and `reasonable` are required; other names are allowed and reported but not
   checked. `minimum` uses only the level's required blocks.
9. `level.Load(path) (level.File, error)` returns the level and its pipelines:

   ```go
   type File struct {
       Level     sim.Level
       Pipelines []Pipeline // sorted by name
   }
   type Pipeline struct {
       Name string
       sim.Pipeline
   }
   ```

   It returns an error naming the file and the pipeline when a required name is missing, an
   edge isn't a pair, `minimum` uses a block the level doesn't require, or `sim.New` refuses
   the pipeline (with its cause). Existing callers move to `File.Level`.
10. **Sample pipelines** (D13): `sample-linear` gets `minimum` = start → Build → Prod and
    `reasonable` = start → Lint → Unit tests → Build → Prod. `sample-parallel` gets `minimum` =
    start → Security scan → Build → Prod and `reasonable` = its full parallel pipeline.
11. **Retunes** (D13, D27): if a sample fails the check (item 20), its numbers are retuned.
    Any change to a level's numbers shows a before/after table of the balance report in its PR
    (report seeds and check seeds) and needs the owner's explicit sign-off on the PR
    checklist. Agents propose numbers; the owner decides.

### C. Balance tool

12. **Command line** (D11, D20, D27):

    ```
    go run ./cmd/balance [-seeds 1000] [-first 1] [-policy attentive|idle|all]
                         [-json] [-check] [-redact] LEVEL.yaml...
    ```

    `-seeds` is between 1 and 100,000; anything else is a usage error. `cmd/balance` is a thin
    `main`: flags, loading and output. The pool, the statistics, the check and the report live
    in `internal/balance` (D18).
13. **Report** (D5, D26): for each level × pipeline × policy, over seeds `first` …
    `first + seeds − 1`. The policies are Idle, Attentive with delay 1 ("best play") and
    Attentive with delay 30 ("human-like", 3 s), each labelled. Per row:
    - score: mean (to one decimal), median, 10th and 90th percentile;
    - the share of seeds at 0, 1, 2 and 3 stars, in thousandths;
    - means of deploys, reverted deploys, rejected and dropped commits, downtime minutes, and
      bugs in prod per bug type;
    - means of the DORA metrics, over the seeds where each isn't "none", with the count of
      those seeds.
14. **Integer statistics** (D6, D17): every number is an integer. A mean to one decimal is
    `sum × 10 ÷ n`, rounded down, printed as `x.y`. The p-th percentile of n sorted values is
    the value at rank ⌈p·n/100⌉ (nearest rank), so the median of an even count is the lower
    middle value.
15. **Output:** a readable table on stdout by default; with `-json`, the same data as JSON
    with a fixed field order and sorted keys, for the `balance-analyst` agent (day 9).
16. **Worker pool** (D7, T8): seeds run on a bounded pool of goroutines (`GOMAXPROCS`
    workers) with a context for cancellation; results are collected by seed index before
    aggregating. The output with N workers is byte-identical to the output with 1 worker.
    Tested under `-race`.

### D. The acceptance check

17. **Check seeds are held out** (D23): `-check` runs on seeds 100001 … 100000 + `seeds`,
    which tuning and reports never use (they start at `first`, default 1). Both ranges are
    constants in `internal/balance`. Tuning against the check range is a review finding.
18. **The comparison** (D9, D25): for each level, Attentive with delay 1, `minimum` vs
    `reasonable` on the same check seeds. The level passes when all three hold:
    - `reasonable` scores strictly higher on at least 800 of every 1000 seeds (win share
      ≥ 800‰, compared seed by seed);
    - `reasonable`'s median is higher;
    - `reasonable`'s mean is higher.
19. **Output of `-check`** (D20): the report as usual, then one line per level:
    `PASS|FAIL <level>: wins <share>‰, median <r> vs <m>, mean <r> vs <m>`, naming the failed
    conditions on a FAIL. Exit code 1 when any level fails, 2 on a usage or load error, 0
    otherwise.
20. Both sample levels pass `-check` (D13).
21. **`-redact`** (D22): with `-check`, it prints only one line per level, `PASS|FAIL
    <level>` plus the names of any failed conditions. There's no report, no JSON and no
    numbers at all, not even the win share or medians. Without `-check` it's a usage error. Day 9 turns it on automatically for levels loaded from encrypted files, and
    the CI step for real levels uses it, because **CI logs of a public repository are
    public**: distributions and catch counts would reveal the hidden tuning.

### E. Golden files and the engine guard

22. **Level fingerprint** (D21): each golden header gains `level_sha256`, the SHA-256 of the
    loaded `sim.Level` as JSON (sorted keys). The `-update` guard allows rewriting changed
    events when `engine_version` is older than `sim.EngineVersion` **or** the fingerprint
    changed, and refuses otherwise. A header-only refresh stays allowed (spec 0003 D37).
23. **Strict fixture** (D21b): one more golden scenario, `fixture-strict.golden`, uses a level
    written in Go in the test, never loaded from `levels/`. For it the guard ignores the
    fingerprint: changed events always need an `EngineVersion` bump. So every engine change
    that the fixture exercises shows up, whatever the samples do.
24. **CI diff check** (D24): `scripts/check_golden_bump.py <base>` fails when, between the
    base and HEAD, a golden file changed, `EngineVersion` did not change, and any non-test
    `.go` file in `server/internal/sim` changed. So a level retune can't carry an engine
    change. It runs in CI on pull requests against their base, and in `bin/check` against
    `origin/main`. It is tested with throwaway git repositories.

### F. CI, review zones and docs

25. **CI** (D12): a step runs `cmd/balance -check` on both sample levels; `bin/check` mirrors
    it. Day 9 adds the decrypted real levels to the same step, with `-redact`, and only on
    pushes to `main` and same-repository pull requests, never on pull requests from forks
    (D22).
26. **Review zones** (D19): `server/internal/bot` joins `AGENTS.md` "Needs the owner's review"
    and `CODEOWNERS`. Widening `sim-auditor`'s scope to `internal/bot` is drafted exactly in
    the PR description; the owner applies it to `.claude/agents/sim-auditor.md` by hand.
27. **Docs:** `ship-it-game.md` "Balance acceptance" states items 17–18; `AGENTS.md`
    "Commands" gains the balance check; `GLOSSARY.md` gains **Bot policy**, **Balance
    pipelines** and **Check seeds**.

## Out of scope

- The landing replay: day 11. A `bot.Run` already holds what it needs (item 6).
- Designing or searching pipelines (D1, T1).
- Real levels, SOPS and the automatic `-redact`: day 9. The `balance-analyst` agent and
  tuning the real levels: day 9.
- Driving live games with a `Policy`: the interface allows it; nothing uses it yet.

## Acceptance

- Every item holds. Items 1–24 are covered by tests or by CI; items 25–27 by review.
- `sim-auditor` passes on the PR (`internal/sim` changes for the golden guard, and
  `internal/bot` by request until the owner widens its scope).
- `bin/check` passes on the owner's machine, and CI is green on the pull request.
- If a sample was retuned, its before/after table is in the PR and the owner has signed it off.

## Decisions (owner, 2026-12-24)

Recommended answers, all accepted by the owner. D22–D27 came from a review of the plan for
security, AI-first practice and common sense, before the draft.

| # | Decision |
|---|---|
| D1 | The bot plays the run phase only, for a given pipeline |
| D2 | Policies: Idle, and Attentive with a fixed reaction delay |
| D3 | `Policy.Decide(now, events) []Command`; `bot.Play` returns a `Run` (events, command log, result) |
| D4 | Compared pipelines live in the tuning file as `balance_pipelines` (encrypted for real levels) |
| D5 | Report: score mean, median, p10, p90; star shares; mean counts and DORA |
| D6 | Integer statistics; means to one decimal by integer maths |
| D7 | A bounded worker pool; output identical to one worker's |
| D8 | The landing replay is deferred to day 11; `Run` holds what it needs |
| D9 | Acceptance: seed by seed, `reasonable` wins on ≥ 80% of seeds, and has the higher median |
| D10 | `minimum` and `reasonable` required, other names allowed; the loader rejects unrunnable pipelines |
| D11 | The command line of item 12 |
| D12 | `-check` on the samples in CI now, mirrored in `bin/check` |
| D13 | The sample pipelines of item 10; samples retuned if they fail |
| D14 | Attentive's exact reactions (item 4) |
| D15 | `internal/bot` follows the core's determinism rules, enforced by `depguard` and `simrules` |
| D16 | Bot tests: rule tests on tiny levels plus a determinism test; no bot golden files |
| D17 | Nearest-rank percentiles; the lower middle as the median of an even count |
| D18 | `cmd/balance` is thin; the logic is in `internal/balance` |
| D19 | `internal/bot` in the owner-review zones; `sim-auditor`'s scope widened by the owner |
| D20 | `-check` prints the report, then a PASS/FAIL line per level |
| D21 | Golden headers record a level fingerprint; a rewrite is allowed on an engine bump or a level change |
| D21b | Plus a strict golden fixture with a Go-written level |
| D22 | Real levels: `-redact` prints PASS/FAIL only; decryption never on fork pull requests (CI logs are public) |
| D23 | The CI check uses held-out seeds (100001…) that tuning never uses |
| D24 | A CI diff check: golden changes without a bump may not touch non-test core code |
| D25 | Acceptance also requires a higher mean (tail risk) |
| D26 | The report also runs a human-like delay (30 ticks); the check stays at 1 |
| D27 | Level retunes: a before/after table and the owner's sign-off; `-seeds` capped at 100,000 |

### Decided during implementation (owner, 2026-12-25)

Questions from `test-writer`, the API contract, the implementation and the reviews, where the
spec was silent. All accepted as implemented.

| # | Decision |
|---|---|
| D28 | `Play` drops commands stamped after End without logging them; a policy is used for one run only |
| D29 | Attentive decides a tick ahead: a rollback count sees every deploy landed before the rollbacks apply, and none after |
| D30 | With `-json -check` the verdicts go inside the JSON, with no text lines; `-redact` with `-json` is a usage error |
| D31 | Exit 2 also covers run errors (e.g. cancellation); `-h` exits 0 |
| D32 | Bad `Options` (seeds out of range, workers < 1) return an error; `Compare` panics on empty or unequal inputs; Idle's command log is `[]`, not `null`; the deployment-frequency mean covers every seed |
| D33 | Every balance pipeline must contain all the required blocks, so `minimum` is exactly the required blocks; the engine doesn't enforce them (code-review) |
| D34 | Under `-redact`, errors name only the level file; details appear when run locally without it (code-review, D22) |
| D35 | When seeds fail, the error names the lowest failing seed, for any worker count (sim-auditor) |
| D36 | The golden bump check counts `server/go.mod` and `go.sum` as engine changes (sim-auditor) |
| D37 | The strict fixture covers every event kind except `commit_dropped` (its policy always retries); accepted, as sample golden files and rule tests cover drops |
| D38 | Main-session test changes: one expectation narrowed to Idle (spec 0003 D12), one variable renamed for lint; item 24's Python tests and the review-fix tests written by the main session |

## Trade-offs

| # | Trade-off | Why this way |
|---|---|---|
| T1 | The bot plays only the run phase; pipelines are given, not searched | Balance compares known pipelines, so a search would be research with no slot in the plan. Cost: the tool can't find an exploit nobody wrote down. Mitigation: extra named pipelines (e.g. `no-canary`) can probe suspicions |
| T2 | A fixed reaction delay, not a random one | A random delay needs a second source of randomness outside the core, which threatens replay determinism. Cost: the bot is less human. Two fixed delays (1 and 30 ticks) bracket human play well enough for balance |
| T3 | The check uses best play (1 tick) | It is a property of the pipeline, so each pipeline is measured at its best. Human-like numbers are reported, not gated (D26) |
| T4 | The 80% threshold | With 1,000 paired seeds the sampling noise is about ±1.6% (binomial sd √(0.25/1000)), so 80% is a clear advantage, not luck. It is a constant; changing it is a logged decision |
| T5 | `balance_pipelines` in the tuning file | One level in one place, with the answers hidden by the same encryption as the rest of the tuning. Cost: the loader returns more than `sim.Level`. Accepted: the engine never sees them |
| T6 | Integer statistics | Byte-stable output for CI and the agent. Cost: one decimal of precision, plenty for scores in the tens to hundreds |
| T7 | Nearest-rank percentiles | Exact, integer, checkable by hand. Cost: coarser than interpolation, which doesn't matter at n = 1,000 |
| T8 | A worker pool in `cmd/balance` | Real, independent CPU-bound work: an honest use of Go concurrency. The risk, output depending on scheduling, is handled by collecting by seed index and a test that 1 worker equals N workers, under `-race` |
| T9 | No golden files for the bot | A bot run is a sim run plus a command log, and the sim's golden files pin the engine. Rule tests derived from the spec pin the bot's behaviour and say *why* each command is sent, not only *that* it is |
| T10 | Fingerprint, strict fixture and CI diff check, instead of always bumping the engine | `EngineVersion` keeps its meaning (the engine changed), and seasons don't restart for level-only edits. Cost: three mechanisms instead of one; each is small and tested, and together they leave no gap |
| T11 | `sim-auditor`'s scope widened by the owner, by hand | Guardrails are owner-only (ADR 0003): an agent can't widen or narrow its own auditor. Cost: one manual step, drafted exactly in the PR |
| T12 | The bot under the core's determinism rules and in the owner-review zone | Replays and balance depend on it. Cost: more owner review; that is the point, and the code is small |

## Open questions

None. The questions raised while building were answered as D28–D38.
