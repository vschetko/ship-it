// Spec 0006 section C (items 13-21) and item 29: the pipeline editor.
import { screen, within } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { FakeWebSocket } from './game/testdata/fakeWebSocket';
import {
  advance,
  blockNames,
  button,
  buildLinear,
  canvas,
  chain,
  click,
  connect,
  connection,
  connections,
  linear,
  loadApp,
  move,
  node,
  nodeNames,
  open,
  openLevel,
  palette,
  paletteButton,
  place,
  position,
  problems,
  queryButton,
  queryNode,
  remove,
  runButton,
  sorted,
  unloadApp,
} from './testdata/editor';
import { level } from './testdata/levels';

afterEach(unloadApp);

const bare = ['Commit', 'Prod deploy'];

/** Two levels offering the same blocks with different numbers, all of them plural. */
const thirteen = level(
  'payments-test',
  9,
  [
    ['lint', 13, 7],
    ['unit', 17, 6],
    ['build', 19, 5],
    ['prod', 23, 4],
  ],
  ['build', 'prod'],
  45,
);
const thirty = level(
  'friday-test',
  8,
  [
    ['lint', 31, 3],
    ['unit', 37, 2],
    ['build', 41, 8],
    ['prod', 43, 2],
  ],
  ['build', 'prod'],
  55,
);

const numbers = (text: string) => (text.match(/\d+/g) ?? []).map(Number).sort((a, b) => a - b);

describe('opening a level (items 13, 14)', () => {
  it('opens the editor on Play, and starts no run', async () => {
    const server = await open();
    expect(palette()).toBeInTheDocument();
    expect(problems()).toBeInTheDocument();
    expect(runButton()).toBeInTheDocument();
    expect(button('Back to levels')).toBeInTheDocument();
    expect(queryButton(/^Play /)).not.toBeInTheDocument();
    expect(server.runs).toHaveLength(0);
    expect(FakeWebSocket.instances).toHaveLength(0);
  });

  it("shows the level's name, brief, runner pool and run length", async () => {
    await loadApp([thirteen]);
    await openLevel('payments-test');
    const page = document.body.textContent ?? '';
    expect(page).toContain('payments-test');
    expect(page).toContain('The payments-test brief.');
    expect(page).toMatch(/(?<!\d)9\s*runners/i);
    expect(page).toMatch(/(?<!\d)45(?!\d)/);
  });

  it('goes back to the level list', async () => {
    await open();
    await click(button('Back to levels'));
    expect(button('Play sample-linear')).toBeInTheDocument();
    expect(screen.queryByRole('region', { name: 'Pipeline' })).not.toBeInTheDocument();
  });

  it('starts the canvas with Commit and Prod deploy, not connected', async () => {
    await open();
    expect(nodeNames()).toEqual(bare);
    expect(connections()).toEqual([]);
  });

  it.each(['Delete', 'Backspace'] as const)(
    'never deletes Commit or Prod deploy with %s',
    async (key) => {
      await open();
      await connect('Commit', 'Prod deploy');
      await remove(node('Commit'), key);
      await remove(node('Prod deploy'), key);
      expect(nodeNames()).toEqual(bare);
      expect(connections()).toEqual(['Commit>Prod deploy']);
    },
  );
});

describe('the palette (items 15, 16)', () => {
  it('holds every block the level offers except Prod deploy', async () => {
    await open('sample-parallel');
    const offered = blockNames.filter((n) => n !== 'Prod deploy');
    for (const name of offered) expect(paletteButton(name)).toBeEnabled();
    expect(within(palette()).getAllByRole('button')).toHaveLength(offered.length);
  });

  it('leaves out blocks the level does not offer', async () => {
    await open('sample-linear');
    expect(within(palette()).getAllByRole('button')).toHaveLength(3);
    for (const name of ['Integration tests', 'Security scan', 'Canary', 'Prod deploy']) {
      expect(
        within(palette()).queryByRole('button', { name: new RegExp(`^${name}`) }),
      ).not.toBeInTheDocument();
    }
  });

  it("shows each block's minutes and runners from the level, and no other number", async () => {
    await loadApp([thirteen]);
    await openLevel('payments-test');
    expect(numbers(paletteButton('Lint').textContent ?? '')).toEqual([7, 13]);
    expect(numbers(paletteButton('Unit tests').textContent ?? '')).toEqual([6, 17]);
    expect(numbers(paletteButton('Build').textContent ?? '')).toEqual([5, 19]);
  });

  it('marks required blocks, and only those', async () => {
    await open('sample-parallel');
    for (const name of ['Build', 'Security scan']) {
      expect(paletteButton(name)).toHaveTextContent(/required/i);
    }
    for (const name of ['Lint', 'Unit tests', 'Integration tests', 'Canary']) {
      expect(paletteButton(name)).not.toHaveTextContent(/required/i);
    }
  });

  it('gives each block kind one sentence, the same on every level', async () => {
    await loadApp([thirteen, thirty]);
    const texts = () =>
      ['Lint', 'Unit tests', 'Build'].map((n) =>
        (paletteButton(n).textContent ?? '').replace(/\d+/g, '#'),
      );
    await openLevel('payments-test');
    const first = texts();
    await click(button('Back to levels'));
    await openLevel('friday-test');
    expect(texts()).toEqual(first);
    // Without the name, what is left still differs by kind and reads as a sentence.
    const rest = first.map((t) => t.replace(/^(Lint|Unit tests|Build)/, ''));
    expect(new Set(rest).size).toBe(3);
    for (const text of rest) expect(text).toMatch(/[A-Za-z]+( [A-Za-z'-]+){2,}/);
  });

  it('disables a placed block until it is deleted', async () => {
    await open();
    await place('Lint');
    expect(paletteButton('Lint')).toBeDisabled();
    expect(paletteButton('Build')).toBeEnabled();
    await remove(node('Lint'));
    expect(paletteButton('Lint')).toBeEnabled();
    await place('Lint');
    expect(node('Lint')).toBeInTheDocument();
  });
});

describe('placing (item 17)', () => {
  it('places a clicked palette block on the canvas, once', async () => {
    await open();
    await place('Unit tests');
    await click(paletteButton('Unit tests'));
    expect(within(canvas()).getAllByRole('group', { name: 'Unit tests' })).toHaveLength(1);
  });

  it('uses native buttons, so that Enter places a block as a click does', async () => {
    await open();
    for (const name of ['Lint', 'Unit tests', 'Build']) {
      expect(paletteButton(name).tagName).toBe('BUTTON');
      expect(paletteButton(name)).not.toHaveAttribute('tabindex', '-1');
    }
  });

  it('places each block in a free spot', async () => {
    await open('sample-parallel');
    const names = blockNames.filter((n) => n !== 'Prod deploy');
    await place(...names);
    const spots = [...names, ...bare].map((name) => ({ name, ...position(name) }));
    // The test setup gives every element a size of 120 by 40.
    const overlapping = spots.flatMap((a, i) =>
      spots
        .slice(i + 1)
        .filter((b) => Math.abs(a.x - b.x) < 120 && Math.abs(a.y - b.y) < 40)
        .map((b) => `${a.name} and ${b.name}`),
    );
    expect(overlapping).toEqual([]);
  });
});

describe('connecting and refused gestures (items 18, 19)', () => {
  it("connects by clicking one block's output and then another's input", async () => {
    await open();
    await place('Lint');
    await connect('Commit', 'Lint');
    await connect('Lint', 'Prod deploy');
    expect(connections()).toEqual(['Commit>Lint', 'Lint>Prod deploy']);
  });

  it.each([
    ['into Commit', 'Lint', 'Commit'],
    ['out of Prod deploy', 'Prod deploy', 'Lint'],
    ['from a block to itself', 'Lint', 'Lint'],
  ])('creates no connection %s', async (_, from, to) => {
    const server = await open();
    await place('Lint');
    await advance(300);
    const before = server.validations.length;
    await connect(from, to);
    await advance(300);
    expect(connections()).toEqual([]);
    expect(server.validations).toHaveLength(before);
    // The editor still connects afterwards.
    await connect('Commit', 'Lint');
    expect(connections()).toEqual(['Commit>Lint']);
  });

  it('creates no second copy of a connection', async () => {
    const server = await open();
    await place('Lint');
    await connect('Commit', 'Lint');
    await advance(300);
    const before = server.validations.length;
    await connect('Commit', 'Lint');
    await advance(300);
    expect(connections()).toEqual(['Commit>Lint']);
    expect(server.validations).toHaveLength(before);
  });

  it('draws a cycle, for the server to report', async () => {
    const server = await open();
    await place('Lint', 'Unit tests', 'Build');
    await connect('Lint', 'Unit tests');
    await connect('Unit tests', 'Build');
    await connect('Build', 'Lint');
    await advance(300);
    expect(connections()).toEqual(['Build>Lint', 'Lint>Unit tests', 'Unit tests>Build']);
    expect(sorted(server.validations.at(-1)?.body).edges).toEqual([
      'build>lint',
      'lint>unit',
      'unit>build',
    ]);
  });
});

describe('deleting (item 20)', () => {
  it.each(['Delete', 'Backspace'] as const)('removes the selected block with %s', async (key) => {
    await open();
    await place('Lint');
    await remove(node('Lint'), key);
    expect(queryNode('Lint')).not.toBeInTheDocument();
  });

  it.each(['Delete', 'Backspace'] as const)(
    'removes the selected connection with %s, and keeps its blocks',
    async (key) => {
      await open();
      await place('Lint');
      await chain('Lint');
      await remove(connection('Lint', 'Prod deploy'), key);
      expect(connections()).toEqual(['Commit>Lint']);
      expect(nodeNames()).toEqual(['Commit', 'Lint', 'Prod deploy']);
    },
  );

  it("takes a block's connections with it", async () => {
    await open();
    await buildLinear();
    await remove(node('Unit tests'));
    expect(connections()).toEqual(['Build>Prod deploy', 'Commit>Lint']);
    expect(paletteButton('Unit tests')).toBeEnabled();
    // A deleted block's connections don't come back with it.
    await place('Unit tests');
    expect(connections()).toEqual(['Build>Prod deploy', 'Commit>Lint']);
  });
});

describe('moving and Tidy up (item 21)', () => {
  it('moves a block', async () => {
    await open();
    await place('Lint');
    const before = position('Lint');
    await move('Lint', 'ArrowRight');
    await move('Lint', 'ArrowDown');
    expect(position('Lint').x).toBeGreaterThan(before.x);
    expect(position('Lint').y).toBeGreaterThan(before.y);
  });

  it("arranges the blocks in the run view's layers, left to right", async () => {
    await open('sample-parallel');
    await place('Canary', 'Build', 'Security scan', 'Integration tests', 'Unit tests', 'Lint');
    await connect('Commit', 'Lint');
    for (const test of ['Unit tests', 'Integration tests', 'Security scan']) {
      await connect('Lint', test);
      await connect(test, 'Build');
    }
    await connect('Build', 'Canary');
    await connect('Canary', 'Prod deploy');
    const drawn = connections();

    await click(button('Tidy up'));

    const x = (name: string) => position(name).x;
    const columns = ['Commit', 'Lint', 'Unit tests', 'Build', 'Canary', 'Prod deploy'].map(x);
    expect(columns).toEqual([...columns].sort((a, b) => a - b));
    expect(new Set(columns).size).toBe(columns.length);
    expect(x('Integration tests')).toBe(x('Unit tests'));
    expect(x('Security scan')).toBe(x('Unit tests'));
    const rows = ['Unit tests', 'Integration tests', 'Security scan'].map((n) => position(n).y);
    expect(new Set(rows).size).toBe(3);
    expect(connections()).toEqual(drawn);
  });

  it('puts blocks without connections in a row underneath (D33)', async () => {
    await open('sample-parallel');
    await place('Lint', 'Canary', 'Build', 'Security scan');
    await chain('Lint', 'Build');
    await click(button('Tidy up'));
    const y = (name: string) => position(name).y;
    expect(y('Canary')).toBe(y('Security scan'));
    expect(position('Canary').x).not.toBe(position('Security scan').x);
    for (const name of ['Commit', 'Lint', 'Build', 'Prod deploy']) {
      expect(y('Canary')).toBeGreaterThanOrEqual(y(name) + 40);
    }
  });
});

describe("keeping each level's pipeline (item 29)", () => {
  it('keeps blocks, connections and positions through visits to other levels', async () => {
    const server = await open('sample-linear');
    await buildLinear();
    await move('Lint', 'ArrowDown');
    const names = nodeNames();
    const drawn = connections();
    const places = names.map(position);

    await click(button('Back to levels'));
    await openLevel('sample-parallel');
    expect(nodeNames()).toEqual(bare);
    expect(connections()).toEqual([]);
    await place('Security scan');
    await connect('Commit', 'Security scan');

    await click(button('Back to levels'));
    const before = server.validations.length;
    await openLevel('sample-linear');
    expect(nodeNames()).toEqual(names);
    expect(connections()).toEqual(drawn);
    expect(names.map(position)).toEqual(places);
    expect(paletteButton('Lint')).toBeDisabled();
    // Opening validates the kept pipeline at once.
    expect(server.validations).toHaveLength(before + 1);
    expect(server.validations.at(-1)?.path).toBe('/api/levels/sample-linear/validate');
    expect(sorted(server.validations.at(-1)?.body)).toEqual(linear);

    await click(button('Back to levels'));
    await openLevel('sample-parallel');
    expect(connections()).toEqual(['Commit>Security scan']);
  });
});
