// The build phase: the pipeline editor (spec 0006 sections C and D).
import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Background,
  Controls,
  MarkerType,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
  type Edge,
  type Node,
} from '@xyflow/react';
import '@xyflow/react/dist/base.css';
import type { Level, Pipeline, PipelineError } from '../api/client';
import type { BlockKind } from '../blocks';
import { hasEdge, toPipeline } from '../editor/graph';
import { useEditorStore, type Draft } from '../editor/store';
import { useValidation } from '../editor/useValidation';
import { BlockNode } from './BlockNode';
import { ConnectionEdge } from './ConnectionEdge';
import { Palette } from './Palette';
import { Problems } from './Problems';

// Sized on the canvas, not by the line's width, so a highlight doesn't grow it.
const arrow = {
  type: MarkerType.ArrowClosed,
  markerUnits: 'userSpaceOnUse',
  width: 24,
  height: 24,
  color: '#94a3b8',
};
const nodeTypes = { block: BlockNode };
const edgeTypes = { connection: ConnectionEdge };
const fitOptions = { maxZoom: 1 };
const deleteKeys = ['Delete', 'Backspace'];
const noErrors: PipelineError[] = [];

interface Props {
  level: Level;
  /** A start request is in flight. */
  starting: boolean;
  /** Why the last start failed, when it wasn't the pipeline's fault. */
  startError: string | null;
  /** Starts a run; resolves to the rules the server says the pipeline breaks, if any. */
  onRun: (pipeline: Pipeline) => Promise<PipelineError[]>;
  onLeave: () => void;
}

export function Editor(props: Props) {
  const draft = useEditorStore((s) => s.drafts[props.level.id]);
  const open = useEditorStore((s) => s.open);
  useEffect(() => open(props.level.id), [open, props.level.id]);
  if (!draft) return null;
  return (
    <ReactFlowProvider>
      <OpenEditor key={props.level.id} {...props} draft={draft} />
    </ReactFlowProvider>
  );
}

function OpenEditor({
  level,
  starting,
  startError,
  onRun,
  onLeave,
  draft,
}: Props & { draft: Draft }) {
  const { place, connect, tidy, changeNodes, changeEdges } = useEditorStore.getState();
  const { screenToFlowPosition, fitView } = useReactFlow();
  const canvas = useRef<HTMLElement>(null);
  const [selected, setSelected] = useState<PipelineError | null>(null);

  const pipeline = toPipeline(draft);
  const { verdict, settled, tryAgain, refuse } = useValidation(level.id, draft.revision, pipeline);
  // While a check is under way the last problems stay, dimmed (D32); they never enable Run.
  const shown = verdict.kind === 'checking' ? settled : verdict;
  const errors = shown?.kind === 'answered' ? shown.errors : noErrors;
  const runnable = verdict.kind === 'answered' && verdict.errors.length === 0;
  const lit = selected && errors.includes(selected) ? selected : null;
  const { nodes, edges } = useMemo(() => marked(draft, errors, lit), [draft, errors, lit]);

  async function run() {
    const broken = await onRun(pipeline);
    if (broken.length > 0) refuse(broken);
  }

  function tidyUp() {
    tidy(level.id);
    // Once the new positions are drawn: a tidy pipeline can be wider than the canvas.
    requestAnimationFrame(() => void fitView(fitOptions));
  }

  function drop(kind: BlockKind, at: { x: number; y: number }) {
    const box = canvas.current?.getBoundingClientRect();
    if (!box || at.x < box.left || at.x > box.right || at.y < box.top || at.y > box.bottom) return;
    place(level.id, kind, screenToFlowPosition(at));
  }

  return (
    <main className="editor">
      <header className="editor-header">
        <div>
          <h1>{level.name}</h1>
          <p>{level.brief}</p>
          <p className="level-facts">
            {level.runners} runners · {level.runMinutes} minutes
          </p>
        </div>
        <div className="editor-actions">
          {verdict.kind === 'checking' && <span className="editor-checking">Checking…</span>}
          <button type="button" className="secondary" onClick={onLeave} disabled={starting}>
            Back to levels
          </button>
          <button type="button" className="secondary" onClick={tidyUp}>
            Tidy up
          </button>
          <button type="button" onClick={() => void run()} disabled={starting || !runnable}>
            Run
          </button>
        </div>
        {startError && (
          <p className="error" role="alert">
            {startError}
          </p>
        )}
      </header>
      <Palette
        level={level}
        placed={new Set(draft.nodes.map((n) => n.id))}
        onPlace={(kind) => place(level.id, kind)}
        onDrop={drop}
      />
      <section className="canvas" aria-label="Pipeline" ref={canvas}>
        <ReactFlow
          nodes={nodes}
          edges={edges}
          nodeTypes={nodeTypes}
          edgeTypes={edgeTypes}
          onNodesChange={(changes) => changeNodes(level.id, changes)}
          onEdgesChange={(changes) => changeEdges(level.id, changes)}
          onConnect={(c) => connect(level.id, c.source, c.target)}
          isValidConnection={(c) =>
            c.source !== c.target && !hasEdge(draft.edges, c.source, c.target)
          }
          deleteKeyCode={deleteKeys}
          fitView
          fitViewOptions={fitOptions}
        >
          <Background />
          <Controls showInteractive={false} />
        </ReactFlow>
      </section>
      <Problems
        verdict={verdict}
        settled={settled}
        selected={lit}
        onSelect={setSelected}
        onTryAgain={tryAgain}
      />
    </main>
  );
}

/** The draft with the errors' marks and the selected error's highlight (item 25). */
function marked(draft: Draft, errors: PipelineError[], lit: PipelineError | null) {
  const pointsAtNode = (e: PipelineError, n: Node) => e.blocks.some((b) => b === n.id);
  const pointsAtEdge = (e: PipelineError, c: Edge) =>
    e.edges.some(([from, to]) => from === c.source && to === c.target);
  // React's attribute types leave data-* out, so an object holding only one needs the cast.
  const highlight = (on: boolean): object => (on ? { 'data-highlighted': 'true' } : {});
  return {
    nodes: draft.nodes.map((n) => ({
      ...n,
      data: { problem: errors.some((e) => pointsAtNode(e, n)) },
      domAttributes: highlight(lit !== null && pointsAtNode(lit, n)),
    })),
    edges: draft.edges.map((c) => {
      const problem = errors.some((e) => pointsAtEdge(e, c));
      return {
        ...c,
        data: { problem },
        className: problem ? 'editor-edge-bad' : undefined,
        markerEnd: arrow,
        domAttributes: highlight(lit !== null && pointsAtEdge(lit, c)),
      };
    }),
  };
}
