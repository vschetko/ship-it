# Spec 0002 — Harness hardening (day 1.5)

- **Status:** Draft, awaiting the owner's approval
- **Slice:** day 1.5, before the simulation core (days 2–4)
- **Related:** ADR 0001, ADR 0002, ADR 0003; [decisions-log.md](../decisions-log.md) "Day-1
  checks"; audit of the AI-first setup on 2026-12-23 (GitHub issues labelled `harness`)

## Goal

Make the AI-first harness **reproducible** on any machine, **fail closed**, and **enforced by
tools** rather than prose (ADR 0003, principle 5), and close day 1's open checks, before the
simulation core starts. The core is where the rules matter most, so they must hold from its
first commit.

Items marked **(owner)** change files or settings that `AGENTS.md` reserves for the owner
(`.claude/settings.json`, `.claude/hooks/`, GitHub settings). For those, an agent may draft
the exact change in the PR description; the owner applies it by hand.

## Why (findings of the 2026-12-23 audit)

- `test-writer` loads `mattpocock-skills:tdd`, and ADR 0003 step 1 uses a `grilling` skill.
  Neither is declared in the repo, and neither was installed on the owner's new machine.
- On a machine whose `python3` is 3.9, the edit guard crashed while loading (`str | None`
  syntax). Claude Code treats a crashed hook as non-blocking, so every edit was allowed: the
  hook fails **open**, despite its own "any doubt blocks" rule.
- The guard covers Edit/Write/NotebookEdit only. Shell commands can read secrets or push
  to `main`; the only check is the post-agent `git status` (ADR 0003).
- `main` has no branch protection or ruleset. "Agents never push to main" is prose only.
- Dependabot is off. Actions are pinned to SHAs, but nothing will update the pins.
- Day-1 checks are still open (decisions-log rows "kamal-proxy and WebSockets", "Cloudflare's
  WebSocket idle timeout", "Agents and the hook in a live session"), `docs/pr-log.md` has no
  entries, and the first Deploy run failed its last step (HTTP 403 from Cloudflare).
- No linter catches `go` statements or floats in `internal/sim` (day-1 check); the AST test
  planned for day 2 should exist before any simulation code does.

## Behaviour

### A. Reproducible harness

1. **(owner)** Every skill an agent or the slice steps use is available from the repo
   alone: either declared in `.claude/settings.json` (`extraKnownMarketplaces` and
   `enabledPlugins`) or copied into `.claude/skills/`. Covers the `tdd` skill (`test-writer`)
   and the `grilling` skill (ADR 0003 step 1). *Open question 1.*
2. `scripts/check_agent_frontmatter.py` also fails when an agent's `skills:` entry is
   neither declared in `.claude/settings.json` nor present in `.claude/skills/`.
3. `.node-version` contains `24`, matching CI. `AGENTS.md` gains a short "Prerequisites"
   list: Go per `go.mod`, Node 24, Python ≥ 3.10, Docker, and the CI-pinned versions of
   `golangci-lint` and `tygo`.
4. `bin/check` runs every check CI runs, in CI's order, and stops at the first failure with
   the failing step's name:
   Go vet, `golangci-lint`, `go test -race`, the `tygo` drift check, web lint, typecheck,
   tests and build, the hook tests, and the agent-settings check.
   It first checks tool versions (Python ≥ 3.10, Node 24, `golangci-lint` and `tygo` as
   pinned in CI) and says what to install when one is wrong. `bin/check --fast` skips the
   web build and the race detector, for quick loops.
5. `AGENTS.md` slice step 5 ("self-check") and the "Commands" table point to `bin/check`.
   `ci.yml` and `bin/check` each carry a comment naming the other, so a new check lands in
   both.

### B. Guardrails fail closed

6. **(owner)** The hook command in `.claude/settings.json` blocks (exit code 2) whenever the
   guard doesn't exit cleanly: Python missing, Python too old, or an exception while
   loading. The message to the agent names the cause.
7. A test runs the hook command exactly as written in `.claude/settings.json`, with a stub
   `python3` first on `PATH` that exits with code 1, and expects exit code 2. A second test
   uses a stub that prints a Python 3.9 version, and expects the same.
8. **(owner)** `.claude/settings.json` gains `permissions.deny` rules covering:
   - reading secrets: `.env*` (except `.env.example`), `.kamal/secrets*`, `*.enc.yaml`, age keys;
   - owner-only actions: pushing to `main`, force pushes, `gh pr merge`, `gh workflow run`,
     and `kamal` commands.
   `AGENTS.md` "Off-limits" mentions these rules as one layer of several, beside the hook,
   the `git status` check and the `main` ruleset (item 10).
9. `scripts/check_agent_frontmatter.py` (or a sibling script run in the same CI job) fails
   when any rule from item 8 is missing from `.claude/settings.json`, so removing a guard
   shows up in CI.

### C. Enforcement on GitHub (owner, in GitHub settings)

10. A ruleset on `main`:
    - changes only through a pull request, with 0 required approvals, since the owner works solo;
    - the `server`, `web`, `image` and `agents` checks must pass;
    - no force pushes and no deletion.

    *Open question 2* covers whether the owner can bypass it.
11. `.github/dependabot.yml`: weekly grouped updates for `github-actions` (root), `gomod`
    (`server/`) and `npm` (`web/`). Dependabot security updates are switched on. Dependabot
    PRs go through the normal owner review; Actions updates are in the CI/deploy zone.
12. `.github/CODEOWNERS` assigns the owner-review zones in `AGENTS.md` to `@vschetko`, as
    `ship-it-game.md` promised.
13. "Automatically delete head branches" is switched on.

### D. Day-1 checks closed

14. ADR 0002 "To check on day 1" and the decisions-log rows "kamal-proxy and WebSockets" and
    "Cloudflare's WebSocket idle timeout" record the result of 2026-12-23:
    - a WebSocket through Cloudflare, the tunnel and kamal-proxy stayed open through 150 s
      idle, with `response_timeout: 30`, and still echoed (`seq` 2) afterwards;
    - it then closed normally with code `1000`;
    - a handshake with a foreign `Origin` got `403`.

    So `response_timeout` needs no change.
15. The Deploy workflow's last step passes. Its 403 comes from Cloudflare, not the app: the
    same URL answers `200` from outside GitHub. The fix depends on what Cloudflare's
    Security Events show (*open question 3*). Whatever the fix, the check must still prove
    the new version is live.
16. Dry runs in a session started inside the repo (ADR 0003), each followed by
    `git status --short` showing only that agent's allowed paths:
    - `test-writer`: on a throwaway spec, it writes failing tests only;
    - `sim-auditor`: on a throwaway diff with a known violation, it reports that violation;
    - `doc-keeper`: on PR #1, it writes the first `docs/pr-log.md` entry.

    The results replace the decisions-log row "Agents and the hook in a live session". Also
    try one edit the hook must block, and record that it was blocked.
17. A Go test enforces the determinism rules that lint can't (day-1 check, ADR 0001): it
    parses every non-test file under `server/internal/sim` and fails on:
    - a `go` statement;
    - a `float32`/`float64` type or a floating-point literal;
    - a channel type or a `select` statement.

    It is proven with fixture files in `testdata/` that contain each violation. It passes
    while `internal/sim` doesn't exist yet. *Open question 4* covers where it lives.

### E. Making the process measurable

18. `AGENTS.md` defines commit trailers:
    - `Agent: <test-writer|sim-auditor|doc-keeper|main-session>` on every agent-made commit;
    - `Owner-edited: yes` when the owner changed the agent's work before committing.

    This makes "agent-written vs rewritten" countable from `git log` for the retrospective.
19. The PR template and the `pr-log` template add **Session cost**, taken from Claude Code's
    `/cost` at the end of the slice, or "not recorded".
20. `docs/specs/TEMPLATE.md`, following this spec's shape: status, slice, related, goal,
    numbered behaviour items, out of scope, acceptance, open questions. The template
    states that every numbered item that is code maps to at least one test, so
    `test-writer` can trace its tests to items.

## Out of scope

Tracked as GitHub issues instead:
- the slice workflow as a project skill or command;
- AI review of PRs in CI;
- MCP servers (Playwright, Postgres);
- starting `docs/architecture.md` and `docs/how-it-was-built.md`;
- the per-slice backlog for days 2–14.

No game code.

## Acceptance

- Every item holds. Items 2, 4, 7, 9 and 17 are covered by tests or by CI.
- The owner items (1, 6, 8, 10–13) are done, and each is recorded in the PR's owner checklist.
- `bin/check` passes on the owner's machine, and CI is green on the pull request.
- The decisions log has no open "Day-1 checks" rows left.

## Open questions (owner)

1. **Skills:** declare the plugin marketplace in `.claude/settings.json`, or copy the two
   skills into `.claude/skills/`? Copying pins their content, which suits a reproducible
   portfolio repo. Declaring keeps them updated.
2. **Ruleset bypass:** may the owner bypass the `main` ruleset in an emergency, or not even
   the owner?
3. **Deploy health check:** which Cloudflare feature blocks GitHub's runners (Security →
   Events, host `shipit.shchetkov.dev`, around 16:51 UTC on 2026-12-23)? If it's a WAF or
   managed rule, add a skip rule for `/up` on this host. If it's Bot Fight Mode (no
   exceptions on the free plan), check `/up` over SSH through kamal-proxy, plus a public
   check from elsewhere.
4. **Where the AST test lives:** in `server/internal/sim` itself (an `ast_rules_test.go`
   that inspects its own package), or in a separate `server/internal/simrules`?
