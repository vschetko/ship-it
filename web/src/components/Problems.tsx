// What the server says is wrong with the pipeline (spec 0006 items 25, 26).
import type { PipelineError } from '../api/client';
import type { Verdict } from '../editor/useValidation';

interface Props {
  verdict: Verdict;
  /** The latest reply: shown dimmed while a newer check is under way (D32). */
  settled?: Verdict;
  selected: PipelineError | null;
  onSelect: (error: PipelineError | null) => void;
  onTryAgain: () => void;
}

const isTodo = (e: PipelineError) => e.code === 'missing_block';

function announcement(verdict?: Verdict): string {
  if (verdict?.kind !== 'answered') return '';
  const { errors } = verdict;
  if (errors.length === 0) return 'No problems. The pipeline is ready to run.';
  const count = errors.length === 1 ? '1 problem' : `${errors.length} problems`;
  const texts = errors.map((e) => (isTodo(e) ? `Still needed: ${e.message}` : e.message));
  return `${count}. ${texts.join('. ')}.`;
}

export function Problems({ verdict, settled, selected, onSelect, onTryAgain }: Props) {
  const shown = verdict.kind === 'checking' ? settled : verdict;
  const errors = shown?.kind === 'answered' ? shown.errors : [];
  return (
    <section className="problems" aria-label="Problems" aria-busy={verdict.kind === 'checking'}>
      <h2>Problems</h2>
      <p role="status" className="visually-hidden">
        {announcement(settled)}
      </p>
      {verdict.kind === 'failed' && (
        <div className="problems-failed" role="alert">
          <p>Can't check your pipeline</p>
          <button type="button" onClick={onTryAgain}>
            Try again
          </button>
        </div>
      )}
      {verdict.kind === 'answered' && errors.length === 0 && <p>None. Ready to run.</p>}
      <ul>
        {errors.map((e, i) => (
          <li key={i}>
            {isTodo(e) ? (
              <span className="problem-todo">Still needed: {e.message}</span>
            ) : (
              <button
                type="button"
                className="problem"
                aria-pressed={e === selected}
                onClick={() => onSelect(e === selected ? null : e)}
              >
                <span aria-hidden="true">⚠</span> {e.message}
              </button>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}
