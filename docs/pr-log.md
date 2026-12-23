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

### #1 — Day 1: walking skeleton, repo memory and agent guardrails (2026-12-23)

- **Spec:** docs/specs/0001-walking-skeleton.md
- **Agents used:** none in their own sessions (the agents and the hook only load in a session started inside the repo; dry runs come after merge, ADR 0003). The main session wrote the code. The `code-review` skill ran 9 rounds (one at high effort on the whole branch, then medium on each fix commit; round 9 found nothing). It caught: a shutdown race (WebSocket close in a goroutine that `Shutdown` doesn't wait for); a hook that allowed edits on unexpected errors; a close with no deadline; late handshakes cut instead of getting `1001`; and edit-guard path tricks (symlinks, `link/..`, trailing `/`, aliases, letter case) in rounds 2-8.
- **Agent-written vs rewritten:** not recorded
- **Owner interventions:** set the effort levels (medium for writing code, at least medium for review) and the agent design rules (one role, allowed list, rules, no-go list, turn cap).
- **Rejected attempts:** (1) a `depguard` rule denying `math`, which also blocked `math/rand/v2`; (2) a flaky ping test (the client didn't read, so pongs never came back); (3) `CloseNow` to force-close, which the library ignores once a `Close` is in progress; (4) case-insensitive project matching, which made a different-case folder count as the project on Linux.
- **Time:** not recorded
- **Session cost:** not recorded
- **Lessons:** each fix to the edit guard's path handling opened the next edge case, until the design changed from patching cases to checking every reading of a path; the hook now states its threat model (a guard against accidental edits, not a security boundary). Day-1 checks: `tygo` can't produce narrowable message types, `depguard` needs exact matches, and no linter reports `go` statements or floats.
