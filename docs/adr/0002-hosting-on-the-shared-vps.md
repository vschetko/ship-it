# ADR 0002 — Hosted on the cv-app VPS as its own Kamal service

- **Status:** Accepted
- **Date:** 2026-12-12
- **Amended:** 2026-12-25 by spec 0005 (D51): WebSocket ping timing, see "Amendment" below
- **Amended:** 2026-12-25 by spec 0005 (D52, D53): how players learn a deploy ended their run, see "Amendment 2" below
- **Related:** cv-app ADR 0001 (services beside the CV app on one VPS), cv-app ADR 0004
  (SQLite there; services choose their own database), cv-app ADR 0005 (web traffic only
  through a Cloudflare Tunnel); [decisions-log.md](../decisions-log.md) Q28, Q30, Q38, Q39,
  Q41

## Context

Ship It! needs to run a Go server with WebSockets, a Postgres database, and a public URL.
The owner already runs a VPS for the cv-app: 2 vCPU, 4 GB RAM, **no swap**, 80 GB disk,
about €60 a year. It's deployed with Kamal; kamal-proxy routes by hostname, and the only
way in for web traffic is a Cloudflare Tunnel. cv-app's ADR 0001 already plans for small
services, each with its own repo and Kamal deploy, at `<service>.shchetkov.dev`. The
hosting budget for all of it is at most $100 a year.

Memory measured on 2026-12-12, at idle: about 2.5 GB free. cv-app production uses 534 MB
with no cap, staging 419 MB under a 768 MB cap, and `cloudflared`, `litestream` and
kamal-proxy about 100 MB together.

## Decision

- Ship It! is a **separate Kamal service** (`service: shipit`) on the same VPS, at
  **`shipit.shchetkov.dev`**: one more public hostname on the existing tunnel, pointing at
  kamal-proxy.
- Its own registry port, **5557** (cv-app uses 5555 and 5556).
- **Every container has a memory cap:** app 256 MB, Postgres 384 MB (with small
  `shared_buffers`), and a small cap for the backup accessory.
- **Postgres** runs as a Kamal accessory. A pinned **backup accessory** dumps it to R2 on a
  schedule. It isn't a GitHub scheduled workflow: GitHub turns those off after 60 days of
  repo inactivity (the same issue cv-app's ADR 0005 met).
- **No staging** in v1.
- **Deploys:** automatic on every merge to `main` until launch. After launch, deploys are
  started by hand from a manual workflow. The workflow reads the number of games in progress
  from `/up` and refuses while any are running, unless forced. On shutdown, the app tells
  connected players "Server updated — this run won't count" and closes within Kamal's
  default 10-second stop for proxied containers. (Amended: kamal-proxy cuts the sockets
  first, so the new server says it, see "Amendment 2" below.)
- **WebSockets:** the server pings every 30 s, because Cloudflare closes idle WebSockets
  (about 100 s according to community sources). (Amended: every 5 s, see "Amendment" below.)
- **Client IP** for rate limits comes from `CF-Connecting-IP`; every request reaches the app
  through the tunnel.
- **Monitoring:** server-side Sentry (free plan, EU region), and `/up` for kamal-proxy's
  health check and cv-app's services board.

## Options considered

- **Fly.io with its managed Postgres:** the original plan. It costs money every month,
  on top of a server that is already paid for, and adds another platform to learn and secure.
- **A second VPS:** clean isolation, but it doubles the hosting cost, which cv-app's ADR 0001
  rejected for services.
- **SQLite + Litestream, like cv-app:** reuses the backup setup and needs about 300 MB less
  memory. Rejected because Postgres is what job ads ask for, and showing it is part of why
  this project exists.
- **Keeping live games through deploys** (draining for 5 minutes, or rebuilding games from
  their command log): rejected. The first depends on kamal-proxy behaviour its docs don't
  describe. The second costs half a day for an event that deploying at quiet times avoids.

## Consequences

- Hosting costs nothing extra.
- **Shared fate:** if the tunnel, kamal-proxy or the server goes down, cv-app and Ship It! go
  down together. `kamal proxy` commands from either repo act on the shared proxy.
- **Memory:** Ship It! uses at most 640 MB under its caps, leaving about 1.9 GB. The
  remaining risk comes from cv-app: an uncapped production container that renders PDFs with
  Chrome, on a server with no swap. If memory runs out, the kernel kills the largest
  process. A swapfile on the server would reduce that risk; that's for cv-app to decide.
- A deploy during a game ends that game, and it doesn't count. Manual post-launch deploys
  make this rare.
- Moving to another host later means changing the Kamal config and DNS, not the code.

## To check on day 1

kamal-proxy's docs don't describe WebSocket upgrades, or whether `response_timeout`
(default 30 s) or the idle timeout (default 60 s) apply to upgraded connections. The day-1
walking skeleton includes a WebSocket held open for more than 2 minutes through the tunnel
and kamal-proxy. If it gets cut, raise Ship It!'s own `response_timeout`; that changes only
Ship It!'s route.

**Result (2026-12-23, spec 0002 item 14):** a WebSocket through Cloudflare, the tunnel and
kamal-proxy stayed open through 150 s idle, with `response_timeout: 30`, and still echoed
(`seq` 2) afterwards. It then closed normally with code `1000`. A handshake with a foreign
`Origin` got `403`. So `response_timeout` needs no change.

## Amendment (2026-12-25, spec 0005 D51): WebSocket ping timing

The server pings every **5 s** and gives up after **3 s** without a pong (never under 1 s,
D42). A 30 s ping still kept Cloudflare from closing idle sockets, but it could take up to
60 s, a whole run, to notice a link that dropped silently, and the game kept running. Now a
silent drop pauses the game within about 8 s; the client also treats 3 s without a message
as a drop and resumes. The cost is about 12 small frames a minute per connection.

## Amendment 2 (2026-12-25, spec 0005 D52, D53): telling players a deploy ended their run

The old server's 1001 "server updated" can't carry the message on a deploy. kamal-proxy
cancels every upgraded connection to the old container as soon as it starts draining it,
before Kamal stops the app, and sends no close frame. The player's socket just drops; the
client reconnects to the new server, which has never heard of the run.

So the new server says it. Each server process makes a random instance id at start;
`run_started` carries it, and every 4410 close names the current instance. A client whose
run started on another instance shows "Server updated — this run won't count." The 1001 path
stays for setups without the proxy (local Docker, a stop with no deploy). After launch,
deploys refuse while games run unless forced, so this mostly matters before launch.
