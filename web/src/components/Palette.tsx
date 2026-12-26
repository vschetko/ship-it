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
  // The latest press became a drag, so the click the browser may still fire isn't one.
  const dragged = useRef(false);
  useEffect(() => () => stop.current?.(), []);

  function grab(kind: BlockKind, e: ReactPointerEvent) {
    dragged.current = false;
    // Ctrl+click opens the context menu on a Mac, and its release may never be reported.
    if (e.button !== 0 || e.ctrlKey) return;
    const from = { x: e.clientX, y: e.clientY };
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
        if (m.buttons === 0) return end(); // released where the page couldn't see it
        dragged.current ||= Math.hypot(m.clientX - from.x, m.clientY - from.y) >= DRAG_THRESHOLD;
        if (dragged.current) setGhost({ kind, x: m.clientX, y: m.clientY });
      },
      { signal },
    );
    window.addEventListener(
      'pointerup',
      (u) => {
        end();
        if (dragged.current) onDrop(kind, { x: u.clientX, y: u.clientY });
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
            onClick={(e) => {
              // Enter is a click with detail 0: no pointer, so never the end of a drag.
              if (e.detail === 0 || !dragged.current) onPlace(b.kind);
            }}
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
