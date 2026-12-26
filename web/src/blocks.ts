// What the player reads about each block: the same on every level (spec 0006 item 16, D9).
import type { components } from './api/generated';

export type BlockKind = components['schemas']['BlockKind'];

export const blockNames: Record<BlockKind, string> = {
  lint: 'Lint',
  unit: 'Unit tests',
  integration: 'Integration tests',
  build: 'Build',
  security: 'Security scan',
  canary: 'Canary',
  prod: 'Prod deploy',
};

/** No numbers here: exact catch rates are hidden tuning. */
export const blockSentences: Record<BlockKind, string> = {
  lint: 'Catches most style bugs.',
  unit: 'Catches most logic bugs.',
  integration: 'Catches most integration bugs and a few logic bugs.',
  build: 'Packages the commit so it can be deployed. Catches no bugs.',
  security: 'Catches most vulnerabilities.',
  canary: 'Deploys to a few users first. Catches some production-only bugs.',
  prod: 'Deploys the commit to everyone.',
};

/** The commit's node in a pipeline's connections. */
export const START = 'start';

export const nodeName = (id: string) =>
  id === START ? 'Commit' : (blockNames[id as BlockKind] ?? id);
