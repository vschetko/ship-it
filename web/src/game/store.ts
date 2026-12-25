// The run store (spec 0005 items 33, 36): one source at a time feeds the reducer.
import { create } from 'zustand';
import type { Event, JobID } from '../protocol/generated';
import { initialRunState, reduce, type RunState } from './reducer';
import type { RunSource, SourceStatus } from './source';

interface RunStore {
  run: RunState;
  status: SourceStatus;
  /**
   * A rollback was sent and its outcome hasn't arrived. The engine reverts the next live
   * deploy for every rollback, so a second click must not send another until then.
   */
  rollbackPending: boolean;
  /** Replaces the current source (closing it) and starts a fresh run state. */
  attach(source: RunSource): void;
  retry(job: JobID): void;
  rollback(): void;
  /** Closes the source and goes back to idle. */
  detach(): void;
}

/**
 * Whether a tick's events settle a rollback in flight: its rollback event, or its rejection.
 * A rollback's command_rejected names no job; a retry's names the job it couldn't retry.
 */
const settlesRollback = (events: Event[]) =>
  events.some((e) => e.kind === 'rollback' || (e.kind === 'command_rejected' && !e.block));

// The attached source lives outside the state: it is not view data.
let current: { source: RunSource; unsubscribe: () => void } | null = null;

export const useRunStore = create<RunStore>()((set, get) => {
  const release = () => {
    const c = current;
    current = null;
    c?.unsubscribe();
    c?.source.close();
  };
  return {
    run: initialRunState,
    status: 'idle',
    rollbackPending: false,
    attach(source) {
      release();
      set({ run: initialRunState, status: 'connecting', rollbackPending: false });
      const entry = { source, unsubscribe: () => {} };
      current = entry;
      // Callbacks from a replaced source are ignored.
      entry.unsubscribe = source.subscribe(
        (message) => {
          if (current !== entry) return;
          set((s) => ({
            run: reduce(s.run, message),
            rollbackPending:
              s.rollbackPending &&
              !(message.type === 'tick' && settlesRollback(message.payload.events)),
          }));
        },
        (status) => {
          if (current !== entry) return;
          // A lost connection may have lost the command too (D12): let the player try again.
          set((s) => ({ status, rollbackPending: s.rollbackPending && status === 'connected' }));
        },
      );
    },
    retry(job) {
      current?.source.send?.({ kind: 'retry', job });
    },
    rollback() {
      // Checked and set synchronously: a double click can't send two before a re-render.
      if (!current?.source.send || get().rollbackPending) return;
      set({ rollbackPending: true });
      current.source.send({ kind: 'rollback' });
    },
    detach() {
      release();
      set({ run: initialRunState, status: 'idle', rollbackPending: false });
    },
  };
});
