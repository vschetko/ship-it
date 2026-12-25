// Spec 0005 items 36 and 37: the reducer and the game clock.
import { describe, expect, it } from 'vitest';
import type { Event } from '../protocol/generated';
import type { ServerMessage } from '../protocol/messages';
import { formatClock, initialRunState, reduce, type RunState } from './reducer';
import { pipeline, result, runStarted, tick } from './testdata/messages';

function freeze<T>(value: T): T {
  if (value && typeof value === 'object') {
    Object.values(value).forEach(freeze);
    Object.freeze(value);
  }
  return value;
}

/** Feeds messages through the reducer, frozen so a mutation throws. */
function feed(...messages: ServerMessage[]): RunState {
  return messages.reduce((s, m) => reduce(freeze(s), freeze(structuredClone(m))), initialRunState);
}

/** run_started, then one tick per list of events. */
function after(...ticks: Event[][]): RunState {
  return feed(runStarted(), ...ticks.map((events, i) => tick(i, events)));
}

const job = (kind: string, commit = 1, block = 'lint', attempt = 1): Event => ({
  kind,
  commit,
  block,
  attempt,
});
const ref = { commit: 1, attempt: 1 };
const empty = { queued: [], running: [], failed: [] };

describe('reduce (item 36)', () => {
  it('sets up the run on run_started, with no jobs in any block', () => {
    const s = feed(runStarted());
    expect(s).toMatchObject({
      runId: 'run-1',
      level: 'sample-linear',
      pipeline,
      endTick: 600,
      ticksPerMinute: 10,
      tick: 0,
      lastSeq: 1,
      score: 0,
      activeIncidents: [],
      deploys: 0,
      result: null,
    });
    expect(s.blocks).toEqual({ lint: empty, unit: empty, build: empty, prod: empty });
  });

  it('sets tick, score and lastSeq on every tick', () => {
    const s = feed(runStarted(), tick(0), tick(1, [], -7));
    expect([s.tick, s.score, s.lastSeq]).toEqual([1, -7, 3]);
  });

  it('moves a job from queued to running to done', () => {
    expect(after([job('job_queued')]).blocks.lint).toEqual({ ...empty, queued: [ref] });
    expect(after([job('job_queued'), job('job_started')]).blocks.lint).toEqual({
      ...empty,
      running: [ref],
    });
    expect(
      after([job('job_queued'), job('job_started')], [job('job_completed')]).blocks.lint,
    ).toEqual(empty);
  });

  const failed = [job('job_queued'), job('job_started'), job('job_failed')];

  it('moves a failed job to failed, and a retry takes it out', () => {
    expect(after(failed).blocks.lint).toEqual({ ...empty, failed: [ref] });
    expect(
      after(failed, [job('retry', 1, 'lint', 2), job('job_queued', 1, 'lint', 2)]).blocks.lint,
    ).toEqual({ ...empty, queued: [{ commit: 1, attempt: 2 }] });
    expect(after(failed, [job('retry', 1, 'lint', 2)]).blocks.lint).toEqual(empty);
  });

  it.each([
    ['queued', [job('job_queued')]],
    ['running', [job('job_queued'), job('job_started')]],
  ])('removes a cancelled job that is %s', (_, events) => {
    expect(after(events, [job('job_cancelled')]).blocks.lint).toEqual(empty);
  });

  it("removes a dropped commit's failed jobs in every block, and only that commit's", () => {
    const s = after(
      [
        ...failed,
        job('job_queued', 2),
        job('job_started', 2),
        job('job_failed', 2),
        job('job_queued', 1, 'unit'),
        job('job_started', 1, 'unit'),
        job('job_failed', 1, 'unit'),
      ],
      [{ kind: 'commit_dropped', commit: 1, block: 'lint' }],
    );
    expect(s.blocks.lint).toEqual({ ...empty, failed: [{ commit: 2, attempt: 1 }] });
    expect(s.blocks.unit).toEqual(empty);
  });

  it('tracks active incidents and deploys', () => {
    const deployed: Event = { kind: 'commit_deployed', commit: 1 };
    const started: Event = { kind: 'incident_started', commit: 1, incident: 1 };
    expect(after([deployed, started])).toMatchObject({ deploys: 1, activeIncidents: [1] });
    expect(
      after(
        [deployed, started],
        [
          { kind: 'rollback', commit: 1 },
          { kind: 'incident_resolved', commit: 1, incident: 1 },
        ],
      ),
    ).toMatchObject({ deploys: 0, activeIncidents: [] });
  });

  it('keeps the result of run_ended', () => {
    expect(after([{ kind: 'run_ended', result }]).result).toEqual(result);
  });

  it('keeps the last 50 events in the feed', () => {
    const events = Array.from({ length: 60 }, (_, i): Event => ({
      kind: 'commit_arrived',
      commit: i + 1,
    }));
    const s = after(events.slice(0, 30), events.slice(30));
    expect(s.feed).toHaveLength(50);
    expect(s.feed.map((e) => e.commit).sort((a = 0, b = 0) => a - b)).toEqual(
      events.slice(10).map((e) => e.commit),
    );
  });

  it('ignores a message it has already seen', () => {
    const deployed = tick(0, [{ kind: 'commit_deployed', commit: 1 }], 10);
    const s = feed(runStarted(), deployed, tick(1), deployed, runStarted());
    expect([s.deploys, s.tick, s.lastSeq, s.feed.length]).toEqual([1, 1, 3, 1]);
  });
});

describe('formatClock (item 37)', () => {
  it.each([
    [0, '09:00'],
    [9, '09:00'],
    [10, '09:01'],
    [599, '09:59'],
    [600, '10:00'],
  ])('tick %i is %s', (t, clock) => {
    expect(formatClock(t, 10)).toBe(clock);
  });
});
