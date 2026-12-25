// The run reducer (spec 0005 item 36): one pure function turns server messages into the
// view state. Live and recorded sources feed it alike.
import type { Event, Pipeline, Result } from '../protocol/generated';
import type { ServerMessage } from '../protocol/messages';

/** One attempt of one commit's job in a block. */
export interface JobRef {
  commit: number;
  attempt: number;
}

export interface BlockJobs {
  queued: JobRef[];
  running: JobRef[];
  failed: JobRef[];
}

/** An event in the feed, with the tick it happened at. */
export type FeedEvent = Event & { tick: number };

export interface RunState {
  runId: string | null;
  level: string | null;
  pipeline: Pipeline | null;
  endTick: number;
  ticksPerMinute: number;
  tick: number;
  lastSeq: number;
  score: number;
  blocks: Record<string, BlockJobs>;
  activeIncidents: number[];
  /** Deploys still live: deployed and not rolled back. */
  deploys: number;
  /** The last FEED_SIZE events, oldest first. */
  feed: FeedEvent[];
  result: Result | null;
}

export const FEED_SIZE = 50;

export const initialRunState: RunState = {
  runId: null,
  level: null,
  pipeline: null,
  endTick: 0,
  ticksPerMinute: 10,
  tick: 0,
  lastSeq: 0,
  score: 0,
  blocks: {},
  activeIncidents: [],
  deploys: 0,
  feed: [],
  result: null,
};

const emptyJobs: BlockJobs = { queued: [], running: [], failed: [] };

export function reduce(state: RunState, message: ServerMessage): RunState {
  if (message.seq <= state.lastSeq) return state; // a resume may re-send what we have
  switch (message.type) {
    case 'run_started': {
      const p = message.payload;
      return {
        ...initialRunState,
        runId: p.runId,
        level: p.level,
        pipeline: p.pipeline,
        endTick: p.endTick,
        ticksPerMinute: p.ticksPerMinute,
        lastSeq: message.seq,
        blocks: Object.fromEntries(p.pipeline.blocks.map((b) => [b, emptyJobs])),
      };
    }
    case 'tick': {
      let next: RunState = {
        ...state,
        tick: message.tick,
        score: message.payload.score,
        lastSeq: message.seq,
      };
      for (const event of message.payload.events) next = apply(next, event);
      const feed = [
        ...state.feed,
        ...message.payload.events.map((e) => ({ ...e, tick: message.tick })),
      ];
      return { ...next, feed: feed.slice(-FEED_SIZE) };
    }
  }
}

const without = (jobs: JobRef[], commit: number) => jobs.filter((j) => j.commit !== commit);

/** Applies one engine event to the jobs, incidents, deploys and result. */
function apply(state: RunState, e: Event): RunState {
  const commit = e.commit ?? 0;
  const ref: JobRef = { commit, attempt: e.attempt ?? 1 };
  const update = (change: (jobs: BlockJobs) => BlockJobs): RunState => {
    if (!e.block) return state;
    const jobs = state.blocks[e.block] ?? emptyJobs;
    return { ...state, blocks: { ...state.blocks, [e.block]: change(jobs) } };
  };
  switch (e.kind) {
    case 'job_queued':
      return update((j) => ({ ...j, queued: [...j.queued, ref] }));
    case 'job_started':
      return update((j) => ({
        ...j,
        queued: without(j.queued, commit),
        running: [...j.running, ref],
      }));
    case 'job_completed':
      return update((j) => ({ ...j, running: without(j.running, commit) }));
    case 'job_failed':
      return update((j) => ({
        ...j,
        running: without(j.running, commit),
        failed: [...j.failed, ref],
      }));
    case 'job_cancelled':
      return update((j) => ({
        queued: without(j.queued, commit),
        running: without(j.running, commit),
        failed: without(j.failed, commit),
      }));
    case 'retry':
      return update((j) => ({ ...j, failed: without(j.failed, commit) }));
    case 'commit_dropped':
    case 'commit_rejected': {
      // A dropped or rejected commit is over: none of its failed jobs, in any block, can be
      // retried (the engine sends one drop event, for the job that timed out).
      const blocks = Object.fromEntries(
        Object.entries(state.blocks).map(([b, j]) => [
          b,
          { ...j, failed: without(j.failed, commit) },
        ]),
      );
      return { ...state, blocks };
    }
    case 'commit_deployed':
      return { ...state, deploys: state.deploys + 1 };
    case 'rollback':
      return { ...state, deploys: Math.max(0, state.deploys - 1) };
    case 'incident_started':
      return e.incident === undefined
        ? state
        : { ...state, activeIncidents: [...state.activeIncidents, e.incident] };
    case 'incident_resolved':
      return { ...state, activeIncidents: state.activeIncidents.filter((i) => i !== e.incident) };
    case 'run_ended':
      return { ...state, result: e.result ?? null };
    default:
      return state;
  }
}

/** The game clock: the run starts at 09:00, one game minute per ticksPerMinute ticks. */
export function formatClock(tick: number, ticksPerMinute: number): string {
  const minutes = 9 * 60 + Math.floor(tick / Math.max(1, ticksPerMinute));
  const hh = String(Math.floor(minutes / 60)).padStart(2, '0');
  const mm = String(minutes % 60).padStart(2, '0');
  return `${hh}:${mm}`;
}
