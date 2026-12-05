import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import type { Seed } from './global-setup';

const SIMPLE_USER = process.env.E2E_SIMPLE_USER ?? 'Default User';
let seed: Seed;
const stamp = Date.now();
const taskName = `tk-e2e-${stamp}`;
const cloneName = `tk-e2e-clone-${stamp}`;
const targetProject = `tk-e2e-target-${stamp}`;

async function signIn(page: Page): Promise<void> {
  await page.goto('/login');
  await page.getByLabel('Full Name').fill(SIMPLE_USER);
  await page.getByRole('button', { name: 'START' }).click();
  await expect(page).toHaveURL(/\/dashboard$/);
}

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
