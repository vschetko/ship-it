// Spec 0005 item 37: the run view.
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { RunSource, SourceStatus } from '../game/source';
import { useRunStore } from '../game/store';
import { result, runStarted, tick } from '../game/testdata/messages';
import type { ServerMessage } from '../protocol/messages';
import { RunView } from './RunView';

function show(p?: { blocks: string[]; edges: string[][] }, onLeave?: () => void) {
  let message: (m: ServerMessage) => void = () => {};
  let status: (s: SourceStatus) => void = () => {};
  const send = vi.fn();
  const source: RunSource = {
    subscribe(onMessage, onStatus) {
      message = onMessage;
      status = onStatus;
      return () => {};
    },
    send,
    close() {},
  };
  act(() => useRunStore.getState().attach(source));
  render(<RunView onLeave={onLeave} />);
  const emit = (m: ServerMessage) => act(() => message(m));
  const report = (s: SourceStatus) => act(() => status(s));
  report('connected');
  emit(runStarted(p));
  return { emit, report, send };
}

afterEach(() => act(() => useRunStore.getState().detach()));

const failedJob = (commit: number) =>
  ['job_queued', 'job_started', 'job_failed'].map((kind) => ({
    kind,
    commit,
    block: 'unit',
    attempt: 1,
  }));

describe('RunView', () => {
  it('shows the game clock and the score', () => {
    const { emit } = show();
    emit(tick(0));
    expect(screen.getByText(/09:00/)).toBeInTheDocument();
    expect(screen.getByText(/Score: 0/)).toBeInTheDocument();
    emit(tick(125, [], -4));
    expect(screen.getByText(/09:12/)).toBeInTheDocument();
    expect(screen.getByText(/Score: -4/)).toBeInTheDocument();
  });

  it('shows a card per block, in graph layers', () => {
    const blocks = ['prod', 'canary', 'build', 'security', 'integration', 'unit', 'lint'];
    const edges = [
      ['start', 'lint'],
      ['lint', 'unit'],
      ['lint', 'integration'],
      ['lint', 'security'],
      ['unit', 'build'],
      ['integration', 'build'],
      ['security', 'build'],
      ['build', 'canary'],
      ['canary', 'prod'],
    ];
    show({ blocks, edges });
    const cards = blocks.map((kind) => ({ kind, card: screen.getByLabelText(kind) }));
    const order = cards
      .sort((a, b) =>
        a.card.compareDocumentPosition(b.card) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1,
      )
      .map((c) => c.kind);
    expect(order[0]).toBe('lint');
    expect(order.slice(1, 4).sort()).toEqual(['integration', 'security', 'unit']);
    expect(order.slice(4)).toEqual(['build', 'canary', 'prod']);
  });

  it('has a Retry button on each failed job that sends retry', () => {
    const { emit, send } = show();
    emit(tick(0));
    expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument();
    emit(tick(1, [...failedJob(1), ...failedJob(2)]));
    const buttons = within(screen.getByLabelText('unit')).getAllByRole('button', { name: 'Retry' });
    expect(buttons).toHaveLength(2);
    buttons.forEach((b) => fireEvent.click(b));
    expect(send.mock.calls.map(([c]) => c as unknown)).toEqual(
      expect.arrayContaining([
        { kind: 'retry', job: { commit: 1, block: 'unit' } },
        { kind: 'retry', job: { commit: 2, block: 'unit' } },
      ]),
    );
  });

  it('has a Roll back button only while an incident is active', () => {
    const { emit, send } = show();
    const button = () => screen.queryByRole('button', { name: 'Roll back' });
    emit(tick(0, [{ kind: 'commit_deployed', commit: 1 }]));
    expect(button()).not.toBeInTheDocument();
    emit(tick(1, [{ kind: 'incident_started', commit: 1, incident: 1 }]));
    fireEvent.click(screen.getByRole('button', { name: 'Roll back' }));
    expect(send).toHaveBeenCalledWith({ kind: 'rollback' });
    emit(tick(2, [{ kind: 'incident_resolved', commit: 1, incident: 1 }]));
    expect(button()).not.toBeInTheDocument();
  });

  it('sends one rollback for a double click, and works again after the rollback event', () => {
    const { emit, send } = show();
    emit(
      tick(0, [
        { kind: 'commit_deployed', commit: 1 },
        { kind: 'commit_deployed', commit: 2 },
        { kind: 'incident_started', commit: 1, incident: 1 },
      ]),
    );
    const button = screen.getByRole('button', { name: 'Roll back' });
    fireEvent.click(button);
    fireEvent.click(button);
    expect(send).toHaveBeenCalledTimes(1);
    // The rollback reverted the clean deploy #2; the incident from #1 is still active.
    emit(tick(1, [{ kind: 'rollback', commit: 2 }]));
    fireEvent.click(screen.getByRole('button', { name: 'Roll back' }));
    expect(send).toHaveBeenCalledTimes(2);
  });

  it('shows Reconnecting… while reconnecting', () => {
    const { report } = show();
    expect(screen.queryByText(/Reconnecting…/)).not.toBeInTheDocument();
    report('reconnecting');
    expect(screen.getByText(/Reconnecting…/)).toBeInTheDocument();
    report('connected');
    expect(screen.queryByText(/Reconnecting…/)).not.toBeInTheDocument();
  });

  it('shows Run over with the score when the run has ended', () => {
    const { emit, report } = show();
    expect(screen.queryByText(/Run over/)).not.toBeInTheDocument();
    emit(tick(600, [{ kind: 'run_ended', result }], 42));
    report('ended');
    expect(screen.getByText(/Run over/)).toBeInTheDocument();
    expect(screen.getAllByText(/42/).length).toBeGreaterThan(0);
  });

  it('says the server was updated and offers the way back (ADR 0002, D52)', () => {
    const onLeave = vi.fn();
    const { report } = show(undefined, onLeave);
    report('updated');
    expect(screen.getByText("Server updated — this run won't count.")).toBeInTheDocument();
    expect(screen.queryByText(/This run is gone/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Back to levels' }));
    expect(onLeave).toHaveBeenCalled();
  });

  it('shows This run is gone', () => {
    const { report } = show();
    report('gone');
    expect(screen.getByText(/This run is gone/)).toBeInTheDocument();
  });
});
