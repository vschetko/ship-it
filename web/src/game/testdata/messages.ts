// Wire messages for the spec 0005 web tests.
import type { Event, Result } from '../../protocol/generated';
import type { ServerMessage } from '../../protocol/messages';

export const pipeline = {
  blocks: ['lint', 'unit', 'build', 'prod'],
  edges: [
    ['start', 'lint'],
    ['lint', 'unit'],
    ['unit', 'build'],
    ['build', 'prod'],
  ],
};

export function runStarted(
  p: { blocks: string[]; edges: string[][] } = pipeline,
  instance = 'inst-a',
): ServerMessage {
  return {
    type: 'run_started',
    seq: 1,
    tick: 0,
    payload: {
      runId: 'run-1',
      level: 'sample-linear',
      pipeline: p,
      endTick: 600,
      ticksPerMinute: 10,
      instance,
    },
  };
}

/** The tick message for a tick: seq 1 is run_started, so tick 0 has seq 2. */
export function tick(t: number, events: Event[] = [], score = 0): ServerMessage {
  return { type: 'tick', seq: t + 2, tick: t, payload: { events, score } };
}

export const result: Result = {
  score: 42,
  stars: 1,
  deploys: 5,
  revertedDeploys: 0,
  rejected: 1,
  dropped: 0,
  downtimeMinutes: 0,
  bugsInProd: {},
  caught: {},
  deployFrequency: 5,
};
