// Spec 0005 item 34: the client fixture is the samples' reasonable pipelines
// (levels/samples/*.tuning.yaml, balance_pipelines.reasonable).
import { describe, expect, it } from 'vitest';
import { fixturePipelines } from './pipelines';

const sorted = (p: { blocks: string[]; edges: string[][] } | undefined) => ({
  blocks: [...(p?.blocks ?? [])].sort(),
  edges: (p?.edges ?? []).map((e) => e.join('>')).sort(),
});

describe('fixturePipelines', () => {
  it('has exactly the two samples', () => {
    expect(Object.keys(fixturePipelines).sort()).toEqual(['sample-linear', 'sample-parallel']);
  });

  it('matches sample-linear', () => {
    expect(sorted(fixturePipelines['sample-linear'])).toEqual({
      blocks: ['build', 'lint', 'prod', 'unit'],
      edges: ['build>prod', 'lint>unit', 'start>lint', 'unit>build'],
    });
  });

  it('matches sample-parallel', () => {
    expect(sorted(fixturePipelines['sample-parallel'])).toEqual({
      blocks: ['build', 'canary', 'integration', 'lint', 'prod', 'security', 'unit'],
      edges: [
        'build>canary',
        'canary>prod',
        'integration>build',
        'lint>integration',
        'lint>security',
        'lint>unit',
        'security>build',
        'start>lint',
        'unit>build',
      ],
    });
  });
});
