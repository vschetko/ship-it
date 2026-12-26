// Spec 0006 section D (items 22-26): validation as the player works.
import { screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import {
  advance,
  approved,
  button,
  buildApproved,
  buildLinear,
  canvas,
  chain,
  checking,
  click,
  connect,
  connection,
  deferred,
  linear,
  move,
  node,
  open,
  openLevel,
  loadApp,
  place,
  problemResponse,
  problems,
  queryButton,
  refused,
  remove,
  runButton,
  sorted,
  unloadApp,
  type PipelineError,
} from './testdata/editor';

afterEach(unloadApp);

const missingBuild: PipelineError = {
  code: 'missing_block',
  message: 'Build',
  blocks: [],
  edges: [],
};
const lintCutOff: PipelineError = {
  code: 'not_connected',
  message: "Lint can't reach Prod deploy",
  blocks: ['lint'],
  edges: [],
};
const loop: PipelineError = {
  code: 'cycle',
  message: 'Unit tests and Build wait for each other',
  blocks: ['unit', 'build'],
  edges: [
    ['unit', 'build'],
    ['build', 'unit'],
  ],
};

const problemIcon = (element: HTMLElement) =>
  within(element).queryByRole('img', { name: 'Problem' });
const cantCheck = () => screen.queryByText(/Can't check your pipeline/);

describe('when the editor validates (item 22)', () => {
  it('validates at once on opening', async () => {
    const server = await open();
    expect(server.validations).toHaveLength(1);
    const sent = server.validations[0];
    expect(sent?.method).toBe('POST');
    expect(sent?.path).toBe('/api/levels/sample-linear/validate');
    expect(sent?.body).toEqual({ blocks: ['prod'], edges: [] });
  });

  it('validates 300 ms after a change', async () => {
    const server = await open();
    await place('Lint');
    await advance(299);
    expect(server.validations).toHaveLength(1);
    await advance(1);
    expect(server.validations).toHaveLength(2);
  });

  it('waits until 300 ms after the last of several changes', async () => {
    const server = await open();
    await place('Lint');
    await advance(200);
    await place('Build');
    await advance(200);
    await connect('Commit', 'Lint');
    await advance(299);
    expect(server.validations).toHaveLength(1);
    await advance(1);
    expect(server.validations).toHaveLength(2);
    expect(sorted(server.validations[1]?.body)).toEqual({
      blocks: ['build', 'lint', 'prod'],
      edges: ['start>lint'],
    });
  });

  it('validates after a connection or a block is deleted', async () => {
    const server = await open();
    await place('Lint');
    await chain('Lint');
    await advance(300);
    await remove(connection('Lint', 'Prod deploy'));
    await advance(300);
    expect(sorted(server.validations.at(-1)?.body).edges).toEqual(['start>lint']);
    await remove(node('Lint'));
    await advance(300);
    expect(server.validations.at(-1)?.body).toEqual({ blocks: ['prod'], edges: [] });
    expect(server.validations).toHaveLength(4);
  });

  it('sends blocks and connections, with "start" for Commit and no positions', async () => {
    const server = await open();
    await buildLinear();
    await move('Lint', 'ArrowDown');
    await advance(300);
    const body = server.validations.at(-1)?.body;
    expect(Object.keys(body ?? {}).sort()).toEqual(['blocks', 'edges']);
    expect(sorted(body)).toEqual(linear);
    for (const edge of body?.edges ?? []) expect(edge).toHaveLength(2);
  });

  it('does not validate when a block moves or the canvas is tidied up', async () => {
    const server = await open();
    await buildApproved();
    const before = server.validations.length;
    await move('Lint', 'ArrowRight');
    await click(button('Tidy up'));
    expect(checking()).not.toBeInTheDocument();
    expect(runButton()).toBeEnabled();
    await advance(1000);
    expect(server.validations).toHaveLength(before);
  });
});

describe('Run and stale replies (items 23, 24)', () => {
  it('keeps Run disabled and shows "Checking…" until the reply', async () => {
    const server = await loadApp();
    const reply = deferred();
    server.validate = () => reply.promise;
    await openLevel();
    expect(checking()).toBeInTheDocument();
    expect(runButton()).toBeDisabled();
    reply.resolve(approved());
    await advance(0);
    expect(checking()).not.toBeInTheDocument();
    expect(runButton()).toBeEnabled();
  });

  it('keeps Run disabled for a pipeline the server refuses', async () => {
    const server = await loadApp();
    server.validate = () => refused(missingBuild);
    await openLevel();
    expect(checking()).not.toBeInTheDocument();
    expect(runButton()).toBeDisabled();
  });

  it('disables Run from a change until its reply', async () => {
    const server = await open();
    await buildApproved();
    const reply = deferred();
    server.validate = () => reply.promise;
    await remove(connection('Build', 'Prod deploy'));
    expect(checking()).toBeInTheDocument();
    expect(runButton()).toBeDisabled();
    await advance(300);
    expect(checking()).toBeInTheDocument();
    expect(runButton()).toBeDisabled();
    reply.resolve(approved());
    await advance(0);
    expect(checking()).not.toBeInTheDocument();
    expect(runButton()).toBeEnabled();
  });

  it('waits for a fresh reply when a change is undone (D34)', async () => {
    const server = await open();
    await buildApproved();
    const before = server.validations.length;
    await remove(connection('Build', 'Prod deploy'));
    await connect('Build', 'Prod deploy');
    expect(runButton()).toBeDisabled();
    await advance(300);
    expect(server.validations).toHaveLength(before + 1);
    expect(runButton()).toBeEnabled();
  });

  it('cancels the request in flight on a change, and shows no failure for it', async () => {
    const server = await open();
    server.validate = () => deferred().promise;
    await place('Lint');
    await advance(300);
    const inFlight = server.validations.at(-1);
    expect(inFlight?.signal.aborted).toBe(false);
    await place('Build');
    expect(inFlight?.signal.aborted).toBe(true);
    expect(cantCheck()).not.toBeInTheDocument();
    expect(checking()).toBeInTheDocument();
  });

  it.each([
    ['approval', approved()],
    ['refusal', refused(lintCutOff)],
  ])('ignores a stale %s that arrives after a newer change', async (_, stale) => {
    const server = await open();
    server.ignoreAbort = true;
    server.validate = () => refused(missingBuild);
    await place('Unit tests');
    await advance(300);
    const old = deferred();
    server.validate = () => old.promise;
    await place('Lint');
    await advance(300);
    const current = deferred();
    server.validate = () => current.promise;
    await place('Build');

    old.resolve(stale);
    await advance(0);
    expect(runButton()).toBeDisabled();
    expect(checking()).toBeInTheDocument();
    expect(queryButton(/Lint can't reach Prod deploy/)).not.toBeInTheDocument();

    await advance(300);
    expect(runButton()).toBeDisabled();
    current.resolve(refused(loop));
    await advance(0);
    expect(button(/wait for each other/)).toBeInTheDocument();
    expect(queryButton(/Lint can't reach Prod deploy/)).not.toBeInTheDocument();
    expect(runButton()).toBeDisabled();
  });

  it('keeps the newer reply when an older one arrives after it', async () => {
    const server = await open();
    server.ignoreAbort = true;
    const old = deferred();
    server.validate = () => old.promise;
    await place('Lint');
    await advance(300);
    server.validate = () => refused(lintCutOff);
    await place('Build');
    await advance(300);
    old.resolve(approved());
    await advance(0);
    expect(button(/Lint can't reach Prod deploy/)).toBeInTheDocument();
    expect(runButton()).toBeDisabled();
  });
});

describe('the Problems list (item 25)', () => {
  it('shows a missing block as a neutral to-do', async () => {
    const server = await loadApp();
    server.validate = () => refused(missingBuild);
    await openLevel();
    expect(problems()).toHaveTextContent(/Still needed: .*Build/);
    expect(within(problems()).queryByRole('button', { name: /Build/ })).not.toBeInTheDocument();
    expect(within(canvas()).queryByRole('img', { name: 'Problem' })).not.toBeInTheDocument();
  });

  it('shows other errors with their messages, and marks what they point at', async () => {
    const server = await open();
    await place('Lint', 'Unit tests', 'Build');
    await connect('Unit tests', 'Build');
    await connect('Build', 'Unit tests');
    server.validate = () => refused(lintCutOff, loop);
    await advance(300);

    expect(button(/Lint can't reach Prod deploy/)).toBeInTheDocument();
    expect(button(/Unit tests and Build wait for each other/)).toBeInTheDocument();
    expect(problems()).not.toHaveTextContent(/Still needed/);
    for (const name of ['Lint', 'Unit tests', 'Build']) {
      expect(problemIcon(node(name))).toBeInTheDocument();
    }
    for (const name of ['Commit', 'Prod deploy']) {
      expect(problemIcon(node(name))).not.toBeInTheDocument();
    }
    expect(problemIcon(connection('Unit tests', 'Build'))).toBeInTheDocument();
    expect(problemIcon(connection('Build', 'Unit tests'))).toBeInTheDocument();
  });

  it('marks a connection into Prod deploy without marking its blocks', async () => {
    const server = await open('sample-parallel');
    await place('Build', 'Canary');
    await connect('Build', 'Prod deploy');
    await connect('Canary', 'Prod deploy');
    server.validate = () =>
      refused({
        code: 'canary_not_last',
        message: 'Everything must reach Prod deploy through Canary',
        blocks: ['canary'],
        edges: [['build', 'prod']],
      });
    await advance(300);
    expect(problemIcon(node('Canary'))).toBeInTheDocument();
    expect(problemIcon(connection('Build', 'Prod deploy'))).toBeInTheDocument();
    expect(problemIcon(connection('Canary', 'Prod deploy'))).not.toBeInTheDocument();
    expect(problemIcon(node('Build'))).not.toBeInTheDocument();
    expect(problemIcon(node('Prod deploy'))).not.toBeInTheDocument();
  });

  it('highlights what the selected problem points at', async () => {
    const server = await open();
    await place('Lint', 'Unit tests', 'Build');
    await connect('Unit tests', 'Build');
    await connect('Build', 'Unit tests');
    server.validate = () => refused(lintCutOff, loop);
    await advance(300);
    const lit = () =>
      [
        node('Lint'),
        node('Unit tests'),
        node('Build'),
        connection('Unit tests', 'Build'),
        connection('Build', 'Unit tests'),
      ].map((e) => e.getAttribute('data-highlighted') === 'true');

    expect(lit()).toEqual([false, false, false, false, false]);
    await click(button(/Lint can't reach/));
    expect(button(/Lint can't reach/)).toHaveAttribute('aria-pressed', 'true');
    expect(lit()).toEqual([true, false, false, false, false]);

    await click(button(/wait for each other/));
    expect(button(/wait for each other/)).toHaveAttribute('aria-pressed', 'true');
    expect(button(/Lint can't reach/)).not.toHaveAttribute('aria-pressed', 'true');
    expect(lit()).toEqual([false, true, true, true, true]);
  });

  it('clears the problems and their marks once the pipeline is valid', async () => {
    const server = await open();
    server.validate = () => refused(lintCutOff);
    await place('Lint');
    await advance(300);
    server.validate = approved;
    await connect('Lint', 'Prod deploy');
    await advance(300);
    expect(queryButton(/Lint can't reach/)).not.toBeInTheDocument();
    expect(problemIcon(node('Lint'))).not.toBeInTheDocument();
    expect(runButton()).toBeEnabled();
  });

  it('keeps the last problems, dimmed, while a newer check is under way (D32)', async () => {
    const server = await open();
    server.validate = () => refused(lintCutOff);
    await place('Lint');
    await advance(300);
    expect(problems()).toHaveAttribute('aria-busy', 'false');

    const reply = deferred();
    server.validate = () => reply.promise;
    await place('Build');
    await advance(300);
    expect(problems()).toHaveAttribute('aria-busy', 'true');
    expect(button(/Lint can't reach/)).toBeInTheDocument();
    expect(problemIcon(node('Lint'))).toBeInTheDocument();
    expect(checking()).toBeInTheDocument();
    expect(runButton()).toBeDisabled();

    reply.resolve(approved());
    await advance(0);
    expect(problems()).toHaveAttribute('aria-busy', 'false');
    expect(queryButton(/Lint can't reach/)).not.toBeInTheDocument();
  });

  it('announces changes to screen readers', async () => {
    const server = await open();
    const status = within(problems()).getByRole('status');
    server.validate = () => refused(lintCutOff);
    await place('Lint');
    await advance(300);
    const one = status.textContent;
    server.validate = () => refused(missingBuild, lintCutOff, loop);
    await place('Unit tests');
    await advance(300);
    // The same live region, with new content: a replaced one isn't announced.
    expect(within(problems()).getByRole('status')).toBe(status);
    expect(status.textContent).not.toBe('');
    expect(status.textContent).not.toBe(one);
  });
});

describe('no answer from validation (item 26)', () => {
  it.each([400, 404, 429])('says it cannot check on %i too (D34)', async (status) => {
    const server = await loadApp();
    server.validate = () => problemResponse(status);
    await openLevel();
    expect(cantCheck()).toBeInTheDocument();
    expect(runButton()).toBeDisabled();
  });

  const failures: [string, () => Promise<Response>][] = [
    ['the network fails', () => Promise.reject(new TypeError('Failed to fetch'))],
    ['the server answers 500', () => Promise.resolve(problemResponse(500))],
    ['a proxy answers 502', () => Promise.resolve(new Response('bad gateway', { status: 502 }))],
  ];

  it.each(failures)('says it cannot check when %s', async (_, failure) => {
    const server = await open();
    await buildApproved();
    server.validate = failure;
    await remove(connection('Build', 'Prod deploy'));
    await advance(300);
    expect(cantCheck()).toBeInTheDocument();
    expect(button('Try again')).toBeInTheDocument();
    expect(runButton()).toBeDisabled();
    expect(checking()).not.toBeInTheDocument();
  });

  it('asks again on Try again', async () => {
    const server = await loadApp();
    server.validate = () => problemResponse(503);
    await openLevel();
    expect(runButton()).toBeDisabled();
    server.validate = approved;
    await click(button('Try again'));
    await advance(300);
    expect(server.validations).toHaveLength(2);
    expect(server.validations[1]?.body).toEqual({ blocks: ['prod'], edges: [] });
    expect(cantCheck()).not.toBeInTheDocument();
    expect(queryButton('Try again')).not.toBeInTheDocument();
    expect(runButton()).toBeEnabled();
  });

  it('also asks again after the next change', async () => {
    const server = await loadApp();
    server.validate = () => problemResponse(500);
    await openLevel();
    server.validate = approved;
    await place('Lint');
    await advance(300);
    expect(server.validations).toHaveLength(2);
    expect(cantCheck()).not.toBeInTheDocument();
    expect(runButton()).toBeEnabled();
  });
});
