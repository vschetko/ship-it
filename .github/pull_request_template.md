## Slice

- **Spec:** docs/specs/<file>
- **Summary:** <what this PR delivers>

## How it was built (feeds docs/pr-log.md)

- **Agents used:** <agent → what it did / caught>
- **Agent-written vs rewritten:** <rough share>
- **Owner interventions:** <where the owner stepped in, and why>
- **Rejected attempts:** <what was thrown away, and why>
- **Session cost:** <from Claude Code's `/cost` at the end of the slice, or "not recorded">

## Owner review (AGENTS.md "Needs the owner's review")

- [ ] `server/internal/sim` changed: `sim-auditor` ran, and its verdict is pasted below
- [ ] Contract changed (`api/openapi.yaml`, `server/internal/protocol`): types regenerated
- [ ] Migrations reviewed
- [ ] CI/deploy (`.github/`, `config/deploy.yml`, `Dockerfile`) reviewed
- [ ] Golden files changed: `engine_version` bumped, and the reason is stated
- [ ] None of the above apply

## Checks

- [ ] CI green
- [ ] `code-review` findings addressed or answered
