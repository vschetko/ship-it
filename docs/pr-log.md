# PR log

One entry per merged slice, newest first. `doc-keeper` appends entries; numbers come from
the PR, and "not recorded" replaces any number the PR doesn't give. These entries feed
`docs/how-it-was-built.md`.

## Template

```markdown
### #<PR> — <slice title> (<merge date>)

- **Spec:** docs/specs/<file>
- **Agents used:** <agent → what it did / caught>
- **Agent-written vs rewritten:** <share or "not recorded">
- **Owner interventions:** <where the owner stepped in, and why>
- **Rejected attempts:** <what was thrown away, and why>
- **Time:** <hours or "not recorded">
- **Session cost:** <from `/cost` at the end of the slice, or "not recorded">
- **Lessons:** <one or two lines>
```

## Entries

### #38 — Spec 0006: pipeline editor and validator, days 7-8 (2026-12-26)

- **Spec:** docs/specs/0006-pipeline-editor.md
- **Agents used:** `test-writer`, twice (server, then web): the red tests, and the spec questions that became D28-D34. `code-review` at high effort found 3 real bugs, each reproduced by a failing test and fixed (f831d64): a refused start could leave the editor on "Checking…"; a drag let go over its palette button still placed the block; Ctrl+click on a Mac left a block stuck to the cursor. The main session wrote the spec, the implementation, the CI job and the docs, and a few of the tests. The review ran before two later commits (db7b64f, D32-D34, and the review fixes), which were tested but not reviewed again. `sim-auditor` was not needed: `internal/sim`, the bot and golden files are unchanged.
- **Agent-written vs rewritten:** the PR says all agent-written; no share recorded. Changes to existing tests: wording only in three tests (D31); `fixtures/pipelines.test.ts` deleted with its source, and the `App.test.tsx` test that started a run from the fixture (`EditorRun.test.tsx` covers starting a run).
- **Owner interventions:** settled D1-D34 in the grilling session and its follow-ups, accepting the recommended answers; approved the spec and contract before the tests; closed #30 (npm updates, D25).
- **Rejected attempts:** none
- **Time:** not recorded
- **Session cost:** not recorded
- **Lessons:** all three review bugs were in how gestures and timing interact, which neither the red tests nor the browser journey covered. Screenshots of the running editor showed layout faults no test could (icon-less zoom buttons, Tidy up pushing blocks out of view). React Flow 13 had replaced its change helpers, so the agent had to read the installed types rather than rely on memory. CI passed all 5 checks before the merge, including the first run of the new `browser` job. The Claude review job in CI didn't start: the PR's 4,929 changed lines are over its 1,500-line limit, so full slices need the local `code-review`. The PR says that requiring `browser` before merging means adding it to the `main` ruleset by hand; whether that was done is not recorded. Known limit: blocks can't be connected by keyboard alone (D7).

### #32 — Spec 0005 D52-D53: tell players a deploy ended their run, follow-up to #29 (2026-12-25)

- **Spec:** docs/specs/0005-run-phase.md (D52, D53)
- **Agents used:** main session only, tests written first and failing before each fix. `code-review` at high effort, twice. Round 1 found that D52's 1001 never reaches players on a real deploy: kamal-proxy's `Target.Drain` cancels upgraded connections at once, with no close frame. The main session confirmed this in kamal-proxy's source before acting, then fixed it (D53). Round 2 found one nit (the instance id is public), accepted and recorded in D53.
- **Agent-written vs rewritten:** not recorded
- **Owner interventions:** chose a client fix over dropping ADR 0002's "Server updated" promise; after the proxy gap, chose the instance-id design (which amends ADR 0002, Amendment 2) over dropping the promise or deferring the fix.
- **Rejected attempts:** handling only the 1001 "server updated" close (D52, c4fc5c2) did not work through kamal-proxy; the path stays for setups without the proxy.
- **Time:** not recorded
- **Session cost:** not recorded
- **Lessons:** not recorded in the PR. The deploy after the merge succeeded: `/up` showed `3c29ace9ca81` (reported by the session that launched `doc-keeper`, not in the PR). The mid-run deploy check in the browser (a run open while the merge deploys should end with "Server updated — this run won't count.") has not been reported yet.

### #29 — Spec 0005: run phase over WebSocket, run view and resume, days 5-6 (2026-12-25)

- **Spec:** docs/specs/0005-run-phase.md
- **Agents used:** `test-writer` wrote the red tests for items 1-38 before the implementation (54 files, about 3,500 lines). The main session wrote the implementation, the docs and the CI steps. `sim-auditor` returned PASS (no determinism or ADR 0001 violations), with a note for day 10: a persisted `game.Record` should carry `sim.EngineVersion` and the level fingerprint. `code-review` at high effort (D24) found 2 bugs, both fixed in 79a17cc: a command arriving as the game ended the connection cancelled the writer mid-drain (1006 instead of 1000 or 4002, last tick possibly lost); a dropped commit left stale Retry buttons in its other blocks. A second `code-review`, run by the owner in another session, found 8 more (D44-D51); the main session confirmed each against the code and fixed it test-first (ce44ab6, a03155e).
- **Agent-written vs rewritten:** the PR says all agent-written; no share recorded. Main-session changes to tests: 4410 instead of HTTP 410 (D30), plus a non-numeric `after` case and a 4410 case in the live source; a fake-clock ordering test that selected on the expected channel twice (a random pick); the reducer drop test now checks another block too. One commit after the PR description's list is the owner's: 4be4395, `.kamal/secrets` (`Owner-edited: yes`).
- **Owner interventions:** the grilling answers (D1-D28, T1-T10) and approval of the spec with its contract; D29 (live score) after approval, before the red tests; D30 (4410, not HTTP 410) before implementation; D31-D43 accepted as implemented; ran the second code review; decided D50 (which events carry the bug type) and D51 (drop detection and client watchdog); spotted that `.kamal/secrets` is tracked, so it must reference the secret and never hold it, which corrected the main session's first owner steps; committed that file themselves (signed).
- **Rejected attempts:** serving the frontend at `GET /` (conflicted with the method-less `/api/` mux pattern; now `/` with a method check); a pong timeout equal to the ping interval (flaky under `-race`; now at least 1 s and separate from the interval).
- **Time:** not recorded
- **Session cost:** not recorded
- **Lessons:** not recorded in the PR. The second review found 8 bugs after the first review's 2 were fixed. The deploy after the merge succeeded: the public `/up` showed `6125cee59910` (reported by the session that launched `doc-keeper`, not in the PR). The owner then played a run on the live site, through Cloudflare, and it worked.

### #26 — Spec 0004: bot and balance tool, days 3-4 (2026-12-25)

- **Spec:** docs/specs/0004-bot-and-balance.md
- **Agents used:** `grilling` skill: 21 questions in 3 rounds, plus 6 (Q22-Q27) from a review of the plan for security, AI-first practice and common sense. `test-writer` wrote the red tests for items 1-23 against an API contract the main session fixed first (about 2,400 lines, 9 questions); the machine slept twice so it was resumed twice, and it ran `git stash` once by mistake and dropped the stash at once (nothing lost, checked). The main session wrote item 24's Python tests (test-writer's paths cover only Go tests and testdata), the implementation and the `sample-linear` retune. `code-review` (medium) gave 2 findings, both fixed: balance pipelines could leave out required blocks (D33); `-redact` didn't cover stderr (D34). `sim-auditor` returned PASS at 0063824 with 2 low findings, both fixed in 46db2aa: errors from the pool depended on scheduling (D35); a `go.mod` toolchain bump could ride along with a retune (D36).
- **Agent-written vs rewritten:** the PR says the code is agent-written. Main-session changes to `test-writer`'s tests: one expectation narrowed to Idle (spec 0003 D12) and a variable named `min` renamed for lint. New main-session tests for the review fixes: 2 loader fixtures, the redacted-stderr test, the lowest-failing-seed test, the toolchain case in the bump check. No share recorded.
- **Owner interventions:** the grilling answers and the plan review (D1-D27, T1-T12); approval of the spec (2026-12-24); D28-D38 accepted as implemented (2026-12-25); sign-off on the `sample-linear` retune on the PR. Still open: widen `sim-auditor`'s scope to `internal/bot` by hand (spec item 26, T11). Three lines in `.claude/agents/sim-auditor.md`: line 3 description, line 64 `git diff` paths, line 66 lint and test paths. It is not on `main` yet.
- **Rejected attempts:** tuning against the check seeds (never done; a throwaway probe used report seeds 1-1000 only and was deleted); the first draft of `Score`'s cancellation check (needlessly convoluted).
- **Time:** not recorded
- **Session cost:** not recorded
- **Lessons:** not recorded in the PR. The retune: `sample-linear` failed the check at 699 per mille on the check seeds (seeds 100001-101000), tuned on report seeds 1-1000 only: bug mix style/logic 120/150 to 150/180, penalties style/logic/integration 3/8/12 to 6/16/14. After: 880 per mille on check seeds (873 on report seeds), median 36 vs 14, mean 34.9 vs 13.0. `sample-parallel` unchanged (836 per mille). Trade-off: stars on this sample are harder to earn (reasonable 0-star share 208 to 378 per mille); stars gate nothing on samples, star tuning is day 9.

### #24 — Spec 0003: simulation core, day 2 (2026-12-24)

- **Spec:** docs/specs/0003-simulation-core.md
- **Agents used:** `grilling` skill gave 30 decisions in 4 rounds. `test-writer` wrote the red tests for items 3-36 against an API contract the main session fixed first (32 files, about 2,100 lines); it raised 9 spec questions, 6 of which needed decisions (D32-D34, D37). The main session wrote the engine, loader, samples, CI steps and docs. `code-review` (medium) gave 2 findings, both fixed: phase 2 didn't follow the spec's (kind, sequence id) order; commands after End were emitted after `run_ended`. `sim-auditor` returned FAIL, then PASS at 82960dd after fixes: F1 the event log depended on how `Advance` calls were split; F2 exported mutable order slices; F3 shared level and result maps; F4 job-key fields could overflow. Its PASS note: determinism test passes (0.61 s), also with `GOMAXPROCS=1`; 119 tests pass under `-race` on sim, level and simrules; lint clean.
- **Agent-written vs rewritten:** the PR says all agent-written. Main-session changes to `test-writer`'s tests: one guard case (D37) and one condition simplified for staticcheck.
- **Owner interventions:** the 30 grilling answers, approval of the spec (with 4 extra details), and D31-D40 (2026-12-24, all accepted as implemented).
- **Rejected attempts:** the first sample levels (so overloaded that `sample-parallel` never deployed in an hour); a purely scheduling-order phase 2; bumping `engine_version` for golden files never merged (D40).
- **Time:** not recorded
- **Session cost:** not recorded
- **Lessons:** not recorded in the PR. The review and audit caught order and aliasing bugs (F1-F4, phase 2) that the red tests did not.

### #18 — Spec 0002: harness hardening, day 1.5 (2026-12-23)

- **Spec:** docs/specs/0002-harness-hardening.md
- **Agents used:** `test-writer` wrote the red tests for item 17 (`simrules_test.go` and fixtures); the main session wrote the Python tests for items 2, 4, 7 and 9, because test-writer's edit allowlist covers Go and web test paths only. `code-review` (medium) gave 2 findings, both fixed: `simrules` missed inferred floats and channels (`x := r.Float64()`, `<-events.Stream()`), sends and receives, and complex types (it now type-checks each package, and a type error fails the check); the skills parser missed list items at column 0. Dry runs (item 16): `test-writer` wrote red tests only; `sim-auditor` caught a planted map-order leak that lint and `simrules` both miss, and returned FAIL; `doc-keeper` wrote the first entry in this log (PR #1). Each `git status` showed only that agent's paths, and the hook blocked a main-session `Write` to `levels/dryrun.enc.yaml`.
- **Agent-written vs rewritten:** the PR says all agent-written; no share recorded. Commit trailers (`Agent:`) start from here (item 18).
- **Owner interventions:** answered the four open questions in the spec (skills copied not a plugin; no bypass on the `main` ruleset; deploy check over SSH; `simrules` as a separate package). During implementation: decision 5 (`.env.*` denied whole, so agents can't `Read` `.env.example`) and decision 6 (uptime monitor deferred, issue #19). Applied by hand: items 1, 6 and 8 (skills, fail-closed hook, deny rules) and the `main` ruleset (item 10, merged after the ruleset was in place). The ruleset as applied also requires signed commits, which item 10 does not list (from the merge session, not the PR). Items 11, 12, 13: done (Dependabot security updates on, CODEOWNERS merged, head branches auto-deleted; checked through GitHub's API before the merge). Item 15: Deploy run 51409363806 (2026-12-23, `c0c97eb`) passed, including the new check of `/up` over SSH through kamal-proxy; the public `/up` also reported `c0c97eb2d131`.
- **Rejected attempts:** declaring the skills as a plugin (owner chose pinned copies); a Cloudflare skip rule for `/up` (not possible with Bot Fight Mode on the free plan); a purely syntactic `simrules` (the review showed it misses inferred types); Cloudflare Health Checks for the monitor (need the Pro plan).
- **Time:** not recorded
- **Session cost:** not recorded
- **Lessons:** a missing skill fails silently (`test-writer` ran without error while `mattpocock-skills:tdd` was not installed), so CI now checks skills against `.claude/skills/`. Run agents one at a time: `sim-auditor` saw `doc-keeper`'s parallel edits. The determinism test passes vacuously while `internal/sim` has no test files (flagged for day 2).

### #1 — Day 1: walking skeleton, repo memory and agent guardrails (2026-12-23)

- **Spec:** docs/specs/0001-walking-skeleton.md
- **Agents used:** none in their own sessions (the agents and the hook only load in a session started inside the repo; dry runs come after merge, ADR 0003). The main session wrote the code. The `code-review` skill ran 9 rounds (one at high effort on the whole branch, then medium on each fix commit; round 9 found nothing). It caught: a shutdown race (WebSocket close in a goroutine that `Shutdown` doesn't wait for); a hook that allowed edits on unexpected errors; a close with no deadline; late handshakes cut instead of getting `1001`; and edit-guard path tricks (symlinks, `link/..`, trailing `/`, aliases, letter case) in rounds 2-8.
- **Agent-written vs rewritten:** not recorded
- **Owner interventions:** set the effort levels (medium for writing code, at least medium for review) and the agent design rules (one role, allowed list, rules, no-go list, turn cap).
- **Rejected attempts:** (1) a `depguard` rule denying `math`, which also blocked `math/rand/v2`; (2) a flaky ping test (the client didn't read, so pongs never came back); (3) `CloseNow` to force-close, which the library ignores once a `Close` is in progress; (4) case-insensitive project matching, which made a different-case folder count as the project on Linux.
- **Time:** not recorded
- **Session cost:** not recorded
- **Lessons:** each fix to the edit guard's path handling opened the next edge case, until the design changed from patching cases to checking every reading of a path; the hook now states its threat model (a guard against accidental edits, not a security boundary). Day-1 checks: `tygo` can't produce narrowable message types, `depguard` needs exact matches, and no linter reports `go` statements or floats.
