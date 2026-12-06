import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import { api, expectDeleted } from './api';
import type { Seed } from './global-setup';
import { parseJson } from '../src/lib/json';

const SIMPLE_USER = process.env.E2E_SIMPLE_USER ?? 'Default User';
const USERNAME = process.env.E2E_USERNAME ?? 'demo';
const PASSWORD = process.env.E2E_PASSWORD ?? 'demo1234';
let seed: Seed;

async function signIn(page: Page): Promise<void> {
  await page.goto('/login');
  if (seed.loginMode === 'simple') {
    await page.getByLabel('Full Name').fill(SIMPLE_USER);
    await page.getByRole('button', { name: 'START' }).click();
  } else {
    await page.getByLabel('Username').fill(USERNAME);
    await page.getByLabel('Password').fill(PASSWORD);
    await page.getByRole('button', { name: 'LOGIN' }).click();
  }
  await expect(page).toHaveURL(/\/dashboard$/);
}


test.beforeAll(async () => {
  seed = parseJson<Seed>(await readFile(path.join(process.cwd(), 'test-results', 'seed.json'), 'utf8'));
});

test('queue lifecycle: create, update, task actions, delete', async ({ page }) => {
  await signIn(page);
  await page.goto('/workers-and-queues/queues');
  const stamp = Date.now();
  const name = `orch-e2e-${stamp}`;
  const created = `Orch Created ${stamp}`;
  const renamedName = `Orch Renamed ${stamp}`;
  await page.getByRole('button', { name: 'NEW QUEUE' }).click();
  await page.getByLabel('Name*', { exact: true }).fill(name);
  await page.getByLabel('Display Name').fill(created);
  await page.getByRole('button', { name: 'CREATE', exact: true }).click();
  const row = page.getByRole('row', { name: new RegExp(created) });
  await expect(row).toBeVisible();

  await row.click({ button: 'right' });
  await page.getByRole('menuitem', { name: 'Update' }).click();
  await page.getByLabel('Display Name').fill(renamedName);
  await page.getByRole('button', { name: 'UPDATE', exact: true }).click();
  const renamed = page.getByRole('row', { name: new RegExp(renamedName) });
  await expect(renamed).toBeVisible();

  const queues = await api<{ queues: { id: string }[] }>('queues.get_all_ex', { name });
  const queueId = queues.queues[0].id;
  await api('queues.add_task', { queue: queueId, task: seed.taskId });
  await page.reload();
  await page.getByRole('row', { name: new RegExp(renamedName) }).click();
  await expect(page).toHaveURL(new RegExp(`id=${queueId}`));
  await expect(page.getByRole('link', { name: seed.taskName })).toBeVisible();

  await page.getByRole('link', { name: seed.taskName }).hover();
  await page.getByRole('button', { name: 'Task actions' }).click();
  await page.getByRole('menuitem', { name: 'Move to bottom' }).click();
  await expect(page.getByRole('link', { name: seed.taskName })).toBeVisible();
  await page.getByRole('link', { name: seed.taskName }).hover();
  await page.getByRole('button', { name: 'Task actions' }).click();
  await page.getByRole('menuitem', { name: 'Remove from queue' }).click();
  await expect(page.getByText('No tasks currently enqueued')).toBeVisible();

  await page.getByRole('row', { name: new RegExp(renamedName) }).click({ button: 'right' });
  await page.getByRole('menuitem', { name: 'Delete' }).click();
  await page.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(page.getByRole('row', { name: new RegExp(renamedName) })).toHaveCount(0);
  await expectDeleted('queues.get_by_id', { queue: queueId });
});

test('workers page shows the utilization chart and empty table', async ({ page }) => {
  await signIn(page);
  await page.goto('/workers-and-queues/workers');
  await expect(page.getByText('Workers Utilization')).toBeVisible();
  await expect(page.getByText('AVAILABLE WORKERS')).toBeVisible();
  await page.getByRole('tab', { name: 'QUEUES' }).click();
  await expect(page).toHaveURL(/\/workers-and-queues\/queues$/);
});

test('model endpoints list, details and monitor', async ({ page }) => {
  await signIn(page);
  await page.goto('/endpoints/active');
  const cell = page.getByRole('cell', { name: seed.endpointName, exact: true });
  await expect(cell).toBeVisible();
  await cell.click();
  await expect(page).toHaveURL(/\/endpoints\/active\/[0-9a-f-]{36}\/general/);
  await expect(page.getByText('MODEL INSTANCES LIST')).toBeVisible();
  await page.getByRole('tab', { name: 'MONITOR' }).click();
  await expect(page.getByText('NUMBER OF REQUESTS')).toBeVisible();
  await page.getByRole('tab', { name: 'LOADING' }).click();
  await expect(page).toHaveURL(/\/endpoints\/loading$/);
});
