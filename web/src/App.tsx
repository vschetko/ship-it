import { useEffect, useRef, useState } from 'react';
import {
  ApiError,
  listLevels,
  startRun,
  type Level,
  type Pipeline,
  type PipelineError,
} from './api/client';
import { fetchHealth, type Health } from './api/health';
import { Editor } from './components/Editor';
import { LevelList } from './components/LevelList';
import { RunView } from './components/RunView';
import { liveSource } from './game/liveSource';
import { useRunStore } from './game/store';

type ServerState =
  { kind: 'loading' } | { kind: 'up'; health: Health } | { kind: 'down'; error: string };

const message = (err: unknown) => (err instanceof Error ? err.message : String(err));

/** What the player is working on: a level, and the pipeline of its latest run. */
interface Playing {
  level: Level;
  ran?: Pipeline;
}

// Three screens: the level list, the editor and the run view. No router yet (spec 0005 D22,
// spec 0006 D21).
export function App() {
  const [server, setServer] = useState<ServerState>({ kind: 'loading' });
  const [levels, setLevels] = useState<Level[]>([]);
  const [playing, setPlaying] = useState<Playing | null>(null);
  const [starting, setStarting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [startError, setStartError] = useState<string | null>(null);
  const inFlight = useRef(false);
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

  /** Starts a run; returns the rules the server says the pipeline breaks, if any. */
  async function start(level: Level, pipeline: Pipeline): Promise<PipelineError[]> {
    // Checked at once: a double click can't start two runs before a re-render.
    if (inFlight.current) return [];
    inFlight.current = true;
    setStarting(true);
    setStartError(null);
    try {
      const run = await startRun(level.id, pipeline);
      setPlaying({ level, ran: pipeline });
      attach(liveSource({ runId: run.id }));
    } catch (err) {
      if (err instanceof ApiError && err.errors?.length) return err.errors;
      setStartError(
        err instanceof ApiError && err.status === 429
          ? 'Too many runs from your network. Finish one first.'
          : `Couldn't start the run (${message(err)})`,
      );
    } finally {
      inFlight.current = false;
      setStarting(false);
    }
    return [];
  }

  /** Opens a level's editor (item 13). */
  function open(levelId: string) {
    const level = levels.find((l) => l.id === levelId);
    if (level) setPlaying({ level });
  }

  /** Back to the editor, whose opening check shows what is wrong now, if anything. */
  function edit() {
    setStartError(null);
    detach();
  }

  function leave() {
    edit();
    setPlaying(null);
  }

  async function runAgain({ level, ran }: Playing) {
    if (ran && (await start(level, ran)).length > 0) edit();
  }

  if (status !== 'idle') {
    return (
      <RunView
        level={playing?.level}
        onLeave={leave}
        onEdit={edit}
        onRunAgain={playing ? () => void runAgain(playing) : undefined}
        starting={starting}
        startError={startError}
      />
    );
  }

  if (playing) {
    return (
      <Editor
        level={playing.level}
        starting={starting}
        startError={startError}
        onRun={(pipeline) => start(playing.level, pipeline)}
        onLeave={leave}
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
      <LevelList levels={levels} onStart={open} />
      <a href="https://github.com/vschetko/ship-it">github.com/vschetko/ship-it</a>
    </main>
  );
}
