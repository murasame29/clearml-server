import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import { signIn } from './auth';
import type { Seed } from './global-setup';

let seed: Seed;
const stamp = Date.now();
const taskName = `tk-e2e-${stamp}`;
const cloneName = `tk-e2e-clone-${stamp}`;
const targetProject = `tk-e2e-target-${stamp}`;


async function apiCall<T>(page: Page, endpoint: string, body: Record<string, unknown>): Promise<T> {
  return page.evaluate(async ([ep, payload]) => {
    const token = localStorage.getItem('clearml-react-token');
    const response = await fetch(`/api/${ep}`, { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` }, body: JSON.stringify(payload) });
    return ((await response.json()) as { data: unknown }).data;
  }, [endpoint, body] as const) as Promise<T>;
}

const row = (page: Page, name: string) => page.locator('tbody tr', { hasText: name }).first();

test.beforeAll(async () => {
  seed = JSON.parse(await readFile(path.join(process.cwd(), 'test-results', 'seed.json'), 'utf8')) as Seed;
});

test('tasks table shows the seeded task and opens details on row click', async ({ page }) => {
  await signIn(page);
  await page.goto(`/projects/${seed.projectId}/tasks`);
  await expect(page.getByRole('button', { name: /OPEN ARCHIVE/ })).toBeVisible();
  await expect(page.getByRole('columnheader', { name: /NAME/ })).toBeVisible();
  await expect(row(page, seed.taskName)).toBeVisible();
  await row(page, seed.taskName).locator('td').nth(4).click();
  await expect(page).toHaveURL(new RegExp(`/projects/${seed.projectId}/tasks/${seed.taskId}`));
});

test('create, tag, clone, move, archive, restore and delete a task', async ({ page }) => {
  await signIn(page);
  await page.goto(`/projects/${seed.projectId}/tasks`);

  await page.getByRole('button', { name: /NEW TASK/ }).click();
  await page.locator('[data-id="taskNameField"]').fill(taskName);
  await page.getByPlaceholder('entry_point.py').fill('main.py');
  await page.getByRole('button', { name: 'SAVE AS DRAFT' }).click();
  await expect(row(page, taskName)).toBeVisible({ timeout: 20_000 });

  // Right click: menu entries for a draft task.
  await row(page, taskName).click({ button: 'right' });
  await expect(page.getByRole('menuitem', { name: 'Enqueue' })).toBeVisible();
  await expect(page.getByRole('menuitem', { name: 'Reset' })).toBeDisabled();
  await expect(page.getByRole('menuitem', { name: 'Abort', exact: true })).toBeDisabled();

  // Add tag.
  await page.getByRole('menuitem', { name: 'Add Tag' }).click();
  await page.getByPlaceholder('Add Tag').fill('tk-e2e-tag');
  await page.getByPlaceholder('Add Tag').press('Enter');
  await expect(row(page, taskName).getByText('tk-e2e-tag')).toBeVisible();

  // Clone.
  await row(page, taskName).click({ button: 'right' });
  await page.getByRole('menuitem', { name: 'Clone' }).click();
  await page.locator('[data-id="ExperimentName"]').fill(cloneName);
  await page.getByRole('button', { name: 'CLONE' }).click();
  await expect(page).toHaveURL(/\/tasks\/[^/]+/);

  // Move the clone to a new project.
  await page.goto(`/projects/${seed.projectId}/tasks`);
  await expect(row(page, cloneName)).toBeVisible();
  await row(page, cloneName).click({ button: 'right' });
  await page.getByRole('menuitem', { name: 'Move to Project' }).click();
  await page.locator('[data-id="searchForProjectPathField"]').fill(targetProject);
  await page.getByRole('button', { name: /Create New/ }).click();
  await page.getByRole('button', { name: 'MOVE', exact: true }).click();
  await expect(page).toHaveURL(/\/tasks$/);
  await expect(row(page, cloneName)).toBeVisible({ timeout: 20_000 });
  const moved = await apiCall<{ tasks: Array<{ id: string; project?: { id: string } }> }>(page, 'tasks.get_all_ex', { name: cloneName, only_fields: ['project.name'] });
  expect(moved.tasks[0].project?.id).not.toBe(seed.projectId);

  // Archive then restore the original.
  await page.goto(`/projects/${seed.projectId}/tasks`);
  await row(page, taskName).click({ button: 'right' });
  await page.getByRole('menuitem', { name: 'Archive' }).click();
  await expect(row(page, taskName)).toHaveCount(0, { timeout: 20_000 });
  await page.getByRole('button', { name: /OPEN ARCHIVE/ }).click();
  await expect(row(page, taskName)).toBeVisible();
  await row(page, taskName).click({ button: 'right' });
  await page.getByRole('menuitem', { name: 'Restore from Archive' }).click();
  await expect(row(page, taskName)).toHaveCount(0, { timeout: 20_000 });

  // Archive again and delete via the dialog.
  await page.getByRole('button', { name: /EXIT ARCHIVE/ }).click();
  await row(page, taskName).click({ button: 'right' });
  await page.getByRole('menuitem', { name: 'Archive' }).click();
  await page.getByRole('button', { name: /OPEN ARCHIVE/ }).click();
  await row(page, taskName).click({ button: 'right' });
  await page.getByRole('menuitem', { name: 'Delete' }).click();
  await page.locator('[data-id="DeleteButton"]').click();
  await expect(row(page, taskName)).toHaveCount(0, { timeout: 20_000 });

  // Cleanup of the clone and the temporary project.
  const cleanup = await apiCall<{ tasks: Array<{ id: string; project?: { id: string } }> }>(page, 'tasks.get_all_ex', { name: cloneName, only_fields: ['project.name'] });
  for (const task of cleanup.tasks) {
    await apiCall(page, 'tasks.delete', { task: task.id, force: true });
    if (task.project?.id) await apiCall(page, 'projects.delete', { project: task.project.id, force: true });
  }
});

test('multi selection shows the footer and compares', async ({ page }) => {
  await signIn(page);
  await page.goto(`/projects/${seed.projectId}/tasks`);
  await expect(row(page, seed.taskName)).toBeVisible();
  await page.locator('tbody tr [role="checkbox"]').nth(0).click();
  await expect(page.locator('[data-id="footerActionMenuBar"] .tk-footer__container')).toHaveCount(0);
  const boxes = page.locator('tbody tr [role="checkbox"]');
  if ((await boxes.count()) > 1) {
    await boxes.nth(1).click();
    await expect(page.locator('[data-id="footer-compare"]')).toBeEnabled();
    await page.locator('[data-id="footer-compare"]').click();
    await expect(page).toHaveURL(/compare-tasks/);
  }
});

test('enqueue, dequeue, reset, publish through menu and footer; sort and filter', async ({ page }) => {
  await signIn(page);
  const queueName = `tk-e2e-queue-${stamp}`;
  const names = [`tk-e2e-a-${stamp}`, `tk-e2e-b-${stamp}`];
  const queue = await apiCall<{ id: string }>(page, 'queues.create', { name: queueName });
  const ids: string[] = [];
  for (const name of names) {
    const created = await apiCall<{ id: string }>(page, 'tasks.create', { name, project: seed.projectId, type: 'training' });
    ids.push(created.id);
  }
  try {
    await page.goto(`/projects/${seed.projectId}/tasks`);
    await expect(row(page, names[0])).toBeVisible();

    // Enqueue one task via the menu.
    await row(page, names[0]).click({ button: 'right' });
    await page.getByRole('menuitem', { name: 'Enqueue' }).click();
    await page.locator('[data-id="Select Queue"]').fill(queueName);
    await page.getByRole('button', { name: queueName }).click();
    await page.locator('[data-id="EnqueueButton"]').click();
    await page.getByRole('dialog', { name: 'NO WORKERS IN QUEUE' }).locator('[data-id="ConfirmButton"]').click();
    await expect(row(page, names[0]).getByText('Pending')).toBeVisible({ timeout: 20_000 });

    // Dequeue it again.
    await row(page, names[0]).click({ button: 'right' });
    await page.getByRole('menuitem', { name: 'Dequeue' }).click();
    await page.locator('[data-id="ConfirmButton"]').click();
    await expect(row(page, names[0]).getByText('Draft')).toBeVisible({ timeout: 20_000 });

    // Select both and enqueue through the footer.
    await row(page, names[0]).locator('[role="checkbox"]').click();
    await row(page, names[1]).locator('[role="checkbox"]').click();
    await expect(page.locator('[data-id="footer-enqueue"]')).toBeEnabled();
    await page.locator('[data-id="footer-enqueue"]').click();
    await page.locator('[data-id="Select Queue"]').fill(queueName);
    await page.getByRole('button', { name: queueName }).click();
    await page.locator('[data-id="EnqueueButton"]').click();
    await page.getByRole('dialog', { name: 'NO WORKERS IN QUEUE' }).locator('[data-id="ConfirmButton"]').click();
    await expect(row(page, names[1]).getByText('Pending')).toBeVisible({ timeout: 20_000 });
    await expect(page.locator('[data-id="footer-dequeue"]')).toBeEnabled();
    await page.locator('[data-id="footer-dequeue"]').click();
    await page.locator('[data-id="ConfirmButton"]').click();
    await expect(row(page, names[1]).getByText('Draft')).toBeVisible({ timeout: 20_000 });

    // Status filter + sort.
    await page.locator('th', { hasText: 'STATUS' }).locator('[data-id="OpenMenu"]').click();
    await page.getByRole('button', { name: 'Draft' }).click();
    await expect(row(page, names[0])).toBeVisible();
    await page.keyboard.press('Escape');
    await page.locator('[data-id="Clear All Filter"]').click();
    await page.locator('th', { hasText: 'NAME' }).locator('[data-id="sortTableColumn"]').click();
    await expect(page.locator('th', { hasText: 'NAME' }).locator('.al-ico-sort-on-up')).toBeVisible();

    // Abort path: running tasks can be aborted, and aborted ones published and reset.
    await apiCall(page, 'tasks.started', { task: ids[0], force: true });
    await page.reload();
    await row(page, names[0]).click({ button: 'right' });
    await page.getByRole('menuitem', { name: /^Abort$/ }).click();
    await page.locator('[data-id="ConfirmButton"]').click();
    await expect(row(page, names[0]).getByText('Aborted')).toBeVisible({ timeout: 20_000 });
    await row(page, names[0]).click({ button: 'right' });
    await page.getByRole('menuitem', { name: /^Publish$/ }).click();
    await page.locator('[data-id="ConfirmButton"]').click();
    await expect(row(page, names[0]).getByText('Published')).toBeVisible({ timeout: 20_000 });

    await apiCall(page, 'tasks.started', { task: ids[1], force: true });
    await apiCall(page, 'tasks.stopped', { task: ids[1], force: true });
    await page.reload();
    await row(page, names[1]).click({ button: 'right' });
    await page.getByRole('menuitem', { name: /^Reset$/ }).click();
    await page.locator('[data-id="DeleteButton"]').click();
    await expect(row(page, names[1]).getByText('Draft')).toBeVisible({ timeout: 20_000 });
  } finally {
    for (const id of ids) await apiCall(page, 'tasks.delete', { task: id, force: true });
    await apiCall(page, 'queues.delete', { queue: queue.id, force: true });
  }
});

test('split view keeps the list as cards next to the details panel', async ({ page }) => {
  await signIn(page);
  await page.goto(`/projects/${seed.projectId}/tasks`);
  await row(page, seed.taskName).locator('td').nth(4).click();
  await expect(page).toHaveURL(new RegExp(`/projects/${seed.projectId}/tasks/${seed.taskId}/[a-zA-Z-]+$`));
  const panel = page.locator('[data-id="taskDetailPanel"]');
  await expect(panel).toBeVisible();
  const card = page.locator('[data-id="cardPanel"]', { hasText: seed.taskName });
  await expect(card).toBeVisible();
  await expect(card).toHaveClass(/selected/);
  await expect(page.locator('table.tk-table')).toHaveCount(0);

  // The details panel takes about 70% of the width (official default split).
  const width = await page.locator('.tk-split').evaluate((el) => el.getBoundingClientRect().width);
  const panelWidth = await page.locator('.tk-split__detail').evaluate((el) => el.getBoundingClientRect().width);
  expect(panelWidth / width).toBeGreaterThan(0.65);
  expect(panelWidth / width).toBeLessThan(0.75);

  // Drag the gutter to resize the panel.
  const gutter = await page.locator('.tk-split__gutter').boundingBox();
  await page.mouse.move(gutter!.x, gutter!.y + 200);
  await page.mouse.down();
  await page.mouse.move(gutter!.x - 200, gutter!.y + 200, { steps: 5 });
  await page.mouse.up();
  const resized = await page.locator('.tk-split__detail').evaluate((el) => el.getBoundingClientRect().width);
  expect(resized).toBeGreaterThan(panelWidth + 150);

  // Collapsed cards.
  await page.locator('[data-id="collapseButton"]').click();
  await expect(card).toHaveClass(/collapsed/);
  await page.locator('[data-id="collapseButton"]').click();

  // Full screen and back to the table.
  await page.locator('[data-id="fullscreenIcon"]').click();
  await expect(page).toHaveURL(new RegExp(`/tasks/${seed.taskId}/output/`));
  await expect(page.locator('.tk-split')).toHaveCount(0);
  await page.locator('[data-id="tasksDetailsView"]').click();
  await expect(page).toHaveURL(new RegExp(`/tasks/${seed.taskId}/(?!output)[a-zA-Z-]+$`));
  await expect(card).toBeVisible();
  await page.locator('[data-id="Cross Button"]').click();
  await expect(page).toHaveURL(new RegExp(`/projects/${seed.projectId}/tasks$`));
  await expect(row(page, seed.taskName)).toBeVisible();
});

test('custom columns add and remove a hyper-parameter and a metric', async ({ page }) => {
  await signIn(page);
  await page.goto(`/projects/${seed.projectId}/tasks`);
  await expect(row(page, seed.taskName)).toBeVisible();
  await page.locator('[data-id="CustomizeColumn"]').click();
  await page.locator('[data-id="Hyperparameters Button"]').click();
  await page.locator('[data-id="expansionPanelHeader"]', { hasText: 'General' }).click();
  await page.getByText('learning_rate', { exact: true }).click();
  await page.locator('[data-id="Back Button"]').click();
  await expect(page.getByText('General.learning_rate').first()).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('columnheader', { name: /General\.learning_rate/ })).toBeVisible();
  await expect(row(page, seed.taskName)).toContainText('0.001');

  // The column survives a reload.
  await page.reload();
  await expect(page.getByRole('columnheader', { name: /General\.learning_rate/ })).toBeVisible();
  await expect(row(page, seed.taskName)).toContainText('0.001');

  // Metric column: LAST value of accuracy / train.
  await page.locator('[data-id="CustomizeColumn"]').click();
  await page.locator('[data-id="Metric Button"]').click();
  await page.locator('[data-id="metricType"]', { hasText: 'accuracy' }).click();
  await page.locator('[data-id="selectMetricCheckbox"]').first().click();
  await page.locator('[data-id="selectLastMetricCheckbox"]').click();
  await page.locator('[data-id="Back button"]').click();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('columnheader', { name: /accuracy.*train.*Last/i })).toBeVisible();

  // Remove both again from the customize menu.
  await page.locator('[data-id="CustomizeColumn"]').click();
  while (await page.locator('[data-id="removeColumn"]').count() > 0) await page.locator('[data-id="removeColumn"]').first().click();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('columnheader', { name: /General\.learning_rate/ })).toHaveCount(0);
});

test('new task custom code uses the Ace editor', async ({ page }) => {
  await signIn(page);
  await page.goto(`/projects/${seed.projectId}/tasks`);
  await page.getByRole('button', { name: /NEW TASK/ }).click();
  await page.locator('[data-id="taskNameField"]').fill(`tk-e2e-ace-${stamp}`);
  await page.locator('select').filter({ hasText: 'Custom code' }).selectOption('custom_code');
  await page.getByRole('button', { name: /edit/i }).first().click();
  const ace = page.locator('.ace_editor');
  await expect(ace).toBeVisible();
  await expect(ace).toHaveClass(/ace-github/);
  await ace.locator('textarea.ace_text-input').focus();
  await page.keyboard.type('print("hello")');
  await expect(page.locator('.tk-ace .ace_scroller .ace_text-layer')).toContainText('print');
  await expect(page.locator('.tk-ace .ace_scroller').locator('.ace_identifier, .ace_support, .ace_string, .ace_paren').first()).toBeVisible();
  await page.getByRole('button', { name: 'CANCEL' }).click();
});

async function addLearningRateColumn(page: Page) {
  await page.locator('[data-id="CustomizeColumn"]').click();
  await page.locator('[data-id="Hyperparameters Button"]').click();
  await page.locator('[data-id="expansionPanelHeader"]', { hasText: 'General' }).click();
  await page.getByText('learning_rate', { exact: true }).click();
  await page.locator('[data-id="Back Button"]').click();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('columnheader', { name: /General\.learning_rate/ })).toBeVisible();
}

const headerNames = (page: Page) => page.locator('thead th[data-col]').evaluateAll((cells) => cells.map((cell) => cell.getAttribute('data-col')));

test('custom column order survives a reload', async ({ page }) => {
  await signIn(page);
  await page.goto(`/projects/${seed.projectId}/tasks`);
  await expect(row(page, seed.taskName)).toBeVisible();
  await addLearningRateColumn(page);
  const param = 'hyperparams.General.learning_rate';
  await page.locator(`thead th[data-col="${param}"]`).dragTo(page.locator('thead th[data-col="status"]'));
  const before = await headerNames(page);
  expect(before.indexOf(param)).toBeLessThan(before.indexOf('status'));
  await page.reload();
  await expect(page.getByRole('columnheader', { name: /General\.learning_rate/ })).toBeVisible();
  expect(await headerNames(page)).toEqual(before);
  await page.locator('[data-id="CustomizeColumn"]').click();
  while (await page.locator('[data-id="removeColumn"]').count() > 0) await page.locator('[data-id="removeColumn"]').first().click();
});

test('custom columns filter by hyper-parameter value and metric range', async ({ page }) => {
  await signIn(page);
  await page.goto(`/projects/${seed.projectId}/tasks`);
  await expect(row(page, seed.taskName)).toBeVisible();
  await addLearningRateColumn(page);
  const header = page.locator('thead th[data-col="hyperparams.General.learning_rate"]');
  await header.locator('[data-id="OpenMenu"]').click();
  await expect(page.locator('.tk-filter-popover').getByText('(No Value)')).toBeVisible();
  const listed = page.waitForRequest((request) => request.url().includes('tasks.get_all_ex') && (request.postData() ?? '').includes('"hyperparams.General.learning_rate.value":["0.001"]'));
  await page.locator('.tk-filter-popover .tk-filter-option', { hasText: '0.001' }).click();
  await listed;
  await expect(row(page, seed.taskName)).toBeVisible();
  await page.keyboard.press('Escape');

  // A different value hides the task.
  await header.locator('[data-id="OpenMenu"]').click();
  await page.locator('.tk-filter-popover .tk-filter-option', { hasText: '0.001' }).click();
  await page.locator('.tk-filter-popover .tk-filter-option', { hasText: '(No Value)' }).click();
  await expect(row(page, seed.taskName)).toHaveCount(0);
  await page.keyboard.press('Escape');
  await page.locator('[data-id="Clear All Filter"]').click();
  await expect(row(page, seed.taskName)).toBeVisible();

  // Metric column: numeric range filter.
  await page.locator('[data-id="CustomizeColumn"]').click();
  await page.locator('[data-id="Metric Button"]').click();
  await page.locator('[data-id="metricType"]', { hasText: 'accuracy' }).click();
  await page.locator('[data-id="selectMetricCheckbox"]').first().click();
  await page.locator('[data-id="selectLastMetricCheckbox"]').click();
  await page.locator('[data-id="Back button"]').click();
  await page.keyboard.press('Escape');
  const metric = page.locator('thead th[data-col^="last_metrics."]').first();
  await metric.locator('[data-id="OpenMenu"]').click();
  await page.locator('.tk-filter-popover [data-id="Equals Or GreaterThan"]').fill('1000000');
  await expect(row(page, seed.taskName)).toHaveCount(0);
  await page.keyboard.press('Escape');
  await page.locator('[data-id="Clear All Filter"]').click();
  await expect(row(page, seed.taskName)).toBeVisible();
  await page.locator('[data-id="CustomizeColumn"]').click();
  while (await page.locator('[data-id="removeColumn"]').count() > 0) await page.locator('[data-id="removeColumn"]').first().click();
});

test('card view filter menu filters by status', async ({ page }) => {
  await signIn(page);
  await page.goto(`/projects/${seed.projectId}/tasks/${seed.taskId}/execution`);
  const card = page.locator('[data-id="cardPanel"]', { hasText: seed.taskName });
  await expect(card).toBeVisible();
  await page.locator('[data-id="filterIcon"]').click();
  await expect(page.locator('[data-id="filterButton"]')).toHaveCount(6);
  await page.locator('[data-id="filterButton"]', { hasText: 'STATUS' }).click();
  await page.locator('.tk-card-filter__sub .tk-filter-option', { hasText: 'Published' }).click();
  await expect(card).toHaveCount(0);
  await page.locator('[data-id="clearAllButton"]').click();
  await expect(card).toBeVisible();
});

test('returning from the full-screen details keeps the list without reloading', async ({ page }) => {
  await signIn(page);
  await page.goto(`/projects/${seed.projectId}/tasks`);
  await expect(row(page, seed.taskName)).toBeVisible();
  await row(page, seed.taskName).locator('[data-id="Select Task"]').click();
  await row(page, seed.taskName).locator('td').nth(4).click();
  await expect(page.locator('[data-id="taskDetailPanel"]')).toBeVisible();
  await page.locator('[data-id="fullscreenIcon"]').click();
  await expect(page).toHaveURL(new RegExp(`/tasks/${seed.taskId}/output/`));
  const listRequests: string[] = [];
  page.on('request', (request) => {
    if (request.url().includes('tasks.get_all_ex') && (request.postData() ?? '').includes('"order_by"')) listRequests.push(request.postData() ?? '');
  });
  await page.locator('[data-id="tasksDetailsView"]').click();
  const card = page.locator('[data-id="cardPanel"]', { hasText: seed.taskName });
  await expect(card).toBeVisible();
  await expect(card).toHaveClass(/checked/);
  await page.waitForTimeout(1000);
  expect(listRequests).toHaveLength(0);
});
