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
