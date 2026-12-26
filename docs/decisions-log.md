# Ship It! — decisions log

Decisions from the grilling session of 2026-12-12, in the order they were made. "Q" numbers
match the session. Where a later decision changed an earlier one, the row says so.

## Framing

| Q | Decision | Why |
|---|---|---|
| 1 | "AI-first" means **agents build it**. No LLM in the game in v1 | An LLM at runtime would break determinism and cost money for every visitor |
| 2 | CV claim: owner designs, agents implement, owner can explain and defend every line | Interviewers discount "AI wrote it"; the simulation core gets the closest review |
| 3 | Solo, 2 weeks full-time at most | — |
| 4 | Main audience: the hiring engineer | Recruiters forward links; engineers decide |

## Scope and process

| Q | Decision | Why |
|---|---|---|
| 5 | **Hybrid-lite**: build phase + run phase, 2 actions (retry, rollback), 3 levels | Full hybrid doesn't fit in 80 hours; the engine is ready for more events later |
| 6 | Public repo from day 1; one PR per slice, recording where the owner stepped in | The history is a main exhibit |
| 7 | Artifacts: `AGENTS.md`, specs, ADRs, a "how it was built" retrospective including agent failures | Makes the AI-first claim checkable; the failures are the most believable part |
| 8 | Claude Code in one session until the contract is set, then parallel worktrees | Agents working in parallel drift apart before the contract exists |
| 9 | Cut: Rails, Redis/NATS, Prometheus, OTel, testcontainers, Framer Motion, Cloudflare Pages | Timebox; Prometheus is the first stretch goal |

## Game rules and protocol

| Q | Decision | Why |
|---|---|---|
| 10 | The 5 minutes is the whole play-through. Run length is **set per level** (changed by Q34) | The tagline and the round length contradicted each other |
| 11 | WebSocket types: Go structs → TypeScript via `tygo`. Envelope `{type, seq, tick, payload}` | One generator, no drift |
| 12 | Score = deploys − bug and downtime penalties; stars; DORA metrics as the explanation; one global board | Simple and explainable |
| 13 | The server re-simulates finished runs. **Reframed by Q42** as a determinism check in production, not anti-cheat | The server is authoritative, so the live score is already trusted |
| 14 | Landing page = a recorded bot run, labelled as such | No server cost; reuses the replay format |
| 15 | Deploy a walking skeleton on day 1; days 12–14 are an untouchable buffer | Ship every day |

## Architecture and level design

| Q | Decision | Why |
|---|---|---|
| 16 | **Option B**: deterministic single-threaded core, concurrency in the server around it | ADR 0001 |
| 17 | 5 bug types, each caught by specific blocks | Gives the puzzle real choices and precise hints |
| 18 | Levels: Hello Prod, Payments, Black Friday | — |
| 19 | Validator on the server only, about 300 ms after edits stop; errors pinned to a block or connection. Budget rule replaced by Q33 | Rules can't drift between client and server |
| 20 | v1 desktop-only play; mobile is v2 | A graph editor on a phone is a polish trap |
| 21 | Disconnect pauses the game; resume within 30 s from the last `seq` | Trivial with a virtual clock |
| 22 | Nicknames 3–16 characters, banned-word list, rate limits | — |
| 23 | Leaderboard deletes by SQL; a token-protected admin endpoint is a stretch goal | — |
| 24 | Mobile v1 = viewable only (replay, leaderboard, "Play on a desktop") | 0.5 day vs 2.5–3 days for a playable version |
| 25 | Levels: public YAML + **SOPS/age-encrypted tuning** + made-up sample levels | No spoilers in a public repo; the database option has no version history or review |
| 26 | Owner review required for: sim, contract, migrations, CI/deploy, golden files. Agents never touch secrets | — |
| 27 | Update the docs before code; move them into the repo on day 1 | Plans agreed in chat must leave the chat |

## Hosting

| Q | Decision | Why |
|---|---|---|
| 28 | Host on the cv-app VPS as its own Kamal service, `shipit.shchetkov.dev` | ADR 0002; cv-app ADR 0001 already plans for this |
| 29 | MIT licence | — |
| 30 | Keep Postgres, with scheduled backups to R2 | Job-market signal; cv-app ADR 0004 lets services choose their own database |
| 31 | ~~Drain live games on deploy~~ **Replaced by Q41** | Relied on undocumented kamal-proxy behaviour |

## Review round (consistency check)

| Q | Decision | Why |
|---|---|---|
| 32 | **1 real second = 1 game minute**; the round shows as 09:00–10:00 | The block numbers didn't fit a 60-second run |
| 33 | **Runners = slots in use at the same time**; no static budget check | "Runner" meant two different things |
| 34 | Tutorial unscored with a ~25 s run; leaderboard = Payments + Black Friday | The tutorial couldn't fit in 60 s, and skipping it cost points |
| 35 | ~~Games survive deploys by re-simulation from the log~~ **Rejected** | Deploys happen when activity is minimal; not worth half a day |
| 36 | Fixed seed per level per season; best result counts; new season on any balance change | Fair conditions |
| 37 | Small "Under the hood" panel in v1 | About 3 hours; strong for the engineer audience |
| 38 | Server-side Sentry plus `/up` | Same as cv-app; feeds cv-app's services board |
| 39 | No staging in v1 | Memory on a server with no swap |
| 40 | Revised day plan (see ship-it-game.md) | It had no slot for several tasks |
| 41 | Deploys automatic until launch; manual after launch, refused while games run unless forced; clean "server updated" message on shutdown. **Confirmed by the owner on 2026-12-23**; automatic deploys on merge to `main` were turned on once the first manual deploy had worked | Follows from rejecting Q35 |
| 42 | The worker pool re-simulates every finished run as a **determinism check in production**; a mismatch alerts Sentry and becomes a golden test | Gives the pool a real job |
| 43 | When a round ends, the game saves the run to Postgres; the nickname submit attaches to a stored run | Works on any container |

## How agents build it

| Q | Decision | Why |
|---|---|---|
| 44 | Agents: `test-writer`, `sim-auditor`, `doc-keeper` from day 1; `balance-analyst` on day 9. Reviewing, exploring and building use the `code-review` skill, the built-in Explore agent, per-folder `CLAUDE.md` files and main sessions | An agent earns a definition only for different permissions, a different model, or an independent context |
| 45 | One shared `PreToolUse` hook for path rules and protected files; a CI check on agent setting names; a dry run of each agent on day 1 | Claude Code ignores misspelled agent fields without any error |
| 46 | ADR 0003 written now; the agent files are created on day 1 in the repo. Also added: tests first plus a reviewer on every PR, `GLOSSARY.md`, a per-PR log | ADR 0003 |

## Fixes folded in without a separate question

- Rate limits read `CF-Connecting-IP`. IPs are never stored.
- One `bot` package drives both `cmd/balance` and the landing replay.
- Graph meaning: a block waits for all its inputs; a bug is caught if any branch catches it; ~~"before" means on every path~~ (changed by spec 0006 D1: on some path).
- Bug-in-prod model, rollback, flaky jobs, and canary that catches but doesn't also limit damage (see ship-it-game.md).
- Balance acceptance: a bare minimum pipeline must score below a reasonable one.
- Public vs hidden level fields; sample levels when there's no key; CI checks the real levels.
- Integer-only simulation maths; own range maths on the PCG output; Go toolchain pinned.
- Golden-file changes require an `engine_version` bump.
- Backups via a scheduled accessory container, not GitHub's scheduled workflows.
- Review zones enforced by a PR checklist, since a solo owner can't approve their own PRs.
- Frontend event-source interface (live or recorded).
- WebSocket `Origin` check; a separate secret for signing the guest cookie.
- Tick = 100 ms; commands take effect at the next tick.

## Day 1 build decisions (PR #1)

| Decision | Why |
|---|---|
| Shutdown has an 8 s budget inside Kamal's 10 s: close WebSockets with `1001 "server updated"` alongside `srv.Shutdown` (3 s limit), refuse new `/ws` with 503 once closing, count handlers from before the upgrade; if the budget runs out, warn and exit 0 and let the OS close the socket. Spec item 6 clarified. [PR #1](https://github.com/vschetko/ship-it/pull/1) | The library can't interrupt a close in progress (up to 10 s), and `Shutdown` doesn't wait for a goroutine closing sockets |
| The edit-guard hook blocks on any error or malformed input, and runs every check against four readings of the path. Its stated threat model: a guard against accidental edits, not a security boundary. [PR #1](https://github.com/vschetko/ship-it/pull/1) | Patching path edge cases one by one (symlinks, `..`, aliases, letter case) kept opening the next one |
| Each WebSocket message gets one hand-written line in `web/src/protocol/messages.ts` next to the `tygo` output. [PR #1](https://github.com/vschetko/ship-it/pull/1) | `tygo` emits `MessageType` as plain `string`, so TypeScript can't narrow on `type` |
| The Deploy workflow is manual and needs a `production` Environment that doesn't exist yet. [PR #1](https://github.com/vschetko/ship-it/pull/1) | Nothing is deployed until the owner does the pre-deploy steps (tunnel route, Environment secrets, a check that a second Kamal service doesn't restart the shared kamal-proxy) |

## Day 1.5 harness decisions (PR #18, spec 0002)

| Decision | Why |
|---|---|
| Skills (`tdd`, `grilling`) are copied into `.claude/skills/` at a pinned commit, not declared as a plugin. [PR #18](https://github.com/vschetko/ship-it/pull/18) | The repo alone is enough on any machine, and a skill's content can't change under the agents |
| The `main` ruleset has no bypass list, not even the owner. Emergency fixes go through a PR; if CI itself breaks, the owner edits the ruleset on purpose and records it here. [PR #18](https://github.com/vschetko/ship-it/pull/18) | "Agents never push to main" was prose only |
| The ruleset as applied also requires signed commits, which spec item 10 does not list (reported by the owner's merge session; not in the PR). [PR #18](https://github.com/vschetko/ship-it/pull/18) | Reason not recorded |
| Bot Fight Mode stays on. The Deploy workflow checks `/up` over SSH from the server, through kamal-proxy, and passes only on the deployed version. [PR #18](https://github.com/vschetko/ship-it/pull/18) | Cloudflare returned `403` only to GitHub's runners (`200` from the server's datacenter and the owner's Mac); the free plan allows no exceptions, and the setting also protects cv-app |
| The AST determinism check lives in a separate package, `server/internal/simrules`. [PR #18](https://github.com/vschetko/ship-it/pull/18) | A change to `internal/sim` can't quietly weaken its own checks |
| `.env.*` is denied whole in `permissions.deny`, so agents can't `Read` `.env.example`; the hook still lets the main session edit it. [PR #18](https://github.com/vschetko/ship-it/pull/18) | Deny rules beat allow rules and globs can't express the exception; listing names one by one could miss one |
| The external uptime monitor is deferred (issue #19); public reachability is not checked yet. Deploy run 51409363806 (2026-12-23, `c0c97eb`) passed, including the new check of `/up` over SSH through kamal-proxy; the public `/up` also reported `c0c97eb2d131`. [PR #18](https://github.com/vschetko/ship-it/pull/18) | Owner's choice during implementation; Cloudflare Health Checks need the Pro plan |

## Day 2 simulation core decisions (PR #24, spec 0003)

The spec's Decisions section (D1-D40) is the detailed record; only what changes or extends earlier rows is here. [PR #24](https://github.com/vschetko/ship-it/pull/24)

| Decision | Why |
|---|---|
| Amends the day-1 "one injected random source" (ADR 0001): randomness is **one injected seed, from which keyed streams are derived** (commits; one per job attempt by commit, block, attempt). ADR 0001 has an Amendment section (spec D3). | Fairness across pipelines: an outcome depends only on its key, so every player with the same seed gets the same commits and rolls |
| Two slices: 0003 is the core and loader; `bot` and `cmd/balance` are spec 0004 (D1). | Not recorded beyond the spec |
| Golden files were regenerated at `engine_version` 1, not bumped, after review fixes (D40); the `-update` guard also rewrites the header after a bump with unchanged events (D37). Refines the "golden-file changes require a bump" row. | The files are new in this PR and nothing on `main` was produced at v1 |
| `depguard`'s sim-core rule exempts `_test.go` files (D38); `go.yaml.in/yaml/v3` added for strict level loading (D4). | Golden files need file I/O in tests; strict YAML needs the library |
| A command stamped after End makes `Advance` return an error (D35). | The event log must not depend on how `Advance` calls are split |

## Days 3-4 bot and balance decisions (PR #26, spec 0004)

The spec's Decisions (D1-D38) and Trade-offs (T1-T12) are the detailed record; only what changes or extends earlier rows is here. [PR #26](https://github.com/vschetko/ship-it/pull/26)

| Decision | Why |
|---|---|
| Refines the balance acceptance rule: `reasonable` must beat `minimum` on at least 80% of **held-out seeds** (100001 onward; tuning and reports use seeds from 1), with a higher median and a higher mean (D23, D25; spec items 17-18). | Tuning never sees the check seeds, so a level can't pass by being fitted to them; the mean covers tail risk. 80% is about 5 binomial standard deviations clear of chance at 1,000 seeds (T4) |
| Refines "golden-file changes require a bump": golden files may change **without** an `engine_version` bump on a level retune. Guarded by a `level_sha256` fingerprint in each golden header, a strict golden fixture with a Go-written level, and `scripts/check_golden_bump.py` in CI, which counts `server/go.mod` and `go.sum` as engine changes (D21, D21b, D24, D36). | `EngineVersion` keeps its meaning (the engine changed) and seasons don't restart for level-only edits (T10). Three small mechanisms leave no gap |
| `-redact` prints only PASS or FAIL for real levels, covers stderr, and names only the level file in errors; decryption is never on in public CI logs (D22, D34). | CI logs are public |
| `sample-linear` retuned (bug mix style/logic 120/150 to 150/180; penalties style/logic/integration 3/8/12 to 6/16/14); owner signed off on the PR (D27). Check seeds: 699 to 880 per mille. | It failed the check at 699 per mille. Higher penalties make stars harder on this sample; star tuning is day 9 |
| `sim-auditor`'s scope to widen to `server/internal/bot` by the owner, by hand (spec item 26, T11). **Open**, not on `main` yet. | Guardrails are owner-only (ADR 0003); replays and balance depend on the bot (T12) |
| The bot uses fixed reaction delays (1 and 30 ticks), not random ones; the check gates only best play (D26, T2, T3). | A random delay needs a second randomness source outside the core, which threatens replay determinism |

## Days 5-6 run phase decisions (PR #29, spec 0005)

The spec's Decisions (D1-D53) and Trade-offs (T1-T10) are the detailed record; only what changes or extends earlier rows, or ADRs, is here. [PR #29](https://github.com/vschetko/ship-it/pull/29)

| Decision | Why |
|---|---|
| Changes ADR 0002's 30 s ping: the server pings every 5 s with a 3 s pong timeout, and the client treats 3 s of silence as a drop and resumes (D51). [PR #29](https://github.com/vschetko/ship-it/pull/29) | A silent drop pauses the game within about 8 s, not up to 60 s; the cost is about 12 small frames a minute per connection |
| Refines Q21 and ADR 0001's backpressure: `seq` counts per run, the game keeps the run's whole message log, and a slow client is closed (4001) and resumes from `seq`, with no snapshots (D5, T1, T2). [PR #29](https://github.com/vschetko/ship-it/pull/29) | One code path and one test suite; a run's log is a few hundred KB at most |
| An unreachable run (unknown, abandoned, freed, another session's, or `after` too far) is upgraded and closed with 4410, not answered with HTTP 410 (D30). [PR #29](https://github.com/vschetko/ship-it/pull/29) | Browsers can't read a handshake status, and one answer reveals nothing about which ids exist (T5) |
| Before day 10's rate limits: 128-bit run ids bound to a signed guest cookie; one active run per session, 3 per IP (IPv6 by /64), 200 per server; 20 commands a second per connection (D4, D8, D18, D26, D45). [PR #29](https://github.com/vschetko/ship-it/pull/29) | Without a per-IP cap, one script can hold all 200 slots; players behind one IP share 3 (T6) |
| REST is contract-first from this slice: `api/openapi.yaml`, `oapi-codegen`, `openapi-typescript` and `openapi-fetch`, with a CI drift check; request validation is hand-written (D3, D42). [PR #29](https://github.com/vschetko/ship-it/pull/29) | Contracts first (ADR 0003); hand-written validation avoids a heavy dependency tree, at the cost of matching each schema change by hand |
| The level seed is a `seed:` field in the public level YAML, loaded beside `sim.Level`; both samples use 1 (D7, D41). [PR #29](https://github.com/vschetko/ship-it/pull/29) | Golden fingerprints hash `sim.Level`, so they don't change |
| The live score comes from the server through a read-only `sim.Game.Score()`, sent on every `tick` (D29). [PR #29](https://github.com/vschetko/ship-it/pull/29) | The client can't compute it without hidden tuning |
| The wire carries a commit's bug type only on `commit_rejected`, `incident_started` and `incident_resolved` (D50). [PR #29](https://github.com/vschetko/ship-it/pull/29) | Those are the moments the game reveals it |
| `internal/game` stays outside the owner-review zone; `code-review` runs at high effort (D24, T10). [PR #29](https://github.com/vschetko/ship-it/pull/29) | Review zones guard contracts, determinism and guardrails; concurrency is guarded by `-race`, owned goroutines and stricter review |
| `SESSION_SECRET` comes from the GitHub "production" Environment through the Deploy workflow; the tracked `.kamal/secrets` references it by name, never by value (D25, D49). [PR #29](https://github.com/vschetko/ship-it/pull/29) | Production refuses to start without it, and the file is in git |
| On a deploy, the client shows ADR 0002's "Server updated — this run won't count" for close 1001 with the reason "server updated", instead of reconnecting into 4410 and "This run is gone"; any other 1001 still reconnects (spec 0005 D52, owner, 2026-12-25). [PR #32](https://github.com/vschetko/ship-it/pull/32) | ADR 0002 promises the message; the reason text tells a server shutdown from a proxy's 1001, so a still-live run isn't given up |
| On a real deploy, kamal-proxy drops the sockets before the 1001 can be sent, so each server process names itself with a random instance id: `run_started` carries it, and every 4410 close names the current one. A 4410 from another instance means "Server updated" (spec 0005 D53, owner, 2026-12-25; changes ADR 0002, Amendment 2). [PR #32](https://github.com/vschetko/ship-it/pull/32) | The only party that can say it after the proxy cuts the socket is the new server; the reason is the same for every run id, so it reveals nothing about which exist (D30). Cost: a crash restart also says "Server updated"; restart timing becomes public (deploys already are, through `/up`); one more field in the contract |
| TanStack Query and Tailwind stay in the planned stack, marked "not adopted yet": spec 0005 calls `openapi-fetch` directly and uses plain CSS (D9) (owner, 2026-12-25). | Decide when a slice needs caching or more styling |

## Days 7-8 pipeline editor decisions (PR #38, spec 0006)

The spec's Decisions (D1-D34) and Trade-offs (T1-T4) are the detailed record; only what changes or extends earlier rows, or ADRs, is here. [PR #38](https://github.com/vschetko/ship-it/pull/38)

| Decision | Why |
|---|---|
| Changes the design doc's graph meaning: "A comes before B" means A lies on **some** path to B, not every path, so tests may run beside Build and no rule about Build's position is left (spec 0006 D1). [PR #38](https://github.com/vschetko/ship-it/pull/38) | A block waits for all its inputs, so some path is enough. It matches the engine and real CI, and gives levels more valid solutions; the cost is a simpler validator to show off (T1) |
| Defers Q8's parallel worktrees: the editor slice was one spec, one PR, one session, with no parallel worktrees yet (D2). [PR #38](https://github.com/vschetko/ship-it/pull/38) | A validator without an editor isn't a vertical slice |
| Extends Q19: one validator, `internal/pipeline`, serves `POST /api/levels/{id}/validate`, `POST /api/runs` and the level loader, and is tested against `sim.New`. An invalid pipeline gets 422 with the same errors, replacing spec 0005's `sim.New`-only check (D5, D19). [PR #38](https://github.com/vschetko/ship-it/pull/38) | The editor can't disagree with the server and nobody can skip the rules; the core stays safe on its own (T3). Cost: every check is a round trip (T2) |
| The validate endpoint has no rate limit until day 10 and counts towards no limit (D3; spec item 9). [PR #38](https://github.com/vschetko/ship-it/pull/38) | Each check is tiny: at most 7 blocks and 64 connections |
| Refines spec 0004's rule that `minimum` uses only required blocks: a level that doesn't require both Build and Prod deploy can't load, because its `minimum` pipeline breaks a validator rule. There is no separate check (D28). [PR #38](https://github.com/vschetko/ship-it/pull/38) | Follows from the loader applying the validator to every balance pipeline (D5) |
| Playwright tests no longer wait for the Playwright MCP (spec 0005 ruled them out until then): one Chromium test against the real server runs in its own CI job and in `bin/check` (`--fast` skips it). The MCP server stays in issue #8 (D13, D23). [PR #38](https://github.com/vschetko/ship-it/pull/38) | jsdom can't really drag and drop, and dragging is the slice's main interaction; the cost is slower CI and `bin/check` (T4) |
| `internal/pipeline` stays outside the owner-review zone; `code-review` runs at high effort (D22). [PR #38](https://github.com/vschetko/ship-it/pull/38) | Same reasoning as `internal/game` (spec 0005 D24), plus the randomised test against `sim.New` |
| TanStack Query and Tailwind stay "not adopted yet" after the editor slice; of the UI libraries only `@xyflow/react` is added (D12). `@playwright/test` is added for development. Both are pinned. [PR #38](https://github.com/vschetko/ship-it/pull/38) | React Flow saves writing graph UI; jsdom can't drag |

## Day-1 checks

| Check | Result |
|---|---|
| `tygo` and typed message unions | **Done (2026-12-13).** Generics work (`Envelope<T>`), but `MessageType` comes out as plain `string`, so TypeScript can't narrow on `type`. Fallback in use: one hand-written line per message in `web/src/protocol/messages.ts`. |
| `depguard` rules for `internal/sim` | **Done.** Prefix matching meant `math` blocked `math/rand/v2`; fixed with exact matches (`math$`, `math/rand$`). No linter reports `go` statements or floats, so a day-2 AST test checks those (ADR 0001 corrected). |
| Shutdown in the real container | **Done.** `docker stop` → client got `1001 "server updated"`, and the container stopped in about 0.4 s. |
| kamal-proxy and WebSockets | **Done (2026-12-23, spec 0002).** A WebSocket through Cloudflare, the tunnel and kamal-proxy stayed open through 150 s idle with `response_timeout: 30`, still echoed (`seq` 2) afterwards, then closed normally with `1000`. A foreign `Origin` got `403`. `response_timeout` needs no change. |
| Cloudflare's WebSocket idle timeout | **Done (2026-12-23, spec 0002).** The same connection held through Cloudflare for 150 s with no game messages, longer than the reported ~100 s, with the server's 30 s ping in place. Nothing to change. |
| Agents and the hook in a live session | **Done (2026-12-23, spec 0002 item 16).** In a session started in the repo: `test-writer` on a throwaway spec wrote one red test file only, and `git status` showed only that test path; `sim-auditor` on a throwaway diff found the planted violation (map order leaking into a returned slice, which lint and `simrules` miss) and returned FAIL; `doc-keeper` wrote the first `docs/pr-log.md` entry (PR #1), touching only its two log files. The hook blocked a main-session `Write` to `levels/dryrun.enc.yaml` (protected). Lessons: run agents one at a time, because `sim-auditor` saw `doc-keeper`'s parallel edits in its own `git status` check and rightly flagged them; `test-writer` ran without error while its skill `mattpocock-skills:tdd` was not installed, so a missing skill fails silently (item 2's check). |
