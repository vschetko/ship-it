// Spec 0006 item 31: one journey through the real server and browser. Only here is dragging
// real (items 17, 18), and only here has the page a layout (item 13).
import { expect, test, type Locator, type Page } from '@playwright/test';

interface Point {
  x: number;
  y: number;
}

async function box(locator: Locator) {
  const b = await locator.boundingBox();
  if (!b) throw new Error(`${locator} has no box`);
  return b;
}

async function centre(locator: Locator): Promise<Point> {
  const b = await box(locator);
  return { x: b.x + b.width / 2, y: b.y + b.height / 2 };
}

async function drag(page: Page, from: Locator, to: Point) {
  await from.hover();
  await page.mouse.down();
  await page.mouse.move(to.x, to.y, { steps: 10 });
  await page.mouse.up();
}

test('builds a pipeline by dragging, fixes a cycle and runs it', async ({ page }) => {
  await page.goto('/');
  await page.getByRole('button', { name: 'Play sample-linear' }).click();

  const palette = page.getByRole('region', { name: 'Palette' });
  const canvas = page.getByRole('region', { name: 'Pipeline' });
  const problems = page.getByRole('region', { name: 'Problems' });
  const run = page.getByRole('button', { name: 'Run', exact: true });
  const node = (name: string) => canvas.getByRole('group', { name, exact: true });
  const connection = (from: string, to: string) =>
    canvas.getByRole('group', { name: `Connection from ${from} to ${to}`, exact: true });

  // The palette is on the left, the canvas in the centre, the Problems list on the right.
  await expect(node('Commit')).toBeVisible();
  await expect(node('Prod deploy')).toBeVisible();
  const [left, middle, right] = [await box(palette), await box(canvas), await box(problems)];
  expect(left.x + left.width).toBeLessThanOrEqual(middle.x + 1);
  expect(middle.x + middle.width).toBeLessThanOrEqual(right.x + 1);

  // Each block is dropped on a spot of its own, below Commit and Prod deploy.
  const spots: [string, number, number][] = [
    ['Lint', 0.2, 0.8],
    ['Unit tests', 0.5, 0.8],
    ['Build', 0.8, 0.8],
  ];
  for (const [name, fx, fy] of spots) {
    const drop = { x: middle.x + middle.width * fx, y: middle.y + middle.height * fy };
    await drag(page, palette.getByRole('button', { name: new RegExp(`^${name}`) }), drop);
    await expect(node(name)).toBeVisible();
    const placed = await box(node(name));
    const slack = 20;
    expect(drop.x, `${name} is where it was dropped`).toBeGreaterThanOrEqual(placed.x - slack);
    expect(drop.x).toBeLessThanOrEqual(placed.x + placed.width + slack);
    expect(drop.y).toBeGreaterThanOrEqual(placed.y - slack);
    expect(drop.y).toBeLessThanOrEqual(placed.y + placed.height + slack);
  }

  const connect = async (from: string, to: string) => {
    const output = page.getByLabel(`Connect from ${from}`, { exact: true });
    const input = page.getByLabel(`Connect to ${to}`, { exact: true });
    await drag(page, output, await centre(input));
    await expect(connection(from, to)).toBeAttached();
  };
  await connect('Commit', 'Lint');
  await connect('Lint', 'Unit tests');
  await connect('Unit tests', 'Build');
  await connect('Build', 'Prod deploy');

  // A cycle can be drawn, and the server reports it.
  await connect('Build', 'Lint');
  const problem = problems.getByRole('button', { name: /Lint|Unit tests|Build/ });
  await expect(problem).toBeVisible();
  await expect(node('Lint').getByRole('img', { name: 'Problem' })).toBeVisible();
  await expect(run).toBeDisabled();

  // The back edge curves around the blocks, so it is clicked without aiming at its line.
  await connection('Build', 'Lint').dispatchEvent('click');
  await page.keyboard.press('Delete');
  await expect(connection('Build', 'Lint')).not.toBeAttached();
  await expect(problem).toHaveCount(0);

  await expect(run).toBeEnabled();
  await run.click();
  // The run clock starts at 09:00; stop once it has moved.
  await expect(page.getByText(/^(09:(0[1-9]|[1-5]\d)|10:00)$/)).toBeVisible();
});
