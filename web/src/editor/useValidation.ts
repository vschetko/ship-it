// Asks the server about the pipeline on screen (spec 0006 items 22-24, 26).
import { useEffect, useState } from 'react';
import { validatePipeline, type Pipeline, type PipelineError } from '../api/client';

const DEBOUNCE_MS = 300;

export type Verdict =
  { kind: 'checking' } | { kind: 'answered'; errors: PipelineError[] } | { kind: 'failed' };

type Settled = Exclude<Verdict, { kind: 'checking' }>;

export function useValidation(level: string, revision: number, pipeline: Pipeline) {
  const [opened] = useState(revision);
  const [retry, setRetry] = useState({ count: 0, revision: -1 });
  const [last, setLast] = useState<{ check: number; verdict: Settled } | null>(null);

  // Numbers the checks: each change and each Try again makes a new, higher one. A reply counts
  // only while its check is still the current one.
  const check = revision + retry.count;
  // Opening the level and Try again don't wait; a change does.
  const delay = revision === opened || revision === retry.revision ? 0 : DEBOUNCE_MS;

  useEffect(() => {
    const ctrl = new AbortController();
    const settle = (verdict: Settled) => {
      if (!ctrl.signal.aborted) setLast({ check, verdict });
    };
    const ask = () =>
      validatePipeline(level, pipeline, ctrl.signal).then(
        ({ errors }) => settle({ kind: 'answered', errors }),
        () => settle({ kind: 'failed' }),
      );
    const timer = setTimeout(() => void ask(), delay);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
    // The revision stands for the pipeline, whose object changes when a block only moves.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [level, check, delay]);

  const verdict: Verdict = last?.check === check ? last.verdict : { kind: 'checking' };
  return {
    verdict,
    /** The latest reply, even while a newer check is under way (D32). */
    settled: last?.verdict,
    tryAgain: () => setRetry((r) => ({ count: r.count + 1, revision })),
    /**
     * Takes the errors a refused start gave as the reply for the pipeline that was run. A
     * pipeline edited since then may have its own reply already, which stays.
     */
    refuse: (errors: PipelineError[]) =>
      setLast((l) => (l && l.check > check ? l : { check, verdict: { kind: 'answered', errors } })),
  };
}
