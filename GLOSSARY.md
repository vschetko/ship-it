# Glossary

One meaning per word, shared by the owner, agents, code and UI. When a word's meaning
changes, change it here first.

| Term | Meaning |
|---|---|
| **Balance pipelines** | The named pipelines in a level's tuning file that `cmd/balance` compares: `minimum` (required blocks only) and `reasonable` are required. Hidden with the rest of the tuning. |
| **Block** | One pipeline stage the player places: Lint, Unit tests, Integration tests, Build, Security scan, Canary deploy, Prod deploy. Has a duration, a runner cost and catch rates. |
| **Pipeline** | The player's graph of blocks from the start (a commit) to Prod deploy. A block with several inputs waits for all of them. |
| **Validator** | The server's check of a pipeline against a level's rules (`internal/pipeline`). The editor, starting a run and the level loader all use it. |
| **Problem** | One broken rule the validator reports: a code, a message for the player, and the blocks and connections at fault. On the wire it is a `PipelineError`; not to be confused with an RFC 9457 problem, the API's error format. |
| **Palette** | The editor's list of the blocks a level offers. |
| **Commit** | One simulated change entering the pipeline. It may carry one **bug**. |
| **Bot policy** | How the `bot` package plays the run phase: Idle (never acts) or Attentive (retries every failure and rolls back every incident after a fixed reaction delay). |
| **Bug mix** | A level's chance, per bug type in thousandths, that a commit carries that bug. The rest of 1000 is clean commits. |
| **Deploy** | A commit whose Prod deploy job completed. A **rollback** reverts the latest deploy not yet reverted; a reverted deploy no longer counts in the score, but its bug still counts as having reached prod. |
| **Bug type** | style, logic, integration, vulnerability, production-only. Each block catches certain types at certain rates. |
| **Job** | One block processing one commit. It holds runners while it runs. |
| **Runner** | One slot of capacity. A level gives a pool of N runners; a job waits in the queue while none are free. |
| **Flaky job** | A job that fails at random. Its commit stays blocked until the player **retries** it, or is dropped after a timeout. |
| **Incident** | Started when a bug reaches prod. Downtime accrues until the player **rolls back**, which reverts the latest deploy. |
| **Build phase** | The player assembles the pipeline; the server validates it. |
| **Run phase** | The simulation runs commits through the pipeline (60 s, or ~25 s in the tutorial). |
| **Tick** | The simulation's unit of time: 100 ms of real time during live play. |
| **Game minute** | What the UI shows: 1 real second = 1 game minute. A run is shown as 09:00–10:00. |
| **Seed** | The number all of a game's **keyed streams** derive from. A fixed seed per level per season. |
| **Keyed stream** | A random source derived from the seed and a key: one for commits, one per job attempt (commit, block, attempt). An outcome depends only on its key, so every player with the same seed gets the same commits and rolls (ADR 0001 amendment). |
| **Check seeds** | The held-out seeds (from 100001) the balance acceptance check runs on. Tuning never uses them, so a level can't pass the check by being tuned against it. |
| **Command** | A player action sent to the server (retry, rollback), applied at the next tick and recorded with it. |
| **Command log** | The (tick, command) list of one run. Seed + command log reproduce the run. |
| **Event** | Something the simulation emits (job started, bug caught, incident…). Sent to the client in the **envelope**. |
| **Envelope** | Every WebSocket message: `{type, seq, tick, payload}`. `seq` counts from 1 per run. |
| **Guest session** | An anonymous session named by the signed `shipit_guest` cookie (a random id, its issue time and a version, HMAC-signed, 30 days). A run belongs to the session that started it. |
| **Run registry** | The server's in-memory list of runs (`internal/game`). It owns one goroutine per game and enforces the per-session, per-IP and per-server limits. |
| **Instance id** | A random id each server process makes at start. A run doesn't outlive its process, so when a 4410 names another instance than `run_started` did, the client knows a deploy or restart ended the run (spec 0005 D53). |
| **Event source** | Where the client's run view gets its messages: **live** (the run socket, with resume) or **recorded** (a list of messages played back). Both feed one reducer. |
| **Waiting / live / paused / abandoned** | A run's states: created but never attached; attached with the clock running; its connection dropped, clock stopped; freed after 30 s waiting or paused (or replaced by the session's next run). A finished run is kept 5 minutes, then freed. |
| **Run** | One play of one level, from start to results. Saved with seed, command log, score and engine version. |
| **Level** | A scenario: Hello Prod (tutorial, unscored), Payments, Black Friday. Public YAML plus encrypted tuning. |
| **Season** | (level version, engine version). The leaderboard is per season; any balance change starts a new one. |
| **Engine version** | A number bumped whenever simulation behaviour changes. Golden-file changes need a bump, unless only a level was retuned (its fingerprint changed and no engine code did). |
| **Golden file** | The saved, known-good event log of a scenario. A test fails if output differs. |
| **Slice** | One vertical piece of work: spec → tests → code → one PR. |
