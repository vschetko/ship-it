# Ship It!

A 5-minute release-engineering game: build a CI/CD pipeline that catches buggy commits,
then keep production alive while they flow through it. **Built AI-first:** agents write the
code; the owner designs, decides and reviews ([ADR 0003](docs/adr/0003-how-agents-build-ship-it.md)).

> Status: days 7–8 done. You can pick a sample level, build its pipeline in the editor while
> the server checks it, and play a live run: retry failed jobs, roll back incidents, and
> resume after a dropped connection. The real levels and the tutorial come next (day 9).

## Run it

```bash
docker compose up --build    # → http://localhost:8080
```

For development, run `cd server && go run ./cmd/server` and `cd web && npm install && npm run dev`.
See [AGENTS.md](AGENTS.md) for every command.

## Read more

- [The game design](docs/ship-it-game.md) and the [tech stack](docs/tech-stack.md)
- [Every decision, with its reason](docs/decisions-log.md)
- ADRs:
  - [deterministic simulation core](docs/adr/0001-deterministic-simulation-core.md)
  - [hosting](docs/adr/0002-hosting-on-the-shared-vps.md)
  - [how agents build it](docs/adr/0003-how-agents-build-ship-it.md)
- [Specs](docs/specs/) and the [PR log](docs/pr-log.md)

## Licence

MIT
