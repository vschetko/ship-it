import { useEffect, useState } from 'react';
import { ApiError, listLevels, startRun, type Level } from './api/client';
import { fetchHealth, type Health } from './api/health';
import { LevelList } from './components/LevelList';
import { RunView } from './components/RunView';
import { fixturePipelines } from './fixtures/pipelines';
import { liveSource } from './game/liveSource';
import { useRunStore } from './game/store';

type ServerState =
  { kind: 'loading' } | { kind: 'up'; health: Health } | { kind: 'down'; error: string };

const message = (err: unknown) => (err instanceof Error ? err.message : String(err));

// Two screens, switched by the run store's state: no router yet (spec 0005 item 33, D22).
export function App() {
  const [server, setServer] = useState<ServerState>({ kind: 'loading' });
  const [levels, setLevels] = useState<Level[]>([]);
  const [playing, setPlaying] = useState<Level | null>(null);
  const [starting, setStarting] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const status = useRunStore((s) => s.status);
  const attach = useRunStore((s) => s.attach);
  const detach = useRunStore((s) => s.detach);

  useEffect(() => {
    const ctrl = new AbortController();
    fetchHealth(ctrl.signal)
      .then((health) => setServer({ kind: 'up', health }))
      .catch((err: unknown) => {
        if (ctrl.signal.aborted) return;
        setServer({ kind: 'down', error: message(err) });
      });
    listLevels()
      .then((list) => {
        if (!ctrl.signal.aborted) setLevels(list);
      })
      .catch((err: unknown) => {
        if (!ctrl.signal.aborted) setError(`Couldn't load the levels (${message(err)})`);
      });
    return () => ctrl.abort();
  }, []);

  async function start(levelId: string) {
    const pipeline = fixturePipelines[levelId];
    if (!pipeline) {
      setError(`No pipeline for ${levelId} yet`);
      return;
    }
    setStarting(levelId);
    setError(null);
    try {
      const run = await startRun(levelId, pipeline);
      setPlaying(levels.find((l) => l.id === levelId) ?? null);
      attach(liveSource({ runId: run.id }));
    } catch (err) {
      setError(
        err instanceof ApiError && err.status === 429
          ? 'Too many runs from your network. Finish one first.'
          : `Couldn't start the run (${message(err)})`,
      );
    } finally {
      setStarting(null);
    }
  }

  if (status !== 'idle') {
    return (
      <RunView
        level={playing ?? undefined}
        onLeave={() => {
          detach();
          setPlaying(null);
        }}
      />
    );
  }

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
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      <LevelList levels={levels} onStart={(id) => void start(id)} starting={starting} />
      <a href="https://github.com/vschetko/ship-it">github.com/vschetko/ship-it</a>
    </main>
  );
}
