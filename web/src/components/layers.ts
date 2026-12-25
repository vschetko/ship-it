// Graph layers for the run view (spec 0005 item 37): a block's layer is the length of the
// longest path to it from start, so every block sits right of all its inputs.
import type { Pipeline } from '../protocol/generated';

export function layers(pipeline: Pipeline): string[][] {
  const depth = new Map<string, number>([['start', 0]]);
  // Relax the edges once per block: enough for any acyclic graph of that size. The server
  // refuses cycles, so a block left without a depth is simply put first.
  for (let i = 0; i < pipeline.blocks.length; i++) {
    for (const [from, to] of pipeline.edges) {
      const d = depth.get(from ?? '');
      if (to !== undefined && d !== undefined && d + 1 > (depth.get(to) ?? 0)) depth.set(to, d + 1);
    }
  }
  const out: string[][] = [];
  for (const block of pipeline.blocks) {
    const layer = Math.max(1, depth.get(block) ?? 1) - 1;
    (out[layer] ??= []).push(block);
  }
  return out.filter((layer) => layer.length > 0);
}
