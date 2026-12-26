// Each level's pipeline, kept in memory until the page reloads (spec 0006 item 29, D10).
import type { OnEdgesChange, OnNodesChange, XYPosition } from '@xyflow/react';
import { create } from 'zustand';
import type { BlockKind } from '../blocks';
import { hasEdge, newEdge, startingGraph, tidied, withBlock, type Graph } from './graph';

export interface Draft extends Graph {
  /** Counts the changes to blocks and connections; moving and selecting don't count. */
  revision: number;
}

interface EditorStore {
  drafts: Record<string, Draft>;
  /** Makes sure the level has a draft; an existing one is kept, with nothing selected. */
  open(level: string): void;
  place(level: string, kind: BlockKind, centre?: XYPosition): void;
  connect(level: string, source: string, target: string): void;
  tidy(level: string): void;
  changeNodes(level: string, changes: Parameters<OnNodesChange>[0]): void;
  changeEdges(level: string, changes: Parameters<OnEdgesChange>[0]): void;
}

export const useEditorStore = create<EditorStore>()((set) => {
  const update = (level: string, change: (draft: Draft) => Draft) =>
    set((s) => {
      const draft = s.drafts[level];
      if (!draft) return s;
      const next = change(draft);
      return next === draft ? s : { drafts: { ...s.drafts, [level]: next } };
    });

  return {
    drafts: {},
    open: (level) =>
      set((s) => {
        const draft = s.drafts[level] ?? { ...startingGraph(), revision: 0 };
        const deselect = <T extends { selected?: boolean }>(item: T) => ({
          ...item,
          selected: false,
        });
        const opened = {
          ...draft,
          nodes: draft.nodes.map(deselect),
          edges: draft.edges.map(deselect),
        };
        return { drafts: { ...s.drafts, [level]: opened } };
      }),
    place: (level, kind, centre) =>
      update(level, (d) => {
        const graph = withBlock(d, kind, centre);
        return graph === d ? d : { ...graph, revision: d.revision + 1 };
      }),
    connect: (level, source, target) =>
      update(level, (d) =>
        source === target || hasEdge(d.edges, source, target)
          ? d
          : { ...d, edges: [...d.edges, newEdge(source, target)], revision: d.revision + 1 },
      ),
    tidy: (level) => update(level, (d) => ({ ...tidied(d), revision: d.revision })),
    changeNodes: (level, changes) =>
      update(level, (d) => ({
        ...d,
        nodes: changes.applyTo(d.nodes),
        revision: d.revision + (changes.getByType('remove').length > 0 ? 1 : 0),
      })),
    changeEdges: (level, changes) =>
      update(level, (d) => ({
        ...d,
        edges: changes.applyTo(d.edges),
        revision: d.revision + (changes.getByType('remove').length > 0 ? 1 : 0),
      })),
  };
});
