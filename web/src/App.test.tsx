import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';
import { calls, levels, stubFetch } from './api/testdata/fetch';
import { useRunStore } from './game/store';
import { FakeWebSocket } from './game/testdata/fakeWebSocket';
import { runStarted, tick } from './game/testdata/messages';

// Answers /up with the response given and /api/levels with no levels (spec 0005 item 33).
function mockFetch(up: Response | Error) {
  const fn = stubFetch((path) => {
    if (path !== '/up') return Response.json([]);
    if (up instanceof Error) throw up;
    return up;
  });
  return fn;
}

afterEach(() => {
  act(() => useRunStore.getState().detach());
  vi.unstubAllGlobals();
});

describe('App', () => {
  it('shows the title and tagline', () => {
    mockFetch(new Response('{}'));
    render(<App />);
    expect(screen.getByRole('heading', { name: 'Ship It!' })).toBeInTheDocument();
    expect(screen.getByText('Build the pipeline. Survive the deploys.')).toBeInTheDocument();
  });

  it('shows the server version from /up', async () => {
    const fetch = mockFetch(
      new Response(JSON.stringify({ status: 'ok', version: 'v0.1.0', activeGames: 0 })),
    );
    render(<App />);
    expect(await screen.findByText('Server ok · version v0.1.0')).toBeInTheDocument();
    expect(fetch).toHaveBeenCalledWith('/up', expect.anything());
  });

  it('reports an unreachable server', async () => {
    mockFetch(new Response('nope', { status: 502 }));
    render(<App />);
    expect(await screen.findByText('Server unreachable (GET /up: 502)')).toBeInTheDocument();
  });

  it('reports an unexpected /up body', async () => {
    mockFetch(new Response(JSON.stringify({ status: 'ok' })));
    render(<App />);
    expect(
      await screen.findByText('Server unreachable (GET /up: unexpected body)'),
    ).toBeInTheDocument();
  });
});

describe('App: level list and run view (items 33, 34, 37)', () => {
  it('lists the levels, starts a run with the fixture pipeline and shows it', async () => {
    FakeWebSocket.reset();
    vi.stubGlobal('WebSocket', FakeWebSocket);
    const fetch = stubFetch((path) => {
      if (path === '/api/levels') return Response.json(levels);
      if (path === '/api/runs') {
        const run = { id: 'run-1', level: 'sample-linear', attachBy: '2026-01-02T09:00:30Z' };
        return Response.json(run, { status: 201 });
      }
      return Response.json({ status: 'ok', version: 'v1', activeGames: 0 });
    });
    render(<App />);
    fireEvent.click(await screen.findByRole('button', { name: 'Play sample-linear' }));
    await vi.waitFor(() => expect(FakeWebSocket.instances).toHaveLength(1));

    const post = (await calls(fetch)).find((c) => c.path === '/api/runs');
    const body = JSON.parse(post?.body ?? '') as { level: string; pipeline: { blocks: string[] } };
    expect(body.level).toBe('sample-linear');
    expect([...body.pipeline.blocks].sort()).toEqual(['build', 'lint', 'prod', 'unit']);
    expect(FakeWebSocket.last.url).toContain('run=run-1&after=0');

    act(() => {
      FakeWebSocket.last.serverOpens();
      FakeWebSocket.last.serverSends(runStarted());
      FakeWebSocket.last.serverSends(tick(0));
    });
    expect(screen.getByText(/09:00/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Play / })).not.toBeInTheDocument();
  });
});
