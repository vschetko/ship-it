# Spec 0006 — Pipeline editor and validator (days 7–8)

- **Status:** Approved (owner, 2026-12-26), with its contract
- **Slice:** days 7–8, issue #13. The build phase: the first slice where players make their own pipeline
- **Related:** ADR 0003 (contracts first); decisions-log Q8, Q19, Q33 and "Graph meaning";
  specs 0003 (D5: the core refuses only what it can't run) and 0005 (D1, T7: the fixture
  pipelines this slice replaces); grilling session of 2026-12-26 (D1–D25 below)
- **Contract under review with this spec:** [`api/openapi.yaml`](../../api/openapi.yaml)

## Goal

A player opens a level, builds a pipeline by placing and connecting blocks, sees what is
wrong with it as they work, and runs it. The rules live in one server-side validator, used by
the editor and enforced when a run starts, so the editor can't disagree with the server and
nobody can skip the rules. After a run the player returns to the same pipeline to improve it.

## Behaviour

Every numbered item that is code maps to at least one test. Items marked **(owner)** change
files the owner reviews or settings only the owner changes.

### A. The validator (`server/internal/pipeline`)

1. **Input and output** (D3, D4): given a level and a pipeline, the validator returns every
   error it finds, each with a code, a message for the player, and the blocks and connections
   it points at. No errors means the pipeline is valid.
2. **Rules** (D1, D14):

   | Code | When | Blocks | Connections |
   |---|---|---|---|
   | `missing_block` | a block the level requires, Build or Prod deploy isn't placed (one error per block) | none; the message names it | none |
   | `not_connected` | a block has no path from start, or no path to Prod (one error per block) | the block | none |
   | `cycle` | connections form a loop (one error per group of blocks that can all reach each other) | the group | those inside the group |
   | `canary_not_last` | Canary is placed, but another block or start also leads directly to Prod | Canary | those into Prod that don't come from Canary |
   | `too_many_runners` | a block needs more runners than the level's pool | the block | none |
   | `not_available` | the level doesn't offer the block | the block | none |
   | `bad_connection` | into start, out of Prod, from a block to itself, or to or from anything not placed (one error per connection) | none | the connection |
   | `duplicate_block` | a block is placed more than once | the block, once | none |

3. **Build before deploy** (D1): there is no rule about Build's position. Every block must
   lead to Prod and a block waits for all its inputs, so a placed Build always finishes before
   Prod starts; with Canary, everything reaches Prod through Canary. Tests may therefore run
   beside Build. A test shows `start→unit→prod` plus `start→build→prod` is valid on
   `sample-linear`.
4. **Accepted without comment:** a repeated connection counts once, and a redundant one
   (`lint→build` next to `lint→unit→build`) is allowed.
5. **No knock-on errors** (D4):
   - `bad_connection` connections are ignored by every other rule;
   - a block in a `cycle` gets no `not_connected`, and paths may pass through a cycle, so the
     blocks around it aren't blamed for it;
   - a block that start can't reach still gets `not_connected` when what leads into it is a
     cycle: fixing the cycle wouldn't connect it (D29);
   - when Prod isn't placed, no block is reported for having no path to it;
   - when Prod is the only block placed, it gets no `not_connected`: the missing blocks say
     it all, and an untouched canvas shows no red (D26);
   - a Canary that has `not_connected` or is in a `cycle` gets no `canary_not_last`;
   - a `not_available` block gets no `too_many_runners`.
6. **Fixed order**: errors come in the table's order; within a code, by the engine's block
   order, then by the connection's place in the request. Within one error, blocks are in block
   order and connections in request order (D30). The same request always gives the same bytes.
7. **Messages** are plain words using the UI's block names (e.g. "Integration tests can't
   reach Prod deploy"). They never quote unrecognised names from the request, and never
   mention hidden tuning.
8. **Agreement with the engine** (D5): `sim.New` accepts every pipeline the validator
   accepts. A test checks this with generated pipelines from a fixed seed, on both sample
   levels, and fails if too few of them are valid to mean anything. `internal/sim` doesn't
   change.

### B. Where the rules apply

9. **Validate** (D3): `POST /api/levels/{id}/validate` with a pipeline answers 200
   `{valid, errors}` whether or not the pipeline is valid; `valid` is true exactly when
   `errors` is empty. An unknown level is 404. The request rules are spec 0005 item 9's: JSON
   only (415), at most 16 KiB (413), matching the schema (400 naming the field, before the
   level is looked up: D30). It creates no run and counts towards no limit.
10. **Start** (D5, D19): `POST /api/runs` applies the same validator. An invalid pipeline gets
    422 with the errors in the problem's `errors`, `field: "pipeline"` and a general `detail`
    (D30), creates no run, and leaves the session's previous run alone.
11. **Level files** (D5): the loader refuses a level whose `minimum`, `reasonable` or other
    balance pipeline breaks a rule, naming the file, the pipeline and the first error. This
    replaces its own required-block check. Since `minimum` may use only required blocks (spec
    0004), a level that doesn't require both Build and Prod deploy can't load (D28).
12. **Block numbers** (D27): the loader refuses a block with under 1 minute or under 1 runner.
    Today it accepts 0, which the contract forbids and the engine refuses only once the block
    is used, so item 8 wouldn't hold.

### C. The editor

13. **Opening** (D6, D21): **Play** on a level opens its editor instead of starting a run. The
    header shows the level's name, brief, runner pool and run length, with **Run** and **Back
    to levels**; the palette is on the left, the canvas in the centre, the Problems list on
    the right. There is still no router.
14. **Starting canvas** (D6): Commit and Prod deploy, not connected. Neither can be deleted.
15. **Palette** (D7, D9): every block the level offers except Prod deploy, each with its name,
    minutes, runners and one sentence on what it catches. Required ones are marked "required".
    A placed block is disabled in the palette until it is deleted.
16. **Block text** (D9): the sentence is fixed per block kind in the client, the same on every
    level, with no numbers. Minutes and runners come from the level API.
17. **Placing** (D7): dragging a palette block onto the canvas places it where it is dropped;
    clicking it, or pressing Enter on it, places it in a free spot.
18. **Connecting** (D7): drag from one block's output to another's input, or click one and
    then the other.
19. **Refused gestures** (D15): the editor doesn't create a connection into Commit, out of
    Prod deploy, from a block to itself, or that already exists. Everything else, cycles
    included, can be drawn, and the server reports it.
20. **Deleting** (D7): Delete or Backspace removes the selected blocks and connections. A
    block takes its connections with it.
21. **Moving and Tidy up** (D8): blocks move freely. **Tidy up** arranges them in the run
    view's layers, left to right, with blocks that have no connections in a row underneath
    (D33). Positions are never sent to the server.

### D. Validation in the editor

22. **When** (D17): opening a level validates at once; each change to blocks or connections
    validates 300 ms after the last one. Moving a block or tidying up doesn't validate.
23. **Stale replies**: a change cancels the request in flight, and only a reply for the
    pipeline on screen ever counts. Until it arrives the last problems stay, dimmed (D32).
24. **Run** (D17) is enabled only when the server has found exactly the pipeline on screen
    valid. From a change until its reply the editor shows "Checking…".
25. **Problems list** (D16): `missing_block` errors appear as neutral to-dos ("Still needed:
    …"). All others are red, and what they point at is outlined on the canvas with an icon as
    well as a colour. Selecting a problem highlights what it points at. Changes are announced
    to screen readers.
26. **No answer** (D18): if validation fails in any way (D34), Run stays disabled and the editor
    shows "Can't check your pipeline" with **Try again**. The next change also retries.

### E. Running and coming back

27. **Starting** (D19): Run posts the pipeline on screen and opens the run view. The button is
    disabled while the request is in flight. A 422 with `errors` shows them as in item 25;
    a 429 or another failure shows a message, and the pipeline stays.
28. **After a run** (D20): once a run has ended, is gone, or was ended by a server update, the
    run view offers **Edit pipeline** (the main button), **Run again** (the same pipeline) and
    **Back to levels**.
29. **Keeping the pipeline** (D10): the client keeps each level's blocks, connections and
    positions in memory until the page reloads, through runs and through visits to other
    levels.
30. `web/src/fixtures/pipelines.ts` and its test are deleted (spec 0005 T7).

### F. Tests, CI and docs

31. **Browser test** (D13, D23): Playwright, Chromium only, against the real server binary
    with the built frontend and the sample levels. It opens `sample-linear`, places blocks by
    dragging, draws a cycle and sees the problem, fixes it, runs, and stops once the run clock
    has moved.
32. **(owner)** CI runs the browser test in its own job; `bin/check` runs it, and `--fast`
    skips it (review: `.github/workflows/ci.yml`).
33. **Dependencies** (D12): `@xyflow/react` and, for development, `@playwright/test`, both
    pinned, with reasons in the PR. No layout library, Tailwind or TanStack Query.
34. **Docs:** `ship-it-game.md` (the "comes before" rule, the validator's rules, the level
    flow), `tech-stack.md`, `decisions-log.md` ("Graph meaning" changed by D1), `GLOSSARY.md`
    (**Validator**, **Problem**, **Palette**), `AGENTS.md`, `server/CLAUDE.md` and
    `web/CLAUDE.md` (the new package, Playwright and its commands).

## Out of scope

- Undo and redo, a Clear button, copying a pipeline between levels (D24).
- Connecting blocks by keyboard alone (D7): a known accessibility gap in v1.
- Keeping pipelines across reloads (D10).
- The run view on React Flow (D11): a candidate for day 11, with the landing replay.
- Rate limits and the results screen: day 10. The phone view: day 11. Real levels: day 9.
- The Playwright MCP server: issue #8.

If the editor overruns, cut in this order (D24): Tidy up, click-to-connect (item 18's second
way), highlighting from the Problems list. Never cut: the validator, item 10 and the browser
test.

## Acceptance

- Every item holds. Items 1–31 and 33 are covered by tests or by CI; 32 and 34 by review.
- The owner approved the contract with the spec, before the red tests.
- `code-review` at **high** effort has run and its findings are addressed (D22). `sim-auditor`
  runs only if `internal/sim`, `internal/bot` or golden files change, which isn't expected.
- PR #30 (npm updates) is merged or closed before the implementation starts (D25).
- `bin/check` passes on the owner's machine, and CI is green on the pull request.

## Decisions (owner, 2026-12-26)

D1–D25 are the grilling session's Q1–Q25, all accepted as recommended. D26 and D27 came up
while drafting and are approved with this spec. D28–D31 answer questions `test-writer` raised
while writing the red tests; D32–D34 answer the ones about the editor, settled after the first
implementation.

| # | Decision |
|---|---|
| D1 | "A comes before B" means A lies on **some** path to B, not every path: a block waits for all its inputs, so that is already enough. Changes the design doc |
| D2 | One spec, one PR, one session; no parallel worktrees yet |
| D3 | `POST /api/levels/{id}/validate`: 200 with `{valid, errors}`; errors carry a code, a server-written message, blocks and connections; no rate limit until day 10 |
| D4 | Report every error in a fixed order, without knock-on errors |
| D5 | One validator, in `internal/pipeline`, for the endpoint, `POST /api/runs` and the level loader; tested against `sim.New` |
| D6 | The canvas starts with Commit and Prod deploy, undeletable and not connected; required blocks are marked in the palette, not placed |
| D7 | Drag or click to place and to connect; Delete or Backspace to remove; no keyboard-only connecting |
| D8 | Free positions plus Tidy up, reusing `layers()`; positions stay in the client |
| D9 | What a block catches is fixed client text per kind, without rates |
| D10 | Pipelines are kept in memory per level, until reload |
| D11 | The run view stays as it is |
| D12 | Of the UI libraries, only `@xyflow/react` is added |
| D13 | One Playwright test in CI; the MCP server stays in issue #8 |
| D14 | The rule list in item 2; the Canary rule applies whenever Canary is placed |
| D15 | The editor blocks only meaningless connections; cycles are the server's to report |
| D16 | Missing blocks are neutral to-dos, everything else is red |
| D17 | Run needs the server's approval of exactly the pipeline on screen; opening validates at once |
| D18 | When validation is unreachable, Run stays disabled, with Try again |
| D19 | A 422 from `POST /api/runs` carries the same errors |
| D20 | After a run: Edit pipeline, Run again, Back to levels |
| D21 | Palette left, canvas centre, Problems right; Play opens the editor; no router |
| D22 | `internal/pipeline` stays outside the owner-review zone; `code-review` at high effort |
| D23 | The browser test runs Chromium against the real server and stops once the clock moves |
| D24 | The cut order and the exclusions above |
| D25 | The owner merges or closes PR #30 before the implementation |
| D26 | An untouched canvas reports only missing blocks: a lone Prod gets no `not_connected` |
| D27 | The loader refuses blocks with under 1 minute or under 1 runner |
| D28 | A level that doesn't require both Build and Prod deploy can't load, because its `minimum` pipeline breaks a rule; no separate check |
| D29 | A block that start can't reach is reported even when a cycle leads into it; the cycle's own blocks get only `cycle` |
| D30 | Inside one error: block order, then request order. The 422 keeps `field: "pipeline"` with a general `detail`. A malformed body is 400 even when the level is unknown |
| D31 | Three existing tests (two in `level_test.go`, one in `api_test.go`) expect wording from before the validator; the implementation updates the wording only, and the PR lists the changes |
| D32 | While a check is under way the last problems stay, dimmed, instead of blinking away; Run stays disabled. Relaxes item 23 |
| D33 | Tidy up puts blocks without connections in a row underneath |
| D34 | An undone change still waits for a fresh reply. After a 422 from starting, Run is disabled until the next change. A failed Run again shows its message in the run view, or returns to the editor when the pipeline was refused. Any failed check shows "Can't check your pipeline". Editing is allowed while a run starts: the run uses the pipeline as it was when Run was clicked, and the edits are kept |

## Trade-offs

| # | Trade-off | Why this way |
|---|---|---|
| T1 | "Some path" removes the only rule about Build's position | It matches the engine and real CI, and gives levels more valid solutions. Cost: a simpler validator to show off |
| T2 | Every check is a round trip to the server | The rules can't drift between client and server (Q19). Cost: Run waits about 300 ms plus the round trip after each change |
| T3 | The validator and `sim.New` both check paths and cycles | The core stays safe on its own, and the validator gives messages a player can act on. Item 8 keeps them in agreement |
| T4 | A browser test makes CI and `bin/check` slower | jsdom can't really drag and drop, and dragging is the slice's main interaction |

## Open questions

None.
