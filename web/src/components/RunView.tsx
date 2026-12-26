// The run view (spec 0005 item 37): block cards in graph layers, the clock, the score,
// incidents and the player's two actions.
import type { Level } from '../api/client';
import { nodeName } from '../blocks';
import { formatClock, type BlockJobs, type FeedEvent } from '../game/reducer';
import { useRunStore } from '../game/store';
import { layers } from './layers';

interface Props {
  /** The level's public fields, for runner costs; the gauge is hidden without it. */
  level?: Level;
  /** Leaves the run view (after the end, or when the run is gone). */
  onLeave?: () => void;
  /** Goes back to the editor with this pipeline (spec 0006 item 28). */
  onEdit?: () => void;
  /** Starts another run of the same pipeline. */
  onRunAgain?: () => void;
  /** Another run is being started. */
  starting?: boolean;
  /** Why it couldn't be started. */
  startError?: string | null;
}

export function RunView({ level, onLeave, onEdit, onRunAgain, starting, startError }: Props) {
  const run = useRunStore((s) => s.run);
  const status = useRunStore((s) => s.status);
  const retry = useRunStore((s) => s.retry);
  const rollback = useRunStore((s) => s.rollback);
  const rollbackPending = useRunStore((s) => s.rollbackPending);

  const cost = (kind: string) => level?.blocks.find((b) => b.kind === kind)?.runners ?? 1;
  const inUse = Object.entries(run.blocks).reduce(
    (n, [kind, jobs]) => n + jobs.running.length * cost(kind),
    0,
  );

  const whatNext = (
    <>
      {onEdit && (
        <button type="button" onClick={onEdit} disabled={starting}>
          Edit pipeline
        </button>
      )}
      {onRunAgain && (
        <button type="button" className="secondary" onClick={onRunAgain} disabled={starting}>
          Run again
        </button>
      )}
      {onLeave && (
        <button type="button" className="secondary" onClick={onLeave} disabled={starting}>
          Back to levels
        </button>
      )}
    </>
  );

  return (
    <main className="run">
      <header className="run-header">
        <span className="clock">{formatClock(run.tick, run.ticksPerMinute)}</span>
        <span className="score">Score: {run.score}</span>
        {level && (
          <span className="runners">
            Runners: {inUse} / {level.runners}
          </span>
        )}
        <span className="deploys">Live deploys: {run.deploys}</span>
      </header>

      {status === 'reconnecting' && (
        <p className="banner" role="status">
          Reconnecting…
        </p>
      )}
      {status === 'ended' && (
        <div className="banner" role="status">
          <p>
            Run over. Score: {run.result?.score ?? run.score}
            {run.result && ` · ${run.result.stars} of 3 stars · ${run.result.deploys} deploys`}
          </p>
          {whatNext}
        </div>
      )}
      {status === 'updated' && (
        <div className="banner banner-bad" role="status">
          <p>Server updated — this run won't count.</p>
          {whatNext}
        </div>
      )}
      {status === 'gone' && (
        <div className="banner banner-bad" role="status">
          <p>This run is gone.</p>
          {whatNext}
        </div>
      )}
      {startError && (
        <p className="error" role="alert">
          {startError}
        </p>
      )}
      {run.activeIncidents.length > 0 && (
        <div className="banner banner-bad" role="alert">
          <p>Incident in prod! Users are affected.</p>
          <button type="button" onClick={rollback} disabled={rollbackPending}>
            Roll back
          </button>
        </div>
      )}

      <div className="pipeline">
        {run.pipeline &&
          layers(run.pipeline).map((layer, i) => (
            <div className="layer" key={i}>
              {layer.map((kind) => (
                <BlockCard
                  key={kind}
                  kind={kind}
                  jobs={run.blocks[kind]}
                  onRetry={(commit) => retry({ commit, block: kind })}
                />
              ))}
            </div>
          ))}
      </div>

      <ol className="feed" aria-label="Events">
        {[...run.feed].reverse().map((e, i) => (
          <li key={run.feed.length - i}>
            {formatClock(e.tick, run.ticksPerMinute)} {describe(e)}
          </li>
        ))}
      </ol>
    </main>
  );
}

function BlockCard({
  kind,
  jobs,
  onRetry,
}: {
  kind: string;
  jobs?: BlockJobs;
  onRetry: (commit: number) => void;
}) {
  return (
    <section className="block" aria-label={kind}>
      <h3>{nodeName(kind)}</h3>
      <ul className="jobs">
        {jobs?.running.map((j) => (
          <li key={`r${j.commit}`} className="job job-running">
            #{j.commit} running
          </li>
        ))}
        {jobs?.queued.map((j) => (
          <li key={`q${j.commit}`} className="job job-queued">
            #{j.commit} queued
          </li>
        ))}
        {jobs?.failed.map((j) => (
          <li key={`f${j.commit}`} className="job job-failed">
            #{j.commit} failed{' '}
            <button type="button" onClick={() => onRetry(j.commit)}>
              Retry
            </button>
          </li>
        ))}
      </ul>
    </section>
  );
}

function describe(e: FeedEvent): string {
  const commit = e.commit ? `#${e.commit}` : '';
  const block = e.block ? nodeName(e.block) : '';
  switch (e.kind) {
    case 'commit_arrived':
      return `Commit ${commit} arrived`;
    case 'job_failed':
      return `${block} failed on ${commit}`;
    case 'commit_rejected':
      return `${commit} rejected: a bug was caught`;
    case 'commit_deployed':
      return `${commit} deployed`;
    case 'commit_dropped':
      return `${commit} dropped`;
    case 'incident_started':
      return `Incident from ${commit}`;
    case 'incident_resolved':
      return `Incident from ${commit} resolved`;
    case 'rollback':
      return `Rolled back ${commit}`;
    case 'retry':
      return `Retrying ${block} on ${commit}`;
    case 'command_rejected':
      return `Not possible: ${e.reason ?? ''}`;
    case 'run_ended':
      return 'Run ended';
    default:
      return [e.kind.replace(/_/g, ' '), block, commit].filter(Boolean).join(' ');
  }
}
