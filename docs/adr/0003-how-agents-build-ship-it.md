# ADR 0003 — How agents build Ship It!

- **Status:** Accepted
- **Date:** 2026-12-12
- **Related:** [ADR 0001](0001-deterministic-simulation-core.md) (determinism makes agents
  effective), [decisions-log.md](../decisions-log.md) Q1, Q2, Q6–Q8, Q26, Q44–Q46

## Context

Ship It! is built **AI-first** (Q1): agents write most of the code. The owner designs,
decides and reviews, and must be able to defend every line (Q2). It's a solo project with a
2-week timebox, and the main audience is a hiring engineer. That reader will judge whether
the owner can **run agents well**, not whether AI wrote code.

Agent-built code tends to fail in the same ways:

- it solves the wrong problem;
- context is lost between sessions;
- the frontend and backend drift apart;
- flaky tests get "fixed" with sleeps and retries;
- behaviour changes and nobody notices;
- tests are written to fit the code;
- diffs grow too big to review.

The setup has to make each of these unlikely, without costing much time per slice.

## Decision

### Principles

| # | Principle | Mechanism in this repo |
|---|---|---|
| 1 | **Humans decide, agents execute** | Grilling sessions, ADRs, the decisions log, owner review zones |
| 2 | **Spec before code** | `/docs/specs/`, one per slice, approved before work starts |
| 3 | **The repo is the agent's memory** | `AGENTS.md`, `GLOSSARY.md`, ADRs, specs, the decisions log. Nothing that matters lives only in a conversation |
| 4 | **Machine-checkable correctness** | Generated types, golden files, the determinism test, the validator, `cmd/balance`, `-race`, Playwright, CI |
| 5 | **Rules enforced by tools, not prose** | `depguard`/`forbidigo` on `internal/sim`; golden files change only with an `engine_version` bump or a level retune, and CI fails a retune that carries an engine change; a `PreToolUse` hook enforces file-path rules |
| 6 | **Contracts before parallel work** | OpenAPI + `tygo` first; parallel worktrees only after that |
| 7 | **Small, reviewable changes** | One PR per vertical slice; a review checklist for the risky areas |
| 8 | **Bugs reproducible by design** | The deterministic core (ADR 0001): a seed plus a command log becomes a failing test |
| 9 | **Separate writer and checker** | Tests are written first by `test-writer`, which hasn't seen the implementation; then the `code-review` skill, and `sim-auditor` for simulation changes |
| 10 | **Make the process visible and measured** | PR intervention notes, a per-PR log, and the "how it was built" retrospective, including agent failures |

### Structure

```
YOU (architect · decider · reviewer)
  │  grilling → ADR → spec → approval
  ▼
ORCHESTRATOR: main Claude Code session ◀── CONTEXT: AGENTS.md, GLOSSARY.md,
  │                                              docs/adr, docs/specs, decisions-log,
  │                                              per-folder CLAUDE.md (/server, /web)
  ├─ Explore (built-in, read-only)
  ├─ test-writer      tests first, from the spec only
  ├─ sim-auditor      read-only check of ADR 0001's rules
  ├─ doc-keeper       keeps the repo-as-memory accurate
  ├─ balance-analyst  (from day 9) proposes tuning
  └─ code-review skill: separate spec + standards reviews
  ▼
CHECKING: types/codegen · lint + sim rules · unit · golden · determinism · -race ·
          balance · Playwright · CI
  ▼
RECORD:   PR intervention notes · per-PR log · retrospective
```

There is no autonomous swarm and there are no long-running background agents. Parallel work
uses **separate main sessions in git worktrees**, only after the contract is settled (Q8).
You can watch and steer a main session, which isn't true of a builder running as a
background subagent.

### Slice steps

1. **Grill** any new decisions (`grilling` skill); record them in an ADR or the decisions log.
2. **Spec** in `/docs/specs/`; the owner approves it.
3. **Tests first:** `test-writer` writes them from the spec. They must fail, with a reason
   given for each.
4. **Implement** in the main session, or in parallel worktrees after the contract is settled.
5. **Self-check:** the agent runs the whole checking layer until it passes.
6. **Review:** the `code-review` skill (against the spec and against standards); plus
   `sim-auditor` if `internal/sim` changed.
7. **Owner review:** a PR-template checklist for the review zones (Q26): sim, contract,
   migrations, CI/deploy, golden files.
8. **Merge, deploy, record:** `doc-keeper` updates the per-PR log and the decisions log, and
   flags ADRs the change has made out of date.

### Agents (`.claude/agents/`, committed to git)

An agent earns a separate definition only if it needs **different permissions**, **a
different model or effort level**, or **a fresh, independent context**. Everything else uses
an existing skill, a per-folder `CLAUDE.md`, or the main session.

| Agent | Why a separate agent | Tools | Model / effort | Extra |
|---|---|---|---|---|
| `test-writer` | Fresh context: writes tests from the spec without seeing the implementation | Read, Grep, Glob, Edit, Write, Bash | sonnet / medium, max 40 turns | `skills: [tdd]`; hook: may edit only `*_test.go`, `testdata/**`, `*.test.ts(x)`, `web/e2e/**`; must finish with failing tests |
| `sim-auditor` | Read-only, and an expert on one thing a general review would miss: ADR 0001's rules | Read, Grep, Glob, Bash; `disallowedTools: Edit, Write` | opus / high, max 25 turns | Output: findings and a verdict, pasted into the PR |
| `doc-keeper` | Narrow permissions, cheap to run | Read, Grep, Glob, Edit, Write, Bash (read-only `gh`/`git`) | sonnet / low, max 15 turns | Hook: may edit only `docs/pr-log.md` and `docs/decisions-log.md`; flags ADRs, doesn't rewrite them |
| `balance-analyst` (day 9) | Read-only analysis with memory of earlier tuning runs | Read, Grep, Glob, Bash | sonnet / high | `memory: project`; proposes number changes and never edits the encrypted levels |

**Effort follows the job (set on day 1):** writing tests is medium effort on sonnet; the
determinism audit is a review, so it runs at high effort on opus; bookkeeping is low effort.
`maxTurns` caps each agent's spend. Each agent file has the same shape: Role, Inputs, Allowed,
Rules, No-go, Steps (each with a *done when*), Report, Done when.

**Not agents, on purpose:**

| Role | Use instead | Why |
|---|---|---|
| Reviewer | the `code-review` skill | It already runs separate reviews against the spec and against standards; a copy would drift |
| Explorer | the built-in Explore agent | Already read-only and fit for the job |
| Backend/frontend builders | `/server/CLAUDE.md` and `/web/CLAUDE.md`, plus main sessions in worktrees | Those files load automatically, and a main session can be steered mid-slice |
| Spec writer | the main session plus `grilling`, with the owner | Specs are where the owner decides |

### Guardrails

- **One `PreToolUse` hook script** in `.claude/settings.json`, matching `Edit|Write`:
  - blocks every agent and the main session from editing `*.enc.yaml`, `.env*`,
    `.kamal/secrets*` and the age key;
  - applies each agent's path rules, using the `agent_type` field the hook receives.
- **A `git status` check after each agent runs.** The hook guards the editing tools only;
  an agent with Bash can still write files through the shell. After each agent, the
  orchestrator checks that `git status --short` shows only paths that agent is allowed to
  change (none, for `sim-auditor`).
- **A CI check on agent settings:** every field in `.claude/agents/*.md` must be a known
  name. Claude Code ignores misspelled fields without any error, which would quietly switch
  a rule off.
- **A day-1 dry run** of each agent on a toy task, including an edit the hook must block,
  to prove the hook really fires.
- Agent prompts are written with the `writing-for-agents` skill.

## Options considered

- **No setup ("just prompt the main session"):** fastest to start, but every failure mode
  listed under Context stays open, and nothing about the process can be checked from the
  outside.
- **A builder agent for each area** (backend, frontend, simulation): more files and more
  drift. Per-folder `CLAUDE.md` gives the same context automatically, and background
  builders are harder to steer.
- **A custom reviewer agent:** duplicates the `code-review` skill. Only the narrow,
  project-specific check (`sim-auditor`) is worth its own definition.
- **An autonomous multi-agent pipeline** (agents picking up issues and merging on their own):
  impressive on paper, but the owner can't defend code nobody steered, and two weeks leaves
  no room to debug the coordination between agents.

## Consequences

- Each slice costs a few extra minutes (tests first, reviews, the per-PR log). In exchange,
  mistakes are caught before review, and the retrospective gets real numbers.
- The agent setup is **part of the showcase**: anyone who clones the repo can read exactly
  how the agents are configured and limited.
- Hooks in project agents run only after the folder is trusted in Claude Code. A clone
  that isn't trusted gets the agents without their hooks. CI is the last line of defence
  for the protected files: encrypted files must decrypt, and secrets are never committed.
- Path rules live in a hook script, which is code. It needs its own small test (the day-1
  dry run).
- If an agent keeps being bypassed or rarely helps, delete it and record why in the
  retrospective. That's evidence, not failure.

## When to revisit

- When the per-PR log shows an agent catching nothing in several consecutive slices: delete it.
- When a step is repeatedly done by hand the same way: turn it into a skill or an agent.
