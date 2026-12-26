# Spec 0005 — Run phase over WebSocket, run view and resume (days 5–6)

- **Status:** Approved (owner, 2026-12-25), with its contract
- **Slice:** days 5–6, issue #12. The first slice where the server runs the engine for players
- **Related:** ADR 0001 (actors, pacing, backpressure, Q21 resume), ADR 0002 (WebSockets
  through Cloudflare; deploys end games), ADR 0003 (contracts first); decisions-log Q11, Q14,
  Q21, Q32, Q36, Q41, Q42, Q43; specs 0003 (engine) and 0004 (bot); grilling session of
  2026-12-25 (decisions D1–D53 below)
- **Contract under review with this spec:** [`api/openapi.yaml`](../../api/openapi.yaml)
  and [`server/internal/protocol/run.go`](../../server/internal/protocol/run.go) (D28)

> **Later changes:** spec 0006 (PR #38) replaced parts of this one. The validator now decides
> which pipelines `POST /api/runs` accepts (item 8), there is an editor screen (item 33), the
> fixture pipelines are gone (item 34, D1, T7), and a Playwright test exists (Out of scope, D19).

## Goal

A player can pick a sample level, start a run with a pipeline, and play it live: the server
runs the deterministic engine in real time (1 s = 1 game minute) and streams it over a
WebSocket; the player retries failed jobs and rolls back incidents; a dropped connection
pauses the game and resumes where it left off. The client renders it through an
event-source interface that a recorded replay can feed as well (the landing page, day 11).
The slice is built to be safe to put on the public internet before day 10's rate limits:
unguessable run ids, runs bound to a signed guest session, hard caps per session, per IP and
per server, and a level API that cannot leak hidden tuning.

## Behaviour

Ticks are 100 ms of real time (`sim.TicksPerMinute` = 10). Every numbered item that is code
maps to at least one test. Items marked **(owner)** change files or settings only the owner
changes; the exact change is drafted in the PR.

### A. Levels on the server

1. **Loading** (D2): at startup the server loads every `*.yaml` level (not `*.tuning.yaml`)
   in the directory named by `LEVELS_DIR`, through `level.Load`. A level that fails to load,
   or an empty directory, stops the server with an error naming the file, so a broken deploy
   fails its health check and the running version stays live.
2. The Dockerfile copies `levels/samples/` into the image and sets `LEVELS_DIR` to it
   **(owner review: Dockerfile)**. `docker compose up` serves the samples.
3. **Seed** (D7): the public level YAML gains a required `seed:` field (an unsigned integer),
   loaded into `level.File.Seed`, not into `sim.Level`, so golden fingerprints don't change.
   Every run of a level uses its seed. Both samples get one.
4. A level's **id** is its `name` (e.g. `sample-linear`), which must match
   `^[a-z0-9-]{1,64}$`; the loader refuses others and duplicates across files.

### B. REST API (contract: `api/openapi.yaml`)

5. **OpenAPI** (D3): `api/openapi.yaml` is the contract. Server types and the request router
   are generated with `oapi-codegen`; TypeScript types with `openapi-typescript`, and the
   client calls through `openapi-fetch`. Generated files are committed; a CI step regenerates
   them and fails on any diff, and `bin/check` mirrors it. Tool versions are pinned in CI,
   each new dependency with its reason in the PR.
6. `GET /api/levels` returns every level's public fields, in id order. `GET /api/levels/{id}`
   returns one, or 404.
7. **No tuning leaks** (D21): the level response types are built from the public fields
   only (never by removing fields from a full level). A test loads a level and fails if any
   tuning field name (`catch`, `flaky`, `bug_mix`, `incident_delay`, `penalty`, `star`,
   `balance_pipelines`, `seed`, in any casing) appears in either response.
8. `POST /api/runs {level, pipeline}` validates the level (404 if unknown) and the pipeline
   (`sim.New` must accept it; 422 with the cause otherwise), then creates the run in a
   **waiting** state and returns 201 `{id, level, attachBy}`.
9. **Request rules** (D20): `POST` bodies must be `Content-Type: application/json` (415
   otherwise), at most 16 KiB (413), and match the schema (400 naming the field). There is
   no CORS: everything is same-origin.
10. **Errors** (D20): every 4xx and 5xx from `/api/` is `application/problem+json` (RFC 9457)
    with `type`, `title`, `status`, and where it applies `detail` and `field`.

### C. Guest sessions, ownership and limits

11. **Guest cookie** (D4, D27): the first `/api/` response to a request without a valid
    cookie sets `shipit_guest`: a random 128-bit session id, the issue time and a format
    version, signed with HMAC-SHA256 under `SESSION_SECRET`. `HttpOnly`, `Secure`,
    `SameSite=Lax`, `Path=/`, `Max-Age` 30 days. A cookie with a bad signature, an unknown
    version or an issue time over 30 days old is treated as absent.
12. **Secret** (D4, D25): in production (`APP_ENV=production`) a missing or short (under 32
    bytes) `SESSION_SECRET` stops the server at startup. Elsewhere a random secret is made
    per process, with a log line saying so.
13. **Ownership** (D4): a run belongs to the session that started it. `/ws` attaches only
    when the request's guest cookie names that session.
14. **Limits** (D8, D26): starting a run abandons the session's previous live or waiting
    run. At most **3** live or waiting runs per client IP (`CF-Connecting-IP`, else the
    connection's address), kept in memory only: a fourth gets 429. At most **200** live or
    waiting runs per server: then 503.

### D. The run socket (contract: `server/internal/protocol/run.go`)

15. **Attach** (D11): `GET /ws?run=<id>&after=<seq>` (`after` defaults to 0). Before the
    upgrade: a missing or malformed `run`, or a non-numeric `after`, is 400; a foreign
    `Origin` is 403. For an unknown, abandoned or freed run, one owned by another session, or
    an `after` beyond the run's last seq, the server completes the upgrade and closes at once
    with **4410** "run gone" (D30): browsers can't read a handshake status, and one answer for
    all of these reveals nothing. (Since D53 the reason is `run gone; instance=<id>`, naming
    the server process, still the same for every run id.)
16. **Messages** (D5, D10): the server sends envelopes `{type, seq, tick, payload}` with
    `seq` counted from 1 **per run**. Seq 1 is `run_started` (run id, level id, pipeline, end
    tick, ticks per minute, and since D53 the server's instance id). Then one `tick` message per tick from 0 to the end, holding that
    tick's engine events in their order, mapped to the wire `Event` (possibly none), and
    `score`, the score so far (D29). The score comes from a new read-only
    `sim.Game.Score()`, computed with the final result's formula over the run so far; on the
    tick holding `run_ended` it equals the result's score. It changes no engine event, so
    golden files and `engine_version` stay as they are; `sim-auditor` reviews it.
17. **Wire types** (D16): `internal/protocol` defines the wire types; `internal/game` maps
    `sim.Event` and `sim.Result` to them. A test fails if an engine event kind has no
    mapping. `tygo` generates the TypeScript, as today.
18. **Clock** (D11, D14): the run's clock starts when the owner first attaches, and advances
    one tick per 100 ms of an injectable clock (a `time.Ticker` in production, a manual fake
    in tests). If the server falls behind it does not catch up in bursts: the tick count
    drives the engine, so the event log is the same either way.
19. **Commands** (D12): the client sends `{type: "command", payload: {kind: "retry", job:
    {commit, block}}}` or `{kind: "rollback"}`. The server stamps the next tick and applies
    the command there; the outcome arrives as engine events (`retry`, `rollback` or
    `command_rejected`). There is no other acknowledgement.
20. **Policy** (D12): a message that isn't valid JSON, has an unknown type or kind, is
    binary, or is over 4 KiB closes the socket with 1008. So does a 21st command within one
    second.
21. **One connection per run**: a second attach to the same run closes the first with
    `4002` (replaced), and the newer one carries on.
22. **End** (D13): after the tick holding `run_ended`, the server closes the socket with
    1000. The finished run stays in memory for 5 minutes, so a reattach still receives every
    message from `after`; then it is freed.

### E. Disconnect, resume, slow clients

23. **Pause** (D5, Q21, D51): when the owner's connection drops, the clock stops at once. A
    link that drops silently is noticed within about 8 s: the server pings every 5 s and
    gives up after 3 s without a pong; the client drops a connection that has been silent
    for 3 s and resumes.
24. **Resume**: reattaching within 30 s with `after=<last seq seen>` re-sends every message
    after it, in order, then the clock restarts with no countdown (D11). A client that
    reattaches with `after=0` gets the whole run so far.
25. **Abandon**: 30 s after the clock stopped without a reattach, or 30 s after creation
    without a first attach, the run is abandoned and freed at once (4410 afterwards). It
    doesn't count.
26. **Slow clients** (D5): each connection has a bounded send buffer (64 messages). When it
    overflows, the server closes it with `4001` (too slow) and the game pauses, as with any
    disconnect; the client resumes as in item 24. There are no snapshots.

### F. Game goroutines, registry and shutdown

27. **Registry** (D18): `internal/game` keeps live, waiting and finished runs in one
    registry behind a mutex. Run ids are 128 bits from `crypto/rand`, base64url without
    padding (22 characters).
28. **One goroutine per game** (ADR 0001): it owns the `sim.Game` and its message log,
    receives commands and connection changes on channels, and shares no memory. Every game
    goroutine is owned by the registry's context, which cancels it and waits for it.
29. **Command log** (D15): the game records each command with the tick it stamped. Every
    live run in the tests is re-simulated from its seed and command log through `sim.New` and
    `Advance`, and must give identical events.
30. **Shutdown**: the registry stops accepting runs (503), cancels every game, and the hub
    closes their sockets with 1001 "server updated", within the existing 8 s budget. Those
    runs don't count (ADR 0002).
31. **`/up`** reports the number of live runs (attached or paused, not waiting or finished)
    as `activeGames`.
32. **Logs** (D23): one `slog` line per run event (created, attached, paused, resumed,
    ended, abandoned, replaced, too slow) with the run id, level and outcome; never cookie
    values, session ids or IP addresses.

### G. Web client

33. **Two screens, no router** (D22): a level list (from `GET /api/levels`) and the run view,
    switched by state in the store.
34. **Starting** (D1): choosing a sample level starts a run with that level's pipeline from
    a client fixture (`web/src/fixtures/pipelines.ts`, the samples' `reasonable` pipelines,
    which are public); the pipeline editor (days 7–8) replaces the fixture.
35. **Event-source interface** (D17): a source delivers server messages to a subscriber and,
    when live, sends commands. Two implementations:
    - **live**: the WebSocket. It tracks the last seq, reconnects with backoff for up to
      30 s with `after=<last seq>`, and reports `connected`, `reconnecting`, `ended`,
      `gone` (a 4410 close, or the 30 s ran out) or `updated` (the server was replaced:
      D52, D53);
    - **recorded**: plays a JSON list of envelopes at one tick per 100 ms (or instantly in
      tests). It has no `send`.
36. **Reducer** (D6): one pure function turns messages into the view state (per block:
    running, queued and failed jobs; runners in use; clock; score; active incidents;
    deploys; the event feed). Live and recorded sources feed the same reducer through a
    Zustand store.
37. **Run view** (D9): blocks as cards in pipeline order (graph layers left to right) with
    their jobs; a runner gauge; the clock as 09:00–10:00; the score; an incident banner;
    **Retry** on each failed job and **Roll back** while an incident is active; an event
    feed; and a banner for `reconnecting`, `ended` (with the result), `gone` and, since D52,
    `updated` ("Server updated — this run won't count."). Plain CSS.
38. Generated API types live in `web/src/api/generated.ts`; the WebSocket types stay in
    `web/src/protocol/generated.ts` plus one line per message in `messages.ts`, as today.

### H. CI, docs and owner steps

39. CI and `bin/check` gain the OpenAPI drift check (item 5). The existing `tygo` drift
    check covers the wire types.
40. **(owner)** Generate `SESSION_SECRET` (e.g. `openssl rand -base64 32`) and add it to
    Kamal's secrets; approve the `config/deploy.yml` change that passes it, and `APP_ENV`,
    to the app (D25). Exact steps in the PR.
41. **Docs:** `ship-it-game.md` (the run flow, limits and close codes), `tech-stack.md`
    (oapi-codegen, openapi-typescript, openapi-fetch, Zustand), `GLOSSARY.md` (**Guest
    session**, **Run registry**, **Event source**, **Waiting / live / paused / abandoned**),
    `AGENTS.md` (the OpenAPI regenerate command).

## Out of scope

- The pipeline editor and validator, React Flow: days 7–8.
- Encrypted real levels: day 9. Saved runs, results screen, nicknames, leaderboard, seasons,
  rate limits, a router: day 10. Landing replay file, mobile view, "Under the hood": day 11.
- Playwright end-to-end tests: need the Playwright MCP (issue #8).
- A pause button (D8), a countdown on start or resume (D11).

## Acceptance

- Every item holds. Items 1–39 are covered by tests or by CI; 40–41 by review.
- The owner approved the contract (`api/openapi.yaml`, `internal/protocol/run.go`) with the
  spec, before the red tests (D28).
- `code-review` at **high** effort (D24) and `sim-auditor` (if `internal/sim` or
  `internal/bot` changes) have run; findings are addressed.
- `bin/check` passes on the owner's machine, CI is green, and after the owner's steps the
  deployed app serves a playable sample run.

## Decisions (owner, 2026-12-25)

Recommended answers, all accepted by the owner in the grilling session. D26–D28 came from a
security, AI-first and common-sense review before the draft.

| # | Decision |
|---|---|
| D1 | `POST /api/runs {level, pipeline}` in its final shape now; until the editor, the client sends a fixture pipeline for each sample |
| D2 | The image carries `levels/samples/`; the server loads `LEVELS_DIR` strictly at startup and refuses to start on a bad level |
| D3 | OpenAPI from this slice: oapi-codegen, openapi-typescript, openapi-fetch, a CI drift check |
| D4 | A signed guest cookie (HMAC-SHA256, `SESSION_SECRET`); runs belong to their session; production refuses to start without the secret |
| D5 | `seq` counts per run; the game keeps the run's message log; resume re-sends after `after`; a slow client is disconnected and resumes the same way, with no snapshots |
| D6 | Engine events plus run messages on the wire; one pure reducer on the client |
| D7 | The seed is a field of the public level YAML, loaded beside `sim.Level` |
| D8 | One active run per session; at most 200 per server; no pause button |
| D9 | A minimal run view: cards, gauge, clock, score, incident banner, Retry and Roll back, an event feed; Zustand; plain CSS |
| D10 | One `tick` envelope per tick, even when empty |
| D11 | The clock starts at the first attach; resume restarts it at once; no countdown; 30 s to first attach |
| D12 | Commands carry no tick (the server stamps the next one); results arrive as engine events; bad messages and over 20 commands a second close with 1008; a command lost in a disconnect is lost |
| D13 | A finished run is kept 5 minutes; an abandoned run is freed at once (later: 4410, D30); shutdown closes with 1001; `/up` counts live games |
| D14 | An injectable clock; no catch-up bursts |
| D15 | The command log is recorded with stamped ticks, and every live test run is re-checked by replay |
| D16 | Wire types in `internal/protocol`, apart from the engine's; a test covers every event kind |
| D17 | Live and recorded event sources; the live one reconnects for up to 30 s |
| D18 | An in-memory run registry; 128-bit random run ids; game goroutines owned and awaited |
| D19 | Tests: game goroutine with a fake clock, httptest integration, `-race`; web reducer and component tests; no Playwright yet |
| D20 | JSON-only POSTs, a 16 KiB body cap, RFC 9457 errors naming the field; no CORS |
| D21 | Level responses are built from public fields only, with a leak test |
| D22 | No client router yet |
| D23 | One structured log line per run event; no cookies, session ids or IPs in logs |
| D24 | `internal/game` stays outside the owner-review zone; `code-review` runs at high effort |
| D25 | The owner adds `SESSION_SECRET` to Kamal's secrets and approves the `deploy.yml` change |
| D26 | At most 3 live or waiting runs per IP (`CF-Connecting-IP`), in memory |
| D27 | The guest cookie holds a random id, issue time and version, signed; 30 days |
| D28 | The draft contract (`api/openapi.yaml`, `internal/protocol/run.go`) is reviewed with the spec, before the red tests |
| D29 | The live score comes from the server: a read-only `sim.Game.Score()`, sent as `score` on every `tick` message (the client can't compute it without hidden tuning). Decided after approval, before the red tests |
| D30 | An unreachable run (unknown, abandoned, freed, another session's, or `after` too far) is answered by upgrading and closing with 4410 "run gone", not HTTP 410: browsers can't read a handshake status. Decided before implementation |
| D31 | The first attach sends `run_started` and tick 0 at once; the clock then ticks every 100 ms. Decided after implementation (owner, 2026-12-25), as D31–D43 |
| D32 | A failed `Start` changes nothing: the session's previous run is abandoned only when the new one starts. A connection on an abandoned run closes with 4410 |
| D33 | The 20-commands-a-second limit counts per connection, over a sliding second |
| D34 | `httpapi` closes with 1008 for a command kind other than `retry`/`rollback`, an unknown field, a binary message or one over 4 KiB; a `retry` without a job goes to the engine, which rejects it |
| D35 | The send buffer holds 64 live messages beyond the resume backlog, so a resume from seq 0 always fits |
| D36 | At shutdown `main` closes the registry first (new runs get 503), then the sockets; `CloseWebSockets` doesn't close the registry |
| D37 | A non-numeric or negative `after` is 400 before the upgrade |
| D38 | (Narrowed by D52 and D53: after a deploy the client shows `updated`, not "gone".) The live source reconnects after 1001 and 1008 like any drop; after a deploy the reconnect gets 4410, so "gone" shows within about 250 ms |
| D39 | The runner gauge is computed in the run view from the level's public block costs, hidden when the level isn't known |
| D40 | The landing keeps its title, tagline and server status above the level list; the "under construction" line goes |
| D41 | Both samples use `seed: 1` |
| D42 | `oapi-codegen` runs as `go run …@v2.9.0` from its `go:generate` line (not in `go.mod`); request validation is hand-written against the schema, each rule pinned by a test; an npm `overrides` entry lets `openapi-typescript` use TypeScript 6; the pong timeout is at least 1 s |
| D43 | The DORA metrics keep tygo's optional `number` type although the JSON sends `null`; readers handle both |
| D44 | A retry whose `job.block` isn't a block kind closes with 1008 before it reaches the game: the engine would echo it in `command_rejected`, and the run's log would keep it (six times larger once JSON-escaped) for 5 minutes after the end. A known kind outside the pipeline, and a retry without a job (D34), still reach the engine. From the review of PR #29 |
| D45 | The per-IP cap keys an IPv4 address (IPv4-mapped included) on the whole address and an IPv6 address on its /64, from `CF-Connecting-IP` or the connection's address; anything unparsable shares one key. The key is never logged. From the review of PR #29 |
| D46 | One rollback in flight: the store blocks a second send synchronously and disables the button until the rollback's event or its `command_rejected` arrives, or the connection is lost. A rejected retry doesn't clear it. The button isn't locked for the whole incident: a clean deploy after the buggy one needs two rollbacks. From the review of PR #29 |
| D47 | The live source's 30 s resume window is a timer from the first drop: on expiry it closes a reconnect still in CONNECTING and reports `gone`. From the review of PR #29 |
| D48 | The live source defaults to an absolute `ws:`/`wss:` URL for `/ws` on this origin: relative WebSocket URLs throw in browsers that Vite's default build target includes. From the review of PR #29 |
| D49 | The Deploy workflow exports `SESSION_SECRET` from the GitHub "production" Environment to Kamal; `.kamal/secrets` references the variable by name, never the value (owner edits it). A script test checks every `env.secret` in `config/deploy.yml` is exported. From the review of PR #29 |
| D50 | The wire carries a commit's bug type only on `commit_rejected`, `incident_started` and `incident_resolved`, the moments the game reveals it; `WireEvent` strips it elsewhere. `internal/sim` and golden files are unchanged. Owner, from the review of PR #29 |
| D51 | Dropped links: the server pings every 5 s with a 3 s pong timeout (never under 1 s, D42), so a silent drop pauses the game within about 8 s; the live source treats 3 s without a message while connected as a drop and resumes. Owner, from the review of PR #29 |
| D52 | Narrows D38: a 1001 close whose reason is `protocol.CloseReasonServerUpdated` ("server updated") ends the live source with status `updated`, and the run view shows ADR 0002's "Server updated — this run won't count." with Back to levels; it doesn't reconnect, since the run died with the server. Any other 1001 still reconnects. Owner, after the merge of PR #29 |
| D53 | A run doesn't outlive its server process, and kamal-proxy cancels upgraded connections as soon as a deploy starts draining the old container, with no close frame (checked in kamal-proxy's `Target.Drain`), so D52's 1001 never reaches players on a real deploy. Each server process therefore names itself with a random 64-bit instance id: `run_started` carries it (`instance`), and every 4410 close's reason is `protocol.CloseReasonGonePrefix` + the current instance (`run gone; instance=<id>`), the same for any run id (D30 holds). When a 4410 names another instance than `run_started` did, the live source reports `updated` and the run view shows "Server updated — this run won't count."; the same instance, or no `run_started` yet, still reports `gone`. A crash restart shows "Server updated" too. Anyone can read the instance id, so its changes show when the server restarted. Accepted: `/up` already shows each deploy's version publicly (ADR 0002), and sending the id only with a valid session would hide nothing, since a guest cookie is free. The id names a process; it is not a secret, and it is not derived from one. Owner, after `code-review` found the proxy gap |

## Trade-offs

| # | Trade-off | Why this way |
|---|---|---|
| T1 | Resume and slow clients share one mechanism (disconnect, then resume from `seq`), with no snapshots | One code path and one test suite. Cost: a slow client sees a pause. Accepted: with ~600 small messages a run, overflow means a broken connection, not a busy one |
| T2 | The whole message log of a run stays in memory | A 60-second run is about 600 messages, a few hundred KB at most; 200 runs fit in the 256 MB limit. It makes resume trivial. Saved runs (day 10) store only seed and command log |
| T3 | A `tick` message every tick, even when empty | The clock comes for free, a silent socket is visibly broken, and `seq` stays simple. Cost: ~10 messages a second; negligible through Cloudflare |
| T4 | The server stamps command ticks | The client can't choose when its command applies, so a modified client can't act in the past. Cost: a command applies one tick after it arrives, as the design already says |
| T5 | One answer (4410) for unknown, abandoned and other sessions' runs alike | Reveals nothing about which ids exist. Cost: a less specific message; the client only needs "this run is gone" |
| T6 | A per-IP cap (3) before day 10's rate limits | Without it, one script can hold all 200 slots. `CF-Connecting-IP` is trustworthy because the server is reachable only through the Cloudflare tunnel. Cost: players behind one shared IP (an office) share 3 slots; acceptable for a portfolio game |
| T7 | A fixture pipeline in the client until the editor | The API is final now, and the fixture uses only public sample pipelines. Cost: a throwaway file, deleted on days 7–8 |
| T8 | OpenAPI and generated code now, not hand-written handlers | Contracts first (ADR 0003); the handlers aren't rewritten on days 7–8. Cost: two code generators, pinned and drift-checked |
| T9 | No pause button and no countdown | A pause button changes the difficulty; a countdown is another state to build and test. Cost: resuming after a reconnect is abrupt |
| T10 | `internal/game` outside the owner-review zone, with high-effort review instead | The zones guard contracts, determinism and guardrails; concurrency is guarded by `-race`, owned goroutines and a stricter review. Cost: the owner doesn't review every change there by default |

## Open questions

None. The questions found while writing the tests and the implementation were answered by
the owner as D30–D43. For later: when runs are saved (day 10), `game.Record` should carry
`sim.EngineVersion` and the level fingerprint (sim-auditor note).
