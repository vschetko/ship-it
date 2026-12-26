// The blocks a level offers (spec 0006 items 15-17). A block is placed by a click, by Enter,
// or by dragging it onto the canvas. Dragging uses pointer events rather than the HTML drag
// and drop API, because Firefox doesn't start that on a button.
import { useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react';
import type { Level } from '../api/client';
import { blockNames, blockSentences, type BlockKind } from '../blocks';

/** Less movement than this is a click with an unsteady hand. */
const DRAG_THRESHOLD = 5;

interface Point {
  x: number;
  y: number;
}

interface Props {
  level: Level;
  placed: ReadonlySet<string>;
  onPlace: (kind: BlockKind) => void;
  /** The block was let go at a point of the window. */
  onDrop: (kind: BlockKind, at: Point) => void;
}

const count = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

export function Palette({ level, placed, onPlace, onDrop }: Props) {
  const [ghost, setGhost] = useState<(Point & { kind: BlockKind }) | null>(null);
  const stop = useRef<(() => void) | null>(null);
  useEffect(() => () => stop.current?.(), []);

  function grab(kind: BlockKind, e: ReactPointerEvent) {
    if (e.button !== 0) return;
    const from = { x: e.clientX, y: e.clientY };
    let dragging = false;
    const ctrl = new AbortController();
    const { signal } = ctrl;
    const end = () => {
      ctrl.abort();
      setGhost(null);
    };
    stop.current?.();
    stop.current = () => ctrl.abort();
    window.addEventListener(
      'pointermove',
      (m) => {
        dragging ||= Math.hypot(m.clientX - from.x, m.clientY - from.y) >= DRAG_THRESHOLD;
        if (dragging) setGhost({ kind, x: m.clientX, y: m.clientY });
      },
      { signal },
    );
    window.addEventListener(
      'pointerup',
      (u) => {
        end();
        if (dragging) onDrop(kind, { x: u.clientX, y: u.clientY });
      },
      { signal },
    );
    window.addEventListener('pointercancel', end, { signal });
    window.addEventListener('keydown', (k) => k.key === 'Escape' && end(), { signal });
  }

  return (
    <section className="palette" aria-label="Palette">
      <h2>Blocks</h2>
      {level.blocks
        .filter((b) => b.kind !== 'prod')
        .map((b) => (
          <button
            type="button"
            key={b.kind}
            className="palette-block"
            disabled={placed.has(b.kind)}
            onClick={() => onPlace(b.kind)}
            onPointerDown={(e) => grab(b.kind, e)}
          >
            <strong>{blockNames[b.kind]}</strong>{' '}
            {level.requiredBlocks.includes(b.kind) && (
              <span className="palette-required">required</span>
            )}{' '}
            <span className="palette-facts">
              {count(b.minutes, 'minute', 'minutes')} · {count(b.runners, 'runner', 'runners')}
            </span>{' '}
            <span>{blockSentences[b.kind]}</span>
          </button>
        ))}
      {ghost && (
        <div className="editor-node palette-ghost" style={{ left: ghost.x, top: ghost.y }}>
          {blockNames[ghost.kind]}
        </div>
      )}
    </section>
  );
}
