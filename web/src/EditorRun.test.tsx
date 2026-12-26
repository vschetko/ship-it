// Spec 0006 section E (items 27-29): running the pipeline and coming back to it.
import { act, fireEvent, screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { FakeWebSocket } from './game/testdata/fakeWebSocket';
import { CloseGone, CloseReasonServerUpdated } from './protocol/generated';
import {
  advance,
  button,
  buildApproved,
  canvas,
  checking,
  click,
  connection,
  connections,
  deferred,
  goLive,
  linear,
  move,
  node,
  nodeNames,
  open,
  openLevel,
  position,
  problemResponse,
  problems,
  queryButton,
  remove,
  runButton,
  settle,
  sorted,
  unloadApp,
} from './testdata/editor';

afterEach(unloadApp);

const endings: [string, number, string][] = [
  ['ended', 1000, ''],
  ['is gone', CloseGone, ''],
  ['was ended by a server update', 1001, CloseReasonServerUpdated],
];

async function end(code: number, reason: string) {
  await act(async () => FakeWebSocket.last.serverCloses(code, reason));
  await settle();
}

async function startedAndOver(code: number, reason: string) {
  const server = await open();
  await buildApproved();
  await click(runButton());
  await goLive();
  await end(code, reason);
  return server;
}

describe('starting a run (item 27)', () => {
  it('posts the pipeline on screen and opens the run view', async () => {
    const server = await open();
    await buildApproved();
    await click(runButton());
    expect(server.runs).toHaveLength(1);
    const sent = server.runs[0];
    expect(sent?.method).toBe('POST');
    expect(sent?.body.level).toBe('sample-linear');
    expect(Object.keys(sent?.body.pipeline ?? {}).sort()).toEqual(['blocks', 'edges']);
    expect(sorted(sent?.body.pipeline)).toEqual(linear);
    expect(FakeWebSocket.last.url).toContain('run=run-1&after=0');
    await goLive();
    expect(screen.getByText(/09:00/)).toBeInTheDocument();
    expect(screen.queryByRole('region', { name: 'Palette' })).not.toBeInTheDocument();
  });

  it('disables Run while the request is in flight, so a double click posts once', async () => {
    const server = await open();
    await buildApproved();
    server.start = () => deferred().promise;
    const run = runButton();
    fireEvent.click(run);
    fireEvent.click(run);
    await settle();
    expect(run).toBeDisabled();
    expect(server.runs).toHaveLength(1);
  });

  it('shows the errors of a 422, and stays in the editor', async () => {
    const server = await open();
    await buildApproved();
    server.start = () =>
      problemResponse(422, [
        { code: 'missing_block', message: 'Security scan', blocks: [], edges: [] },
        {
          code: 'too_many_runners',
          message: 'Unit tests needs more runners than this level has',
          blocks: ['unit'],
          edges: [],
        },
      ]);
    await click(runButton());
    expect(button(/Unit tests needs more runners/)).toBeInTheDocument();
    expect(problems()).toHaveTextContent(/Still needed: .*Security scan/);
    expect(within(node('Unit tests')).getByRole('img', { name: 'Problem' })).toBeInTheDocument();
    expect(canvas()).toBeInTheDocument();
    expect(FakeWebSocket.instances).toHaveLength(0);
    // Until the next change (D34).
    expect(runButton()).toBeDisabled();
  });

  it('keeps edits made while a run is starting, and their reply (D34)', async () => {
    const server = await open();
    await buildApproved();
    const start = deferred();
    server.start = () => start.promise;
    await click(runButton());
    await remove(connection('Build', 'Prod deploy'));
    await advance(300); // the edited pipeline is approved
    start.resolve(
      problemResponse(422, [
        { code: 'missing_block', message: 'Security scan', blocks: [], edges: [] },
      ]),
    );
    await settle();
    expect(server.runs[0]?.body.pipeline.edges).toContainEqual(['build', 'prod']);
    expect(connections()).not.toContain('Build>Prod deploy');
    expect(checking()).not.toBeInTheDocument();
    expect(runButton()).toBeEnabled();
  });

  it.each([
    ['429', () => Promise.resolve(problemResponse(429))],
    ['500', () => Promise.resolve(problemResponse(500))],
    ['503', () => Promise.resolve(problemResponse(503))],
    ['a network failure', () => Promise.reject(new TypeError('Failed to fetch'))],
  ])('shows a message on %s, and keeps the pipeline', async (_, answer) => {
    const server = await open();
    await buildApproved();
    const drawn = connections();
    server.start = answer;
    await click(runButton());
    expect(screen.getByRole('alert')).toHaveTextContent(/\S/);
    expect(connections()).toEqual(drawn);
    expect(FakeWebSocket.instances).toHaveLength(0);
    expect(runButton()).toBeEnabled();
  });
});

describe('after a run (items 28, 29)', () => {
  it('offers neither Edit pipeline nor Run again while the run is live', async () => {
    await open();
    await buildApproved();
    await click(runButton());
    await goLive();
    expect(screen.getByText(/09:00/)).toBeInTheDocument();
    expect(queryButton('Edit pipeline')).not.toBeInTheDocument();
    expect(queryButton('Run again')).not.toBeInTheDocument();
  });

  it.each(endings)(
    'offers Edit pipeline, Run again and Back to levels once the run %s',
    async (_, code, reason) => {
      await startedAndOver(code, reason);
      expect(button('Edit pipeline')).toBeInTheDocument();
      expect(button('Run again')).toBeInTheDocument();
      expect(button('Back to levels')).toBeInTheDocument();
    },
  );

  it.each(endings)(
    'posts the same pipeline on Run again after the run %s',
    async (_, code, reason) => {
      const server = await startedAndOver(code, reason);
      await click(button('Run again'));
      expect(server.runs).toHaveLength(2);
      expect(server.runs[1]?.body).toEqual(server.runs[0]?.body);
      expect(FakeWebSocket.instances).toHaveLength(2);
      expect(FakeWebSocket.last.url).toContain('run=run-2&after=0');
      await goLive();
      expect(screen.getByText(/09:00/)).toBeInTheDocument();
    },
  );

  it('shows why Run again failed, in the run view (D34)', async () => {
    const server = await startedAndOver(1000, '');
    server.start = () => problemResponse(429);
    await click(button('Run again'));
    expect(screen.getByRole('alert')).toHaveTextContent(/\S/);
    expect(button('Run again')).toBeEnabled();
    expect(FakeWebSocket.instances).toHaveLength(1);
  });

  it('goes back to the editor when Run again is refused for the pipeline (D34)', async () => {
    const server = await startedAndOver(1000, '');
    server.start = () =>
      problemResponse(422, [
        { code: 'missing_block', message: 'Security scan', blocks: [], edges: [] },
      ]);
    await click(button('Run again'));
    expect(canvas()).toBeInTheDocument();
    expect(connections()).toHaveLength(4);
  });

  it.each(endings)(
    'returns to the same pipeline on Edit pipeline after the run %s',
    async (_, code, reason) => {
      await open();
      await buildApproved();
      await move('Lint', 'ArrowDown');
      const names = nodeNames();
      const drawn = connections();
      const places = names.map(position);
      await click(runButton());
      await goLive();
      await end(code, reason);

      await click(button('Edit pipeline'));
      expect(nodeNames()).toEqual(names);
      expect(connections()).toEqual(drawn);
      expect(names.map(position)).toEqual(places);
      await advance(300);
      expect(runButton()).toBeEnabled();
    },
  );

  it('keeps the pipeline through Back to levels', async () => {
    await startedAndOver(1000, '');
    await click(button('Back to levels'));
    expect(button('Play sample-linear')).toBeInTheDocument();
    await openLevel('sample-linear');
    expect(connections()).toEqual([
      'Build>Prod deploy',
      'Commit>Lint',
      'Lint>Unit tests',
      'Unit tests>Build',
    ]);
  });
});
