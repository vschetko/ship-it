# web/ — frontend conventions

- React + TypeScript + Vite. TypeScript is strict; avoid `any`. Narrow unknown data at the
  boundary instead.
- `src/protocol/generated.ts` is generated from Go by `tygo`. Change the Go types and
  regenerate; never edit this file by hand.
- Server data:
  - REST through the typed client (TanStack Query, from the OpenAPI slice onward);
  - live game state through the event-source interface into the store (Zustand, from day
    5). The live WebSocket and recorded replays both feed the same interface.
- Components are function components with hooks. One component per file, named like the file.
- Tests: Vitest + React Testing Library for components (`*.test.tsx` next to the code);
  Playwright user journeys in `e2e/`. Query by role and visible text, as a user would.
- Desktop-first. Phones get the view-only landing page (Q24).
- `npm run lint`, `npm run typecheck`, `npm test` and `npm run build` must pass before a PR.
