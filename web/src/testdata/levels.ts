// Levels for the pipeline editor tests (spec 0006): the public fields of the two sample
// levels, with the numbers of levels/samples/*.yaml.
import type { Level } from '../api/client';

type Kind = Level['availableBlocks'][number];

export function level(
  name: string,
  runners: number,
  blocks: [kind: Kind, minutes: number, runners: number][],
  requiredBlocks: Kind[],
  runMinutes = 60,
): Level {
  return {
    id: name,
    name,
    brief: `The ${name} brief.`,
    runMinutes,
    runners,
    availableBlocks: blocks.map(([kind]) => kind),
    requiredBlocks,
    blocks: blocks.map(([kind, minutes, cost]) => ({ kind, minutes, runners: cost })),
  };
}

export const sampleLinear = level(
  'sample-linear',
  2,
  [
    ['lint', 1, 1],
    ['unit', 3, 1],
    ['build', 4, 1],
    ['prod', 2, 1],
  ],
  ['build', 'prod'],
);

export const sampleParallel = level(
  'sample-parallel',
  3,
  [
    ['lint', 1, 1],
    ['unit', 2, 1],
    ['integration', 3, 2],
    ['build', 2, 1],
    ['security', 2, 1],
    ['canary', 2, 1],
    ['prod', 1, 1],
  ],
  ['build', 'security', 'prod'],
);
