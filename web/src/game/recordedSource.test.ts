// Spec 0005 item 35: the recorded event source.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ServerMessage } from '../protocol/messages';
import { recordedSource } from './recordedSource';
import type { SourceStatus } from './source';
import { runStarted, tick } from './testdata/messages';

const recording = [runStarted(), ...Array.from({ length: 19 }, (_, i) => tick(i))];

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

function play(opts?: { tickMs?: number }) {
  const source = recordedSource(recording, opts);
  const messages: ServerMessage[] = [];
  const statuses: SourceStatus[] = [];
  source.subscribe(
    (m) => messages.push(m),
    (s) => statuses.push(s),
  );
  return { source, messages, statuses };
}

describe('recordedSource (item 35)', () => {
  it.each([
    [undefined, 100],
    [{ tickMs: 30 }, 30],
  ])('plays one message per tick (%o)', (opts, ms) => {
    const { messages, statuses } = play(opts);
    vi.advanceTimersByTime(10 * ms);
    expect(messages.length).toBeGreaterThanOrEqual(10);
    expect(messages.length).toBeLessThanOrEqual(11);
    vi.advanceTimersByTime(30 * ms);
    expect(messages).toEqual(recording);
    expect(statuses.at(-1)).toBe('ended');
  });

  it('with tickMs 0 delivers everything in subscribe, then reports ended', () => {
    const { messages, statuses } = play({ tickMs: 0 });
    expect(messages).toEqual(recording);
    expect(statuses.at(-1)).toBe('ended');
  });

  it('has no send', () => {
    expect(recordedSource(recording).send).toBeUndefined();
  });

  it('stops playing on close()', () => {
    const { source, messages } = play();
    vi.advanceTimersByTime(300);
    const n = messages.length;
    source.close();
    vi.advanceTimersByTime(5000);
    expect(messages).toHaveLength(n);
  });
});
