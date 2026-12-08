import { expect, test, type Page } from '@playwright/test';
import { api, seed } from './api';
import { parseJson } from '../src/lib/json';

const USERNAME = process.env.E2E_USERNAME ?? 'demo';
const PASSWORD = process.env.E2E_PASSWORD ?? 'demo1234';
const SIMPLE_USER = process.env.E2E_SIMPLE_USER ?? 'Default User';

async function signIn(page: Page): Promise<void> {
  await page.goto('/login');
  if (seed().loginMode === 'simple') {
    await page.getByLabel('Full Name').fill(SIMPLE_USER);
    await page.getByRole('button', { name: 'START' }).click();
  } else {
    await page.getByLabel('Username').fill(USERNAME);
    await page.getByLabel('Password').fill(PASSWORD);
    await page.getByRole('button', { name: 'LOGIN' }).click();
  }
  await expect(page).toHaveURL(/\/dashboard$/);
}


test('task detail: edit a draft task end to end', async ({ page }) => {
  await signIn(page);
  const created = await api<{ id: string }>('tasks.create', { name: `td-e2e-${Date.now()}`, type: 'training', comment: 'e2e task' });
  const taskId = created.id;
  try {
    await page.goto(`/projects/*/tasks/${taskId}`);
    await expect(page).toHaveURL(/\/execution$/);
    await expect(page.getByText('DRAFT', { exact: true })).toBeVisible();

    const newName = `td-e2e-renamed-${Date.now()}`;
    await page.getByTestId('editName').or(page.locator('[data-id="editName"]')).click({ force: true });
    await page.locator('.td-inline-edit input').fill(newName);
    await page.locator('.td-inline-edit input').press('Enter');
    await expect(page.locator('.td-experiment-name')).toHaveText(newName);

    const source = page.locator('.td-editable').filter({ hasText: 'SOURCE CODE' });
    await source.hover();
    await source.locator('[data-id="editSectionButton"]').click();
    await page.locator('[data-id="repositoryField"]').fill('https://github.com/example/ml.git');
    await page.locator('[data-id="scriptPathField"]').fill('train.py');
    await source.locator('[data-id="SaveButton"]').click();
    await expect(page.getByText('train.py')).toBeVisible();

    const container = page.locator('.td-editable').filter({ hasText: 'CONTAINER' }).first();
    await container.hover();
    await container.locator('[data-id="editSectionButton"]').click();
    await page.locator('[data-id="imageFieldId"]').fill('nvidia/cuda:12.1');
    await container.locator('[data-id="SaveButton"]').click();
    await expect(page.getByText('nvidia/cuda:12.1')).toBeVisible();

    await page.getByRole('button', { name: 'CONFIGURATION' }).click();
    await page.getByRole('button', { name: 'Properties', exact: true }).click();
    const props = page.locator('.td-editable').filter({ hasText: 'USER PROPERTIES' });
    await props.hover();
    await props.locator('[data-id="editSectionButton"]').click();
    await page.getByRole('button', { name: 'ADD PARAMETER' }).click();
    await page.locator('[data-id="parameterField"]').fill('lr');
    await page.locator('[data-id="valueField"]').fill('0.01');
    await props.locator('[data-id="SaveButton"]').click();
    await expect(page.locator('.td-params-table__row', { hasText: 'lr' })).toContainText('0.01');

    await page.getByRole('button', { name: 'INFO' }).click();
    const description = page.locator('.td-editable').filter({ hasText: 'DESCRIPTION:' });
    await description.hover();
    await description.locator('[data-id="editSectionButton"]').click();
    await page.locator('[data-id="descriptionTextField"]').fill('updated description');
    await description.locator('[data-id="SaveButton"]').click();
    await expect(page.locator('[data-id="descriptionTextField"]')).toHaveValue('updated description');

    const stored = await api<{ tasks: { name: string; comment: string; script: { entry_point: string }; container: { image: string }; hyperparams: Record<string, Record<string, { value: string }>> }[] }>('tasks.get_by_id_ex', { id: [taskId] });
    expect(stored.tasks[0].name).toBe(newName);
    expect(stored.tasks[0].comment).toBe('updated description');
    expect(stored.tasks[0].script.entry_point).toBe('train.py');
    expect(stored.tasks[0].container.image).toBe('nvidia/cuda:12.1');
    expect(stored.tasks[0].hyperparams.properties.lr.value).toBe('0.01');

    await page.getByRole('button', { name: 'CONSOLE' }).click();
    await page.getByRole('button', { name: 'SCALARS' }).click();
    await page.getByRole('button', { name: 'PLOTS' }).click();
    await page.getByRole('button', { name: 'DEBUG SAMPLES' }).click();
  } finally {
    if (taskId) await api('tasks.delete', { task: taskId, force: true });
  }
});

test('task detail: charts and logs render for a task with data', async ({ page }) => {
  await signIn(page);
  const list = await api<{ tasks: { id: string }[] }>('tasks.get_all_ex', { page_size: 1, name: 'Keras HP optimization base: General/batch_size=128 General/epochs=30 General/layer_1=128 General/layer_2=128', only_fields: ['name'] });
  test.skip(!list.tasks?.length, 'example task not seeded');
  const id = list.tasks[0].id;
  await page.goto(`/projects/*/tasks/${id}/scalars`);
  await expect(page.locator('.js-plotly-plot').first()).toBeVisible();
  await page.goto(`/projects/*/tasks/${id}/output/log`);
  await expect(page.locator('[data-id="logLine"]').first()).toBeVisible();
});

test('task console keeps the scroll anchor and filters loaded history', async ({ page }) => {
  await signIn(page);
  const base = 1_700_000_000_000;
  await page.route('**/events.get_task_log', async (route) => {
    const { from_timestamp: from } = parseJson<{ from_timestamp?: number }>(route.request().postData() ?? '{}');
    const end = from === undefined ? 2_000 : from - base;
    const events = Array.from({ length: Math.min(500, end) }, (_, offset) => {
      const line = end - 1 - offset;
      return { timestamp: base + line, msg: `line ${line}` };
    });
    await route.fulfill({ json: { meta: { result_code: 200 }, data: { events, total: 2_000 } } });
  });
  await page.goto(`/projects/*/tasks/${seed().taskId}/output/log`);
  const viewport = page.locator('.td-console__viewport');
  const rows = page.locator('[data-id="logLine"]');
  await expect(page.getByText('line 1999', { exact: true })).toBeInViewport();
  const older = page.waitForResponse((response) => response.url().endsWith('events.get_task_log') && parseJson<{ from_timestamp?: number }>(response.request().postData() ?? '{}').from_timestamp === base + 1500);
  await viewport.evaluate((element) => { element.scrollTop = 0; });
  await older;
  await expect(viewport).toHaveAttribute('aria-busy', 'false');
  await expect(page.getByText('line 1500', { exact: true })).toBeInViewport();
  expect(await rows.count()).toBeLessThan(100);

  const filter = page.getByPlaceholder('Filter By Regex');
  await filter.fill('^LINE 1001$');
  await expect(rows).toHaveCount(1);
  await expect(rows.first()).toContainText('line 1001');
  await filter.fill('^LINE 501$');
  await expect(rows).toHaveCount(0);
  await page.getByRole('button', { name: 'Load older logs' }).click();
  await expect(rows.first()).toContainText('line 501');
  await filter.clear();
  await page.getByRole('button', { name: 'Jump to end' }).click();
  await expect(page.getByText('line 1999', { exact: true })).toBeInViewport();
});

test('task detail: scalar graph viewer opens and embed code is copied', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await signIn(page);
  const list = await api<{ tasks: { id: string }[] }>('tasks.get_all_ex', { page_size: 1, name: 'Keras HP optimization base', only_fields: ['name'] });
  test.skip(!list.tasks?.length, 'example task not seeded');
  const id = list.tasks[0].id;
  await page.goto(`/projects/*/tasks/${id}/scalars`);
  const chart = page.locator('.js-plotly-plot').first();
  await chart.waitFor();
  await chart.hover();
  await page.locator('.modebar-btn[data-title="Copy embed code"]').first().click();
  const code = await page.evaluate(() => navigator.clipboard.readText());
  expect(code).toMatch(/^<iframe src="[^"]*\/widgets\/\?type=scalar&objectType=task&xaxis=iter&objects=[0-9a-f]+&metrics=[^"]+" name="[^"]+" width="100%" height="400"><\/iframe>$/);
  await chart.hover();
  await page.locator('.modebar-btn[data-title="Maximize Graph"]').first().click();
  const viewer = page.locator('[data-id="graphViewer"]');
  await expect(viewer.locator('.js-plotly-plot')).toBeVisible();
  await expect(viewer.getByText('Horizontal Axis')).toBeVisible();
  await expect(viewer.getByText('Smoothing', { exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(viewer).toHaveCount(0);
});
