import { act, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { App } from './App';
import { stubFetch } from './api/testdata/fetch';
import { useRunStore } from './game/store';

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
