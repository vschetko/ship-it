# AGENTS.md

Ship It! is a release-engineering puzzle game: a Go server runs a deterministic simulation
and streams it over WebSocket to a React client. It is built **AI-first** (ADR 0003):
agents write the code, and the owner decides and reviews.

## Where things are

| Need | Read |
|---|---|
| What the game is, rules, plan | `docs/ship-it-game.md` |
| Stack and repo layout | `docs/tech-stack.md` |
| Why a decision was made | `docs/decisions-log.md`, `docs/adr/` |
| What this slice must do | its spec in `docs/specs/` |
| What a word means | `GLOSSARY.md` |
| Go conventions | `server/CLAUDE.md` |
| Frontend conventions | `web/CLAUDE.md` |

## Prerequisites

- Go per `server/go.mod` (the toolchain is pinned there);
- Node 24 (`.node-version`, as in CI);
- Python 3.10 or newer (the edit-guard hook and `scripts/`);
- Docker;
- `golangci-lint` and `tygo` at the versions pinned in `.github/workflows/ci.yml`;
- Playwright's Chromium, for the browser test: `cd web && npx playwright install chromium`.

`bin/check` checks the versions of the tools it runs first and says what to install; a missing
Chromium shows only when the browser test starts.

## How work flows

Every slice follows ADR 0003:
1. grill new decisions;
2. approved spec;
3. **red** tests first (`test-writer`);
4. implement;
5. self-check until green (`bin/check`; `bin/check --fast` in quick loops);
6. review (`code-review` skill, plus `sim-auditor` for simulation changes);
7. owner review;
8. merge;
9. record (`doc-keeper`).

- Work from the spec. When the spec is silent, ask the owner and record the answer in
  the spec or the decisions log. Don't decide on the spec's behalf.
- One pull request per slice. The PR description records the spec, what agents produced, and
  where the owner stepped in (the PR template has the checklist).
- After any subagent runs, check `git status --short`: it must show only the paths that
  agent may change.

### Commit trailers

So "agent-written vs rewritten" is countable from `git log` for the retrospective:
- `Agent: <test-writer|sim-auditor|doc-keeper|main-session>` on every agent-made commit;
- `Owner-edited: yes` when the owner changed the agent's work before committing.

## Commands

| Task | Command |
|---|---|
| **Every CI check, in CI's order** | `bin/check` (`--fast`: no web build, browser test or race detector) |
| Go tests | `cd server && go test -race ./...` |
| Golden files (after an `EngineVersion` bump or a level retune) | `cd server && go test ./internal/sim -run Golden -update` |
| Go lint | `cd server && golangci-lint run` |
| Determinism test | `cd server && go test -count=1 ./internal/sim/ -run Determinism` |
| Balance report / acceptance check | `cd server && go run ./cmd/balance [-check] ../levels/samples/sample-linear.yaml ../levels/samples/sample-parallel.yaml` (flags: `-h`) |
| Regenerate protocol types | `cd server && tygo generate` |
| Regenerate OpenAPI code (after changing `api/openapi.yaml`) | `cd server && go generate ./internal/api` and `cd web && npm run generate:api` |
| Web checks | `cd web && npm run lint && npm run typecheck && npm test && npm run build` |
| Browser test (once: `npx playwright install chromium`) | `cd web && npm run test:e2e` |
| Everything locally | `docker compose up --build` → http://localhost:8080 |
| Agent guardrail tests | `python3 .claude/hooks/test_guard_edits.py && python3 -m unittest discover -s scripts -p 'test_*.py' && python3 scripts/check_agent_frontmatter.py && python3 scripts/check_settings_guards.py` |

## Simulation core rules (`server/internal/sim`)

The core must be **deterministic**: the same seed and commands give the same event log, byte for
byte, on any machine (ADR 0001). Inside `internal/sim`:
- time is an integer `Tick`; use no `time` package;
- all randomness derives from the game's seed through keyed streams (a `math/rand/v2` PCG per key, see
  `streams.go`), with our own range maths on the raw output;
- use integer maths only: probabilities in thousandths, durations in ticks;
- iterate over sorted keys or slices; order same-tick events by a total order (tick, kind, sequence id);
- the core only computes: it returns events and does no I/O, logging, goroutines, channels or `sync`;
- changing a golden file needs an `engine_version` bump and a reason in the PR, unless only a level was
  retuned: the golden header's level fingerprint changed and no engine code did (spec 0004 D21, D24).

Lint (`depguard`, `forbidigo`), the AST test in `server/internal/simrules` (no `go`
statements, floats, channels or `select`) and the determinism test enforce these rules.

## Needs the owner's review

Changes to:
- `server/internal/sim` and `server/internal/simrules` (the AST test that polices it)
- `server/internal/bot`: its commands feed replays and balance results (spec 0004)
- level numbers: a retune shows a before/after balance table in the PR (spec 0004 item 11)
- `api/openapi.yaml` and `server/internal/protocol`
- migrations
- `.github/`, `config/deploy.yml`, `Dockerfile`
- golden files

Tick them on the PR checklist.

## Off-limits to agents

- Secrets, `.env*` (except `.env.example`), `.kamal/secrets*`, encrypted levels
  (`*.enc.yaml`), and age keys. A hook blocks edits to them.
- `.claude/agents/`, `.claude/hooks/` and `.claude/settings.json`. The owner changes the
  guardrails by hand.
- Merging, deploying, and pushing to `main`. These belong to the owner.

These hold in several layers, none of them enough alone:
1. the edit-guard hook (`.claude/hooks/guard_edits.py`) blocks edits to protected paths
   and keeps each agent to its own paths; it fails closed;
2. `permissions.deny` in `.claude/settings.json` blocks reading secrets, pushing to
   `main`, force pushes, `gh pr merge`, `gh workflow run` and `kamal` (CI checks the rules
   are there: `scripts/check_settings_guards.py`);
3. the `git status --short` check after each subagent catches what slips past the hook
   through the shell;
4. the ruleset on `main` refuses any change that isn't a pull request with green checks
   and signed commits, with no bypass, not even the owner's.
