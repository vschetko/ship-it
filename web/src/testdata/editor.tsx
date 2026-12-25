// The harness for the pipeline editor tests (spec 0006 items 13-29): a fake server behind
// fetch, a fresh page per test, fake timers, and the gestures jsdom can make. Everything is
// found by role and accessible name, as a player finds it.
import { act, fireEvent, render, screen, within } from '@testing-library/react';
import { expect, vi } from 'vitest';
import type { Level, Pipeline } from '../api/client';
import { FakeWebSocket } from '../game/testdata/fakeWebSocket';
import { runStarted, tick } from '../game/testdata/messages';
import { sampleLinear, sampleParallel } from './levels';

/** One broken rule, as api/openapi.yaml's PipelineError. */
export interface PipelineError {
  code: string;
  message: string;
  blocks: string[];
  edges: string[][];
}

export const approved = () => Response.json({ valid: true, errors: [] });
export const refused = (...errors: PipelineError[]) => Response.json({ valid: false, errors });

export const problemResponse = (status: number, errors?: PipelineError[]) =>
  new Response(JSON.stringify({ type: 'about:blank', title: 'Problem', status, errors }), {
    status,
    headers: { 'Content-Type': 'application/problem+json' },
  });

export function deferred() {
  let resolve: (r: Response) => void = () => {};
  const promise = new Promise<Response>((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

export interface Sent<Body> {
  method: string;
  path: string;
  body: Body;
  signal: AbortSignal;
}

type Answer = Response | Promise<Response>;

export interface FakeServer {
  validations: Sent<Pipeline>[];
  runs: Sent<{ level: string; pipeline: Pipeline }>[];
  /** Answers POST .../validate; approves everything unless a test replaces it. */
  validate: (pipeline: Pipeline) => Answer;
  /** Answers POST /api/runs; creates run-1, run-2, ... unless a test replaces it. */
  start: () => Answer;
  /** Like a browser's fetch, a pending request rejects when aborted, unless this is set. */
  ignoreAbort: boolean;
}

function fakeServer(levels: Level[]): FakeServer {
  const server: FakeServer = {
    validations: [],
    runs: [],
    validate: approved,
    start: () =>
      Response.json(
        {
          id: `run-${server.runs.length}`,
          level: server.runs.at(-1)?.body.level,
          attachBy: '2026-01-02T09:00:30Z',
        },
        { status: 201 },
      ),
    ignoreAbort: false,
  };

  const abortable = (answer: Answer, signal: AbortSignal) =>
    server.ignoreAbort
      ? Promise.resolve(answer)
      : new Promise<Response>((resolve, reject) => {
          const abort = () => reject(new DOMException('The request was aborted.', 'AbortError'));
          if (signal.aborted) return abort();
          signal.addEventListener('abort', abort);
          Promise.resolve(answer).then(resolve, reject);
        });

  vi.stubGlobal('fetch', async (input: RequestInfo | URL, init?: RequestInit) => {
    const request =
      input instanceof Request ? input : new Request(new URL(input, location.origin), init);
    const path = new URL(request.url).pathname;
    if (path === '/api/levels') return Response.json(levels);
    const isRun = path === '/api/runs';
    if (!isRun && !path.endsWith('/validate')) {
      return Response.json({ status: 'ok', version: 'v1', activeGames: 0 });
    }
    // Recorded at once, so that counts are exact; the body follows.
    const sent = { method: request.method, path, signal: request.signal, body: undefined };
    (isRun ? server.runs : server.validations).push(sent as never);
    // The answer set when the request was made, even if a test replaces it while the body is read.
    const { start, validate } = server;
    const body = await request.clone().json();
    Object.assign(sent, { body });
    return abortable(isRun ? start() : validate(body as Pipeline), request.signal);
  });
  return server;
}

/** Lets promises and React settle without moving the clock. */
export async function settle() {
  for (let i = 0; i < 5; i++) await act(() => vi.advanceTimersByTimeAsync(0));
}

export async function advance(ms: number) {
  await act(() => vi.advanceTimersByTimeAsync(ms));
  await settle();
}

/** Loads the page afresh: new modules, so nothing is kept from an earlier test. */
export async function loadApp(levels: Level[] = [sampleLinear, sampleParallel]) {
  vi.useFakeTimers();
  vi.resetModules();
  FakeWebSocket.reset();
  vi.stubGlobal('WebSocket', FakeWebSocket);
  const server = fakeServer(levels);
  const { App } = await import('../App');
  render(<App />);
  await settle();
  return server;
}

export function unloadApp() {
  vi.useRealTimers();
  vi.unstubAllGlobals();
}

export async function click(element: Element) {
  fireEvent.click(element);
  await settle();
}

export const button = (name: string | RegExp) => screen.getByRole('button', { name });
export const queryButton = (name: string | RegExp) => screen.queryByRole('button', { name });
export const palette = () => screen.getByRole('region', { name: 'Palette' });
export const canvas = () => screen.getByRole('region', { name: 'Pipeline' });
export const problems = () => screen.getByRole('region', { name: 'Problems' });
export const runButton = () => button('Run');
export const checking = () => screen.queryByText('Checking…');

export async function openLevel(name = 'sample-linear') {
  await click(button(`Play ${name}`));
  canvas();
}

export async function open(name = 'sample-linear') {
  const server = await loadApp();
  await openLevel(name);
  return server;
}

export const blockNames = [
  'Lint',
  'Unit tests',
  'Integration tests',
  'Build',
  'Security scan',
  'Canary',
  'Prod deploy',
];

export const node = (name: string) => within(canvas()).getByRole('group', { name });
export const queryNode = (name: string) => within(canvas()).queryByRole('group', { name });
/** The names of the nodes on the canvas, sorted. */
export const nodeNames = () => ['Commit', ...blockNames].filter((n) => queryNode(n)).sort();

export const connection = (from: string, to: string) =>
  within(canvas()).getByRole('group', { name: `Connection from ${from} to ${to}` });
/** The connections on the canvas as "from>to", sorted. */
export const connections = () =>
  within(canvas())
    .queryAllByRole('group', { name: /^Connection from / })
    .map((g) =>
      (g.getAttribute('aria-label') ?? '').replace(/^Connection from (.*) to (.*)$/, '$1>$2'),
    )
    .sort();

export const paletteButton = (name: string) =>
  within(palette()).getByRole('button', { name: new RegExp(`^${name}`) });

export async function place(...names: string[]) {
  for (const name of names) await click(paletteButton(name));
}

/** Clicks one block's output and then the other's input. A missing handle is a refusal. */
export async function connect(from: string, to: string) {
  const output = screen.queryByLabelText(`Connect from ${from}`);
  const input = screen.queryByLabelText(`Connect to ${to}`);
  if (!output || !input) return;
  await click(output);
  await click(input);
}

/** Commit, then each block in turn, up to Prod deploy. */
export async function chain(...names: string[]) {
  const path = ['Commit', ...names, 'Prod deploy'];
  for (let i = 1; i < path.length; i++) await connect(path[i - 1] ?? '', path[i] ?? '');
}

async function press(element: Element, key: string) {
  fireEvent.keyDown(element, { key, code: key });
  await settle();
  // The element may be gone by now, and the key must still come up.
  fireEvent.keyUp(document.body, { key, code: key });
  await settle();
}

/** Selects a block or a connection and deletes it. */
export async function remove(element: Element, key: 'Delete' | 'Backspace' = 'Delete') {
  await click(element);
  await press(element, key);
}

/** Moves a block with the arrow keys, the one way to move it that jsdom allows. */
export async function move(name: string, key: 'ArrowRight' | 'ArrowDown', times = 5) {
  await click(node(name));
  for (let i = 0; i < times; i++) await press(node(name), key);
}

/** Where a node sits on the canvas. */
export function position(name: string) {
  const m = /translate\((-?[\d.]+)px(?:,\s*(-?[\d.]+)px)?\)/.exec(node(name).style.transform);
  expect(m, `${name} has a position`).not.toBeNull();
  return { x: Number(m?.[1]), y: Number(m?.[2] ?? 0) };
}

/** A pipeline with blocks and connections in a comparable order. */
export const sorted = (p: Pipeline | undefined) => ({
  blocks: [...(p?.blocks ?? [])].sort(),
  edges: (p?.edges ?? []).map((e) => e.join('>')).sort(),
});

/** The linear pipeline Lint, Unit tests, Build, as the request body holds it. */
export const linear = {
  blocks: ['build', 'lint', 'prod', 'unit'],
  edges: ['build>prod', 'lint>unit', 'start>lint', 'unit>build'],
};

export async function buildLinear() {
  await place('Lint', 'Unit tests', 'Build');
  await chain('Lint', 'Unit tests', 'Build');
}

/** Builds the linear pipeline and waits for the server's approval. */
export async function buildApproved() {
  await buildLinear();
  await advance(300);
  expect(runButton()).toBeEnabled();
}

/** Plays the server's side of the latest run socket, up to a live run. */
export async function goLive() {
  await act(async () => {
    FakeWebSocket.last.serverOpens();
    FakeWebSocket.last.serverSends(runStarted());
    FakeWebSocket.last.serverSends(tick(0));
  });
  await settle();
}
