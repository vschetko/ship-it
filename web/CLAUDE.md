# web/ — frontend conventions

- React + TypeScript + Vite. TypeScript is strict; avoid `any`. Narrow unknown data at the
  boundary instead.
- `src/protocol/generated.ts` is generated from Go by `tygo`. Change the Go types and
  regenerate; never edit this file by hand.
- Server data:
  - REST through the typed client in `src/api/client.ts` (`openapi-fetch`, types generated
    into `src/api/generated.ts` by `npm run generate:api`; never edit that file). TanStack
    Query is planned for caching but not adopted yet;
  - live game state through the event-source interface into the Zustand store
    (`src/game/`). The live WebSocket and recorded replays both feed the same reducer.
- The pipeline editor: `src/components/Editor.tsx` and its parts, with its state in
  `src/editor/` (one draft per level). The pipeline rules live on the server only; the client
  never decides whether a pipeline is valid.
- Styling is plain CSS in `src/styles.css` (spec 0005 D9); Tailwind is planned but not
  adopted yet.
- Components are function components with hooks. One component per file, named like the file.
- Tests: Vitest + React Testing Library for components (`*.test.tsx` next to the code);
  Playwright journeys in `e2e/` (`npm run test:e2e`) for what needs a real browser, such as
  dragging. Query by role and visible text, as a user would.
- Desktop-first. Phones get the view-only landing page (Q24).
- `npm run lint`, `npm run typecheck`, `npm test` and `npm run build` must pass before a PR.
