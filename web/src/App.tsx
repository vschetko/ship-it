import { useEffect, useState } from 'react';
import { fetchHealth, type Health } from './api/health';

type ServerState =
  { kind: 'loading' } | { kind: 'up'; health: Health } | { kind: 'down'; error: string };

export function App() {
  const [server, setServer] = useState<ServerState>({ kind: 'loading' });

  useEffect(() => {
    const ctrl = new AbortController();
    fetchHealth(ctrl.signal)
      .then((health) => setServer({ kind: 'up', health }))
      .catch((err: unknown) => {
        if (ctrl.signal.aborted) return;
        setServer({ kind: 'down', error: err instanceof Error ? err.message : String(err) });
      });
    return () => ctrl.abort();
  }, []);

  return (
    <main className="landing">
      <h1>Ship It!</h1>
      <p className="tagline">Build the pipeline. Survive the deploys.</p>
      <p className="status" role="status">
        {server.kind === 'loading' && 'Checking the server…'}
        {server.kind === 'up' &&
          `Server ${server.health.status} · version ${server.health.version}`}
        {server.kind === 'down' && `Server unreachable (${server.error})`}
      </p>
      <p className="soon">The game is under construction. Follow along on GitHub.</p>
      <a href="https://github.com/vschetko/ship-it">github.com/vschetko/ship-it</a>
    </main>
  );
}
