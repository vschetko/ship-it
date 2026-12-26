// The pipeline on the canvas as React Flow nodes and edges, and what can be worked out from
// it without a canvas (spec 0006 section C).
import type { Edge, Node, XYPosition } from '@xyflow/react';
import type { Pipeline } from '../api/client';
import { nodeName, START, type BlockKind } from '../blocks';
import { layers } from '../components/layers';

/** A node's size on the canvas; .editor-node in styles.css has the same numbers. */
export const NODE_WIDTH = 150;
export const NODE_HEIGHT = 56;
const COLUMN = NODE_WIDTH + 60;
const ROW = NODE_HEIGHT + 34;

export interface Graph {
  nodes: Node[];
  edges: Edge[];
}

const newNode = (id: string, position: XYPosition): Node => ({
  id,
  type: 'block',
  position,
  data: {},
  ariaLabel: nodeName(id),
  deletable: id !== START && id !== 'prod',
});

/** Commit and Prod deploy, not connected (item 14). */
export const startingGraph = (): Graph => ({
  nodes: [newNode(START, { x: 0, y: ROW }), newNode('prod', { x: 3 * COLUMN, y: ROW })],
  edges: [],
});

export function toPipeline({ nodes, edges }: Graph): Pipeline {
  return {
    blocks: nodes.filter((n) => n.id !== START).map((n) => n.id as BlockKind),
    edges: edges.map((e) => [e.source, e.target]),
  };
}

export const hasEdge = (edges: Edge[], source: string, target: string) =>
  edges.some((e) => e.source === source && e.target === target);

export const newEdge = (source: string, target: string): Edge => ({
  id: `${source}>${target}`,
  type: 'connection',
  source,
  target,
  ariaLabel: `Connection from ${nodeName(source)} to ${nodeName(target)}`,
});

/** The first spot between Commit and Prod deploy, row by row, that overlaps no node. */
function freeSpot(nodes: Node[]): XYPosition {
  for (let i = 0; ; i++) {
    const spot = { x: (1 + (i % 2)) * COLUMN, y: Math.floor(i / 2) * ROW };
    const taken = nodes.some(
      (n) =>
        Math.abs(n.position.x - spot.x) < NODE_WIDTH &&
        Math.abs(n.position.y - spot.y) < NODE_HEIGHT,
    );
    if (!taken) return spot;
  }
}

/** Adds a block, centred on a point or in a free spot (item 17). A placed one stays as it is. */
export function withBlock(graph: Graph, kind: BlockKind, centre?: XYPosition): Graph {
  if (graph.nodes.some((n) => n.id === kind)) return graph;
  const position = centre
    ? { x: centre.x - NODE_WIDTH / 2, y: centre.y - NODE_HEIGHT / 2 }
    : freeSpot(graph.nodes);
  return { ...graph, nodes: [...graph.nodes, newNode(kind, position)] };
}

/**
 * The run view's layers, left to right, between Commit and Prod deploy (item 21). Blocks
 * without connections go in a row underneath: among the others they would look connected (D33).
 */
export function tidied(graph: Graph): Graph {
  const { blocks, edges } = toPipeline(graph);
  const leads = (id: string) => edges.some(([from]) => from === id);
  const follows = (id: string) => edges.some(([, to]) => to === id);
  const loose = blocks.filter((id) => id !== 'prod' && !leads(id) && !follows(id));
  // A chain that Commit doesn't lead to yet is laid out as if it did.
  const roots = blocks.filter((id) => leads(id) && !follows(id)).map((id) => [START, id]);
  const middle = layers({
    blocks: blocks.filter((id) => !loose.includes(id)),
    edges: [...edges, ...roots],
  })
    .map((layer) => layer.filter((id) => id !== 'prod'))
    .filter((layer) => layer.length > 0);
  const columns = [[START], ...middle, ['prod']];
  const rows = Math.max(...columns.map((c) => c.length));
  const spots = new Map<string, XYPosition>();
  columns.forEach((column, x) => {
    const top = ((rows - column.length) * ROW) / 2;
    column.forEach((id, y) => spots.set(id, { x: x * COLUMN, y: top + y * ROW }));
  });
  loose.forEach((id, i) => spots.set(id, { x: (1 + i) * COLUMN, y: rows * ROW }));
  return {
    ...graph,
    nodes: graph.nodes.map((n) => ({ ...n, position: spots.get(n.id) ?? n.position })),
  };
}
