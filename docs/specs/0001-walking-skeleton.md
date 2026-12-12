# Spec 0001 — Walking skeleton

- **Status:** Approved (owner, 2026-12-13, by starting day 1)
- **Slice:** day 1
- **Related:** [ship-it-game.md](../ship-it-game.md) plan, ADR 0002, ADR 0003

## Goal

The thinnest end-to-end path, so that every later slice lands on a live deploy: a Go
server that serves a React page, answers a health check and holds a WebSocket, packaged as
one container, checked by CI, deployable with Kamal. Plus the repo's memory (docs, agent
rules) and the agent guardrails.

## Behaviour

### Server (`server/`)

1. `GET /up` returns `200` with JSON `{"status":"ok","version":"<APP_VERSION>","activeGames":0}`.
   `version` comes from `APP_VERSION`, else `KAMAL_VERSION` (set by Kamal), else `"dev"`.
   `activeGames` is always `0` until games exist. The post-launch deploy workflow will read it (Q41).
2. `GET /ws` upgrades to a WebSocket. Every text message the client sends comes back
   wrapped in the protocol envelope `{"type":"echo","seq":n,"tick":0,"payload":{"text":"…"}}`,
   with `seq` counting from 1 per connection.
3. The server pings each WebSocket every 30 s. Cloudflare closes idle WebSockets after about 100 s (ADR 0002).
4. A WebSocket handshake with an `Origin` that doesn't match the host is rejected.
5. Any other `GET` path serves the embedded frontend build. If a path isn't a file in it, the
   server returns `index.html`, so client-side routes work. If there's no build at all, `/`
   returns `200` with a plain-text note that the frontend isn't built.
6. On `SIGTERM` or `SIGINT`, the server stops accepting connections, closes every open
   WebSocket with status `1001` and the reason `server updated`, then exits, all within 8 s.
   That fits Kamal's 10 s stop timeout. New WebSocket requests during shutdown get `503`.
   A client that doesn't answer the close handshake in time is cut when the process
   exits. That's still a normal exit (code 0), logged as a warning. *(Clarified after code
   review: the WebSocket library can't interrupt a close handshake in progress.)*
7. It listens on `PORT`, `8080` when unset, and logs JSON with `log/slog`.

### Protocol types

8. The envelope is a Go type in `server/internal/protocol`. `tygo` generates
   `web/src/protocol/generated.ts` from it. CI fails if the generated file is out of date.

### Frontend (`web/`)

9. A Vite + React + TypeScript app. The page shows the title "Ship It!", the tagline, and
   the server's version and status, read from `/up`.
10. `npm run dev` proxies `/up` and `/ws` to the Go server on `:8080`.

### Packaging and delivery

11. A multi-stage `Dockerfile` (build the frontend, build Go with it embedded, then a minimal
    runtime image) produces a container that runs the server as a non-root user.
12. `docker compose up --build` starts the app on `http://localhost:8080`.
13. CI on every push and pull request:
    - Go: `go vet`, `golangci-lint`, `go test -race`;
    - web: lint, typecheck, tests, build;
    - the generated protocol file is up to date;
    - the Docker image builds;
    - the agent hook tests and the agent-settings check pass.
14. Kamal config for the `shipit` service (ADR 0002): host `shipit.shchetkov.dev`, registry
    port 5557, app port 8080, health check on `/up`, memory cap 256 MB. It defines no proxy
    run options, because the proxy belongs to cv-app.
15. A deploy workflow started by hand (`workflow_dispatch`), modelled on cv-app's: SSH key and
    pinned host key from a `production` Environment. It deploys automatically on merge only
    once the first manual deploy has worked (Q41).

### Repo memory and agents

16. `docs/` holds the design docs, ADRs 0001–0003, the decisions log, `specs/` and
    `pr-log.md`. `AGENTS.md`, `GLOSSARY.md`, `server/CLAUDE.md` and `web/CLAUDE.md` exist;
    the root `CLAUDE.md` imports `AGENTS.md`.
17. `.claude/agents/` has `test-writer`, `sim-auditor` and `doc-keeper`, plus the edit guard
    hook and its tests, and `scripts/check_agent_frontmatter.py` (ADR 0003).

## Out of scope

Game logic, Postgres, Sentry, SOPS, Tailwind, React Flow, Zustand, TanStack Query, and the
real deploy. The deploy needs the owner's Cloudflare and GitHub steps and their OK.

## Acceptance

- Every item above holds, and is covered by a test where it's code (1–8).
- CI is green on the pull request.
- The agents' dry runs happen in a new session started in the repo, after merge (ADR 0003).
