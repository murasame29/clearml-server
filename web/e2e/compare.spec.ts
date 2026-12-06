import { expect, test, type Page } from '@playwright/test';
import { signIn } from './auth';

const MNIST = 'pytorch mnist train';
const TENSORBOARD = 'pytorch with tensorboard';
const HYPER = 'hyper-parameters example';
const IMAGE = 'image reporting';
const SCALAR = 'scalar reporting';

type Found = { id: string; name: string; project?: { id: string } };


async function findTasks(page: Page): Promise<Record<string, Found>> {
  const tasks = await page.evaluate(async () => {
    const token = localStorage.getItem('clearml-react-token');
    const response = await fetch('/api/tasks.get_all_ex', { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }, body: JSON.stringify({ page_size: 500, only_fields: ['name', 'project'] }) });
    return ((await response.json()) as { data: { tasks: Found[] } }).data.tasks;
  });
  return Object.fromEntries(tasks.map((task) => [task.name, task]));
}

const url = (project: string, ids: string[], view: string) => `/projects/${project}/compare-tasks;ids=${ids.join(',')}/${view}`;

let tasks: Record<string, Found>;
let project: string;
const idOf = (name: string) => tasks[name].id;

test.beforeEach(async ({ page }) => {
  await signIn(page);
  tasks = await findTasks(page);
  for (const name of [MNIST, TENSORBOARD, HYPER, IMAGE, SCALAR]) expect(tasks[name], `example task "${name}"`).toBeTruthy();
  project = tasks[MNIST].project?.id ?? '*';
});

test('breadcrumbs show the project trail and Compare Tasks without duplicates, and no request fails', async ({ page }) => {
  const failed: string[] = [];
  page.on('response', (response) => { if (response.status() >= 400) failed.push(`${response.status()} ${response.url()}`); });
  await page.goto(url(project, [idOf(MNIST), idOf(TENSORBOARD)], 'details'));
  const crumbs = page.locator('.sm-header .breadcrumbs');
  await expect(crumbs).toContainText('Compare Tasks');
  await expect(crumbs.locator('.crumb.last')).toHaveCount(1);
  await expect(page.locator('.sm-header .cmp-crumb')).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'DEBUG SAMPLES' })).toBeVisible();
  expect(failed).toEqual([]);
});

test('hyperparameters parallel coordinates draw after selecting metrics and parameters', async ({ page }) => {
  await page.goto(url(project, [idOf(MNIST), idOf(TENSORBOARD), idOf(HYPER)], 'hyper-params/graph'));
  await expect(page.getByText('Please select hyperparameters & metrics')).toBeVisible();
  const titles = page.locator('.cmp-hyper .title-container');
  await titles.nth(0).click();
  await page.locator('.metric-menu .item', { hasText: 'cpu_temperature' }).click();
  await page.keyboard.press('Escape');
  await expect(page.locator('.metric-menu')).toHaveCount(0);
  await page.locator('.cmp-hyper .param-selector-title', { hasText: 'Hyperparameters' }).click();
  await page.locator('.metric-menu .item', { hasText: 'argparser_disabled' }).click();
  await page.keyboard.press('Escape');
  await expect(page.locator('.cmp-hyper .parcoords')).toHaveCount(1);
  await expect(page.locator('.cmp-hyper .legend-container .experiment-name')).toHaveCount(3);
});

test('hyperparameters scatter plot draws after choosing both axes', async ({ page }) => {
  await page.goto(url(project, [idOf(MNIST), idOf(TENSORBOARD), idOf(HYPER)], 'hyper-params/scatter'));
  await page.locator('.cmp-hyper .like-select').nth(0).click();
  await page.locator('.metric-menu .item', { hasText: 'cpu_temperature' }).click();
  await page.locator('.cmp-hyper .like-select').nth(1).click();
  await page.locator('.metric-menu .item', { hasText: /^batch_size$/ }).click();
  await expect(page.locator('.cmp-scatter .js-plotly-plot')).toHaveCount(1);
});

test('scalars max and min value tables show different extremes', async ({ page }) => {
  const ids = [idOf(MNIST), idOf(TENSORBOARD)];
  await page.goto(url(project, ids, 'scalars/max-values'));
  const row = page.locator('.cmp-values-table tr', { hasText: 'cpu_temperature' });
  await expect(row).toBeVisible();
  const max = await row.locator('td.value-cell').first().innerText();
  await page.goto(url(project, ids, 'scalars/min-values'));
  await expect(page.locator('.cmp-values-table tr', { hasText: 'cpu_temperature' })).toBeVisible();
  const min = await page.locator('.cmp-values-table tr', { hasText: 'cpu_temperature' }).locator('td.value-cell').first().innerText();
  expect(Number(max)).toBeGreaterThan(Number(min));
  await expect(page.getByText('Min Values')).toBeVisible();
});

test('debug samples list the images and a task without samples shows the empty state', async ({ page }) => {
  await page.goto(url(project, [idOf(IMAGE), idOf(SCALAR)], 'debug-images'));
  await expect(page.locator('.cmp-debug-images .item-snippet').first()).toBeVisible();
  await expect(page.getByText('NO DEBUG SAMPLES')).toBeVisible();
  await page.locator('.metric-select .cmp-select__trigger').click();
  await expect(page.getByRole('option', { name: 'image' })).toBeVisible();
});

test('hide identical fields in details toggles the diff view', async ({ page }) => {
  await page.goto(url(project, [idOf(MNIST), idOf(TENSORBOARD)], 'details'));
  await expect(page.getByText('ARTIFACTS').first()).toBeVisible();
  const toggle = page.getByText('Hide Identical Fields');
  await toggle.click();
  await expect(page.locator('.cmp-toolbar .next-diff, #nextDiff')).toBeVisible();
  await toggle.click();
});

test('add tasks dialog apply updates the ids in the URL', async ({ page }) => {
  await page.goto(url(project, [idOf(MNIST), idOf(TENSORBOARD)], 'scalars/values'));
  await page.getByTitle('Add/Remove tasks to comparison').click();
  const dialog = page.getByRole('dialog', { name: 'Select compared tasks' });
  await expect(dialog).toBeVisible();
  await dialog.getByPlaceholder(/Start typing task name/).fill(HYPER);
  await dialog.locator('.tbody .tr', { hasText: HYPER }).first().click();
  await dialog.getByRole('button', { name: 'APPLY' }).click();
  await expect(dialog).toBeHidden();
  await expect(page).toHaveURL(new RegExp(idOf(HYPER)));
  await expect(page.locator('[data-id="experimentLegend"]')).toHaveCount(3);
});

test('selecting tasks in the list and pressing COMPARE opens the compare page', async ({ page }) => {
  await page.goto(`/projects/${project}/tasks`);
  for (const name of [MNIST, TENSORBOARD]) {
    await page.locator('tbody tr', { hasText: name }).first().locator('[role="checkbox"]').first().click();
  }
  await page.locator('[data-id="footer-compare"]').click();
  await expect(page).toHaveURL(new RegExp(`compare-tasks;ids=.*(${idOf(MNIST)}|${idOf(TENSORBOARD)})`));
  await expect(page.locator('[data-id="experimentLegend"]')).toHaveCount(2);
});

test('scalar graph viewer opens from the compare graphs', async ({ page }) => {
  await page.goto(url(project, [idOf(MNIST), idOf(TENSORBOARD)], 'scalars/graph'));
  const chart = page.locator('.cmp-graphs-container .js-plotly-plot').first();
  await chart.waitFor();
  await chart.hover();
  await page.locator('.modebar-btn[data-title="Maximize Graph"]').first().click();
  const viewer = page.locator('[data-id="graphViewer"]');
  await expect(viewer.locator('.js-plotly-plot')).toBeVisible();
  await expect(viewer.getByText('Horizontal Axis')).toHaveCount(0);
  await page.keyboard.press('Escape');
  await expect(viewer).toHaveCount(0);
});

/** Measures, with the page's monotonic clock (wall clock can be slewed on CI hosts), the time from the APPLY click to the debounced color preferences request. */
async function watchColorSave(page: Page): Promise<() => Promise<number>> {
  await page.evaluate(() => {
    const w = window as unknown as { __applyAt?: number; __savedAt?: number; __origFetch?: typeof fetch };
    w.__applyAt = undefined;
    w.__savedAt = undefined;
    document.addEventListener('click', (event) => { if ((event.target as HTMLElement).closest('[data-id="colorPickerApply"]')) w.__applyAt = performance.now(); }, { capture: true, once: true });
    w.__origFetch ??= window.fetch;
    const orig = w.__origFetch;
    window.fetch = (input, init) => {
      if (String(input).endsWith('/users.set_preferences') && String(init?.body ?? '').includes('colorsPreference') && w.__savedAt === undefined) w.__savedAt = performance.now();
      return orig(input, init);
    };
  });
  return async () => {
    await page.waitForFunction(() => (window as unknown as { __savedAt?: number }).__savedAt !== undefined, undefined, { timeout: 5000 });
    return page.evaluate(() => { const w = window as unknown as { __applyAt: number; __savedAt: number }; return w.__savedAt - w.__applyAt; });
  };
}

test('legend color can be edited and is saved to the user preferences', async ({ page }) => {
  // Restore the shared user's color preferences so the seed tasks keep their colors.
  const prefs = (body: Record<string, unknown>, endpoint: string) => page.evaluate(async ([ep, payload]) => {
    const token = localStorage.getItem('clearml-react-token');
    const response = await fetch(`/api/${ep}`, { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }, body: JSON.stringify(payload) });
    return (await response.json()).data as { preferences?: { colorsPreference?: unknown } };
  }, [endpoint, body] as const);
  const saved = (await prefs({}, 'users.get_preferences')).preferences?.colorsPreference ?? { colorPreferences: {} };
  try {
  await page.goto(url(project, [idOf(MNIST), idOf(TENSORBOARD)], 'details'));
  const dot = page.locator('[data-id="experimentLegendColor"]').first();
  await dot.waitFor({ state: 'attached' });
  const legend = page.locator('[data-id="globalLegendContainer"]');
  if (!(await legend.evaluate((el) => el.classList.contains('show')))) await page.locator('[data-id="entity"]').click();
  await expect(legend).toHaveClass(/show/);
  await page.waitForTimeout(600);
  const before = await dot.evaluate((el) => getComputedStyle(el).backgroundColor);
  await dot.click();
  // Pick a preset that differs from the current color so the change is observable.
  const presets = page.locator('[data-id="colorPreset"]');
  const colors = await presets.evaluateAll((els) => els.map((el) => getComputedStyle(el).backgroundColor));
  const index = colors.findIndex((color) => color !== before);
  const chosen = colors[index];
  await presets.nth(index).click();
  // Like the official app, the color is saved to the server after a 2 second debounce.
  const saveDelay = await watchColorSave(page);
  await page.locator('[data-id="colorPickerApply"]').click();
  await expect(page.locator('[data-id="colorPicker"]')).toHaveCount(0);
  await expect.poll(() => dot.evaluate((el) => getComputedStyle(el).backgroundColor)).not.toBe(before);
  expect(await saveDelay()).toBeGreaterThanOrEqual(1900);
  await page.waitForLoadState('networkidle');
  await page.reload();
  await expect.poll(() => page.locator('[data-id="experimentLegendColor"]').first().evaluate((el) => getComputedStyle(el).backgroundColor)).toBe(chosen);
  } finally {
    await prefs({ preferences: { colorsPreference: saved }, return_updated: false }, 'users.set_preferences');
  }
});
