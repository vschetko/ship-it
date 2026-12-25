// The samples' reasonable pipelines (levels/samples/*.tuning.yaml, balance_pipelines), which
// are public: the client starts runs with them until the pipeline editor (days 7-8) replaces
// this file (spec 0005 item 34, T7).
import type { Pipeline } from '../api/client';

export const fixturePipelines: Record<string, Pipeline> = {
  'sample-linear': {
    blocks: ['lint', 'unit', 'build', 'prod'],
    edges: [
      ['start', 'lint'],
      ['lint', 'unit'],
      ['unit', 'build'],
      ['build', 'prod'],
    ],
  },
  'sample-parallel': {
    blocks: ['lint', 'unit', 'integration', 'security', 'build', 'canary', 'prod'],
    edges: [
      ['start', 'lint'],
      ['lint', 'unit'],
      ['lint', 'integration'],
      ['lint', 'security'],
      ['unit', 'build'],
      ['integration', 'build'],
      ['security', 'build'],
      ['build', 'canary'],
      ['canary', 'prod'],
    ],
  },
};
