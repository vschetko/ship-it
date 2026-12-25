// Spec 0005 items 5, 10, 33, 34 and 38: the typed REST client.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, listLevels, startRun } from './client';
import { calls, levels, stubFetch } from './testdata/fetch';

afterEach(() => vi.unstubAllGlobals());

const pipeline = { blocks: ['prod' as const], edges: [['start', 'prod']] };
const run = {
  id: 'AAAAAAAAAAAAAAAAAAAAAA',
  level: 'sample-linear',
  attachBy: '2026-01-02T09:00:30Z',
};

describe('listLevels', () => {
  it('returns GET /api/levels', async () => {
    const fetch = stubFetch(() => Response.json(levels));
    await expect(listLevels()).resolves.toEqual(levels);
    expect(await calls(fetch)).toEqual([{ method: 'GET', path: '/api/levels', body: '' }]);
  });
});

describe('startRun', () => {
  it('posts the level and pipeline as JSON and returns the run', async () => {
    const fetch = stubFetch(() => Response.json(run, { status: 201 }));
    await expect(startRun('sample-linear', pipeline)).resolves.toEqual(run);
    const [call] = await calls(fetch);
    expect(call).toMatchObject({ method: 'POST', path: '/api/runs' });
    expect(JSON.parse(call?.body ?? '')).toEqual({ level: 'sample-linear', pipeline });
  });

  it('throws an ApiError built from the problem', async () => {
    stubFetch(
      () =>
        new Response(
          JSON.stringify({
            type: 'about:blank',
            title: 'Bad Request',
            status: 400,
            field: 'pipeline.blocks[2]',
          }),
          { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
        ),
    );
    const error: unknown = await startRun('sample-linear', pipeline).catch((e: unknown) => e);
    expect(error).toBeInstanceOf(ApiError);
    expect(error).toMatchObject({ status: 400, field: 'pipeline.blocks[2]' });
  });
});
