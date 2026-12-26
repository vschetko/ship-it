# server/ — Go conventions

- Module `github.com/vschetko/ship-it/server`. The Go toolchain is pinned in `go.mod`.
  Use the standard library first; each new dependency needs a reason in the PR.
- Layout:
  - `cmd/server`: the main binary;
  - `internal/<area>`: one package per concern: `sim` (the deterministic core),
    `simrules`, `bot`, `balance`, `level`, `pipeline` (the validator), `game` (run registry, goroutine per game),
    `httpapi` (routes, guest sessions, run socket), `api` (generated from
    `api/openapi.yaml`), `protocol` (WebSocket wire types), `clock`, `config`, `webui`;
    later `store`;
  - `cmd/balance`: the balance tool, from day 2.
- `internal/sim` follows the determinism rules in `/AGENTS.md`. The rest of the server is
  where concurrency lives: goroutine per game, `context` for lifetimes, channels between
  goroutines.
- Every goroutine has an owner that cancels it and waits for it (`context` plus
  `errgroup` or `WaitGroup`). `go test -race ./...` stays clean.
- Handlers take their dependencies through a struct, not globals. Configuration comes from
  environment variables, read once in `main`.
- Logging: `log/slog` JSON. Use a structured key per value (`slog.Int("seq", n)`), not
  formatted strings.
- Errors: wrap with `%w` and context (`fmt.Errorf("accept websocket: %w", err)`). Return
  them; don't log and return the same error.
- Tests: table-driven, in the same package unless testing the public API, with
  `httptest` for HTTP and WebSocket.
- The protocol types in `internal/protocol` are the source of truth for TypeScript. After
  changing them, run `tygo generate` and commit `web/src/protocol/generated.ts`.
