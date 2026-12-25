// The run store (spec 0005 items 33, 36): one source at a time feeds the reducer.
import { create } from 'zustand';
import type { JobID } from '../protocol/generated';
import { initialRunState, reduce, type RunState } from './reducer';
import type { RunSource, SourceStatus } from './source';

interface RunStore {
  run: RunState;
  status: SourceStatus;
  /** Replaces the current source (closing it) and starts a fresh run state. */
  attach(source: RunSource): void;
  retry(job: JobID): void;
  rollback(): void;
  /** Closes the source and goes back to idle. */
  detach(): void;
}

// The attached source lives outside the state: it is not view data.
let current: { source: RunSource; unsubscribe: () => void } | null = null;

export const useRunStore = create<RunStore>()((set) => {
  const release = () => {
    const c = current;
    current = null;
    c?.unsubscribe();
    c?.source.close();
  };
  return {
    run: initialRunState,
    status: 'idle',
    attach(source) {
      release();
      set({ run: initialRunState, status: 'connecting' });
      const entry = { source, unsubscribe: () => {} };
      current = entry;
      // Callbacks from a replaced source are ignored.
      entry.unsubscribe = source.subscribe(
        (message) => {
          if (current === entry) set((s) => ({ run: reduce(s.run, message) }));
        },
        (status) => {
          if (current === entry) set({ status });
        },
      );
    },
    retry(job) {
      current?.source.send?.({ kind: 'retry', job });
    },
    rollback() {
      current?.source.send?.({ kind: 'rollback' });
    },
    detach() {
      release();
      set({ run: initialRunState, status: 'idle' });
    },
  };
});
