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

  it('allows one rollback in flight', () => {
    const f = fakeSource();
    state().attach(f.source);
    f.report('connected');
    f.emit(runStarted());
    state().rollback();
    state().rollback(); // a double click, before any re-render
    expect(f.send).toHaveBeenCalledTimes(1);
    expect(state().rollbackPending).toBe(true);
  });

  it.each([
    ['a rollback event', tick(0, [{ kind: 'rollback', commit: 1 }])],
    [
      "a rollback's command_rejected",
      tick(0, [{ kind: 'command_rejected', reason: 'no live deploy to roll back' }]),
    ],
  ])('clears the rollback in flight on %s', (_, message) => {
    const f = fakeSource();
    state().attach(f.source);
    f.report('connected');
    f.emit(runStarted());
    state().rollback();
    f.emit(message);
    expect(state().rollbackPending).toBe(false);
    state().rollback();
    expect(f.send).toHaveBeenCalledTimes(2);
  });

  it("keeps the rollback in flight on a retry's command_rejected", () => {
    const f = fakeSource();
    state().attach(f.source);
    f.report('connected');
    f.emit(runStarted());
    state().rollback();
    f.emit(
      tick(0, [
        { kind: 'command_rejected', commit: 4, block: 'unit', reason: 'no failed job to retry' },
      ]),
    );
    expect(state().rollbackPending).toBe(true);
  });

  it('clears the rollback in flight when the connection is lost', () => {
    const f = fakeSource();
    state().attach(f.source);
    f.report('connected');
    state().rollback();
    f.report('reconnecting');
    expect(state().rollbackPending).toBe(false);
  });

  it('closes its source on detach', () => {
    const f = fakeSource();
    state().attach(f.source);
    state().detach();
    expect(f.close).toHaveBeenCalled();
  });
});
