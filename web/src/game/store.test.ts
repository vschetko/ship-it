// Spec 0005 items 33 and 36: live and recorded sources feed one reducer through the store.
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ServerMessage } from '../protocol/messages';
import { recordedSource } from './recordedSource';
import { initialRunState } from './reducer';
import type { RunSource, SourceStatus } from './source';
import { useRunStore } from './store';
import { runStarted, tick } from './testdata/messages';

function fakeSource() {
  let message: (m: ServerMessage) => void = () => {};
  let status: (s: SourceStatus) => void = () => {};
  const unsubscribe = vi.fn();
  const send = vi.fn();
  const close = vi.fn();
  const source: RunSource = {
    subscribe(onMessage, onStatus) {
      message = onMessage;
      status = onStatus;
      return unsubscribe;
    },
    send,
    close,
  };
  return {
    source,
    send,
    close,
    emit: (m: ServerMessage) => message(m),
    report: (s: SourceStatus) => status(s),
  };
}

const state = () => useRunStore.getState();

afterEach(() => state().detach());

describe('useRunStore (item 36)', () => {
  it('starts idle with an empty run', () => {
    expect(state().status).toBe('idle');
    expect(state().run).toEqual(initialRunState);
  });

  it('reduces the messages of its source and keeps its status', () => {
    const f = fakeSource();
    state().attach(f.source);
    f.report('connected');
    f.emit(runStarted());
    f.emit(tick(0, [], 5));
    expect(state().status).toBe('connected');
    expect(state().run).toMatchObject({ runId: 'run-1', score: 5, lastSeq: 2 });
  });

  it('takes a recorded source too', () => {
    state().attach(recordedSource([runStarted(), tick(0, [], 3)], { tickMs: 0 }));
    expect(state().run).toMatchObject({ runId: 'run-1', score: 3 });
    expect(state().status).toBe('ended');
  });

  it('replaces the previous source and resets the run', () => {
    const a = fakeSource();
    const b = fakeSource();
    state().attach(a.source);
    a.emit(runStarted());
    state().attach(b.source);
    expect(a.close).toHaveBeenCalled();
    expect(state().run).toEqual(initialRunState);
    a.emit(runStarted());
    expect(state().run).toEqual(initialRunState);
  });

  it('sends retry and rollback through the source', () => {
    const f = fakeSource();
    state().attach(f.source);
    state().retry({ commit: 2, block: 'unit' });
    state().rollback();
    expect(f.send.mock.calls).toEqual([
      [{ kind: 'retry', job: { commit: 2, block: 'unit' } }],
      [{ kind: 'rollback' }],
    ]);
  });

  it('closes its source on detach', () => {
    const f = fakeSource();
    state().attach(f.source);
    state().detach();
    expect(f.close).toHaveBeenCalled();
  });
});
