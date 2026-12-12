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

## How work flows

Every slice follows ADR 0003:
1. grill new decisions;
2. approved spec;
3. **red** tests first (`test-writer`);
4. implement;
5. self-check until green;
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

## Commands

| Task | Command |
|---|---|
| Go tests | `cd server && go test -race ./...` |
| Go lint | `cd server && golangci-lint run` |
| Determinism test | `cd server && go test ./internal/sim/ -run Determinism` (from day 2) |
| Regenerate protocol types | `cd server && tygo generate` |
| Web checks | `cd web && npm run lint && npm run typecheck && npm test && npm run build` |
| Everything locally | `docker compose up --build` → http://localhost:8080 |
| Agent guardrail tests | `python3 .claude/hooks/test_guard_edits.py && python3 scripts/check_agent_frontmatter.py` |

## Simulation core rules (`server/internal/sim`)

The core must be **deterministic**: the same seed and commands give the same event log, byte for
byte, on any machine (ADR 0001). Inside `internal/sim`:
- time is an integer `Tick`; use no `time` package;
- all randomness comes from the game's injected `*rand.PCG`, with our own range maths on the raw output;
- use integer maths only: probabilities in thousandths, durations in ticks;
- iterate over sorted keys or slices; order same-tick events by a total order (tick, kind, sequence id);
- the core only computes: it returns events and does no I/O, logging, goroutines, channels or `sync`;
- changing a golden file needs an `engine_version` bump and a reason in the PR.

Lint (`depguard`, `forbidigo`) and the determinism test enforce these rules.

## Needs the owner's review

Changes to:
- `server/internal/sim`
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
