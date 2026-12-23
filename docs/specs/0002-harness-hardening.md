# Spec 0002 — Harness hardening (day 1.5)

- **Status:** Approved (owner, 2026-12-23)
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

1. **(owner)** Every skill an agent or the slice steps use is **copied into
   `.claude/skills/`** (owner's answer to open question 1), so the repo alone is enough on
   any machine and the skills' content can't change under the agents:
   - `tdd` (used by `test-writer`) from `skills/engineering/tdd/` and `grilling` (ADR 0003
     step 1) from `skills/productivity/grilling/` in
     [mattpocock/skills](https://github.com/mattpocock/skills), MIT licence;
   - copied at a pinned commit, with every file of each skill folder; the `agents/openai.yaml`
     files are left out (not used by Claude Code);
   - `.claude/skills/README.md` records each skill's source, commit and licence, and how to
     update it (re-copy at a new commit in its own PR);
   - `test-writer`'s frontmatter refers to the local skill (`tdd`), not to
     `mattpocock-skills:tdd`.
2. `scripts/check_agent_frontmatter.py` also fails when an agent's `skills:` entry has no
   folder with a `SKILL.md` in `.claude/skills/`, or when a skill folder is missing from
   `.claude/skills/README.md`.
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
    - no force pushes and no deletion;
    - **no bypass list, not even the owner** (owner's answer to open question 2). An
      emergency fix goes through a pull request like any other change. If CI itself is
      broken, the owner edits the ruleset on GitHub on purpose, and records it in the
      decisions log.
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
15. The Deploy workflow's last step passes. Its 403 comes from Cloudflare's **Bot Fight
    Mode** (owner, Security → Events, 2026-12-23), which the free plan allows no exceptions
    to and which also protects cv-app, so it stays on. Instead:
    - the step checks `/up` **over SSH from the server, through kamal-proxy**, using the
      SSH key and pinned host key the workflow already loads: curl with
      `Host: shipit.shchetkov.dev` to kamal-proxy's address on the `kamal` network. It
      passes only when `/up` reports the deployed version (`${GITHUB_SHA::12}`), with the
      same retries as now. This returned the live version when tried by hand on 2026-12-23;
    - the step's name and a comment say why it doesn't go through Cloudflare, and point
      to this item;
    - **(owner)** public reachability through Cloudflare and the tunnel is checked outside
      the deploy, by an external uptime monitor on `https://shipit.shchetkov.dev/up`, the
      same kind of free check cv-app has. It emails on failure.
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

    It lives in a **separate package, `server/internal/simrules`** (owner's answer to open
    question 4), so the rules aren't part of the package they police and a change to
    `internal/sim` can't quietly weaken its own checks. It is proven with fixture files in
    `server/internal/simrules/testdata/` that contain each violation. It passes while
    `internal/sim` doesn't exist yet. `simrules` is added to the owner-review zones in
    `AGENTS.md` and CODEOWNERS.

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
- The owner items (1, 6, 8, 10–13, and the uptime monitor in 15) are done, and each is
  recorded in the PR's owner checklist. The uptime monitor is deferred (decision 6, issue #19).
- `bin/check` passes on the owner's machine, and CI is green on the pull request.
- The decisions log has no open "Day-1 checks" rows left.

## Decisions (owner, 2026-12-23)

1. **Skills:** copied into `.claude/skills/` at a pinned commit, not declared as a plugin
   (item 1).
2. **Ruleset bypass:** none, not even the owner (item 10).
3. **Deploy health check:** Cloudflare's Security Events name **Bot Fight Mode** as the
   blocker. It stays on (it protects cv-app too, and the free plan allows no exceptions).
   The deploy checks `/up` over SSH through kamal-proxy; an external uptime monitor
   checks the public URL (item 15). Evidence: `403` only from GitHub's runners; `200` from
   the server's datacenter and from the owner's Mac.
4. **AST test:** a separate package, `server/internal/simrules` (item 17).
5. **`.env.example` and the deny rules** (asked during implementation, PR #18): deny rules
   beat allow rules, and globs can't express "`.env.*` except `.env.example`". So `.env.*` is
   denied whole, and agents can't `Read` `.env.example` either. The owner accepts this
   over listing names one by one, which could miss one (item 8). The hook still lets the
   main session edit `.env.example`.
6. **Uptime monitor deferred** (owner, 2026-12-23, during implementation): the external
   uptime monitor in item 15 is not set up in this slice, so public reachability is not
   checked yet. Tracked in issue #19. Cloudflare's own Health Checks need the Pro plan.

No open questions remain.
