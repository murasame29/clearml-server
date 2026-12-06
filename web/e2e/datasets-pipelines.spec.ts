import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import { api, expectDeleted } from './api';
import type { Seed } from './global-setup';
import { parseJson } from '../src/lib/json';

const SIMPLE_USER = process.env.E2E_SIMPLE_USER ?? 'Default User';
const USERNAME = process.env.E2E_USERNAME ?? 'demo';
const PASSWORD = process.env.E2E_PASSWORD ?? 'demo1234';

const suffix = `${Date.now() % 1_000_000}`;
const plRoot = `e2e-dp-pl-${suffix}`;
const dsRoot = `e2e-dp-ds-${suffix}`;
const queueName = `e2e-dp-queue-${suffix}`;
const pipelineName = 'e2e-flow';
const renamedPipeline = 'e2e-flow-renamed';
const datasetName = 'e2e-hello';

let seed: Seed;
const created: { queue?: string; roots: Set<string> } = { roots: new Set() };
const ids = { runC: '' };

const project = async (name: string, systemTags: string[]) =>
  (await api<{ id: string }>('projects.create', { name, system_tags: systemTags, description: '' })).id;

async function seedPipeline(): Promise<{ projectId: string; runA: string; stepA: string }> {
  created.roots.add(await project(plRoot, []));
  await project(`${plRoot}/.pipelines`, ['hidden']);
  const projectId = await project(`${plRoot}/.pipelines/${pipelineName}`, ['hidden', 'pipeline']);
  async function run(name: string, status: 'completed' | 'failed' | 'created') {
    const controller = (await api<{ id: string }>('tasks.create', {
      name, type: 'controller', project: projectId, system_tags: ['pipeline'], runtime: { _pipeline_hash: 'e2e', version: '1.0' },
    })).id;
    const data = (await api<{ id: string }>('tasks.create', { name: `${name}: stage_data`, type: 'training', project: projectId, parent: controller })).id;
    const train = (await api<{ id: string }>('tasks.create', { name: `${name}: stage_train`, type: 'training', project: projectId, parent: controller })).id;
    const dag = {
      stage_data: { parents: [], job_id: data, status: status === 'failed' ? 'failed' : 'completed', job_type: 'training', job_started: 1700000000, job_ended: 1700000100 },
      stage_train: { parents: ['stage_data'], job_id: train, status: status === 'failed' ? 'pending' : 'completed', job_type: 'training', job_started: 1700000100, job_ended: 1700000200 },
    };
    await api('tasks.edit_configuration', { task: controller, configuration: [{ name: 'Pipeline', type: 'json', value: JSON.stringify(dag) }] });
    await api('tasks.edit_hyper_params', { task: controller, hyperparams: [{ section: 'Args', name: 'x', value: '1' }] });
    await api('events.add', { task: data, type: 'log', msg: `e2e step log ${name}`, level: 'info', worker: 'e2e-worker' });
    if (status !== 'created') await api('tasks.started', { task: controller });
    if (status === 'completed') await api('tasks.completed', { task: controller, force: true });
    if (status === 'failed') await api('tasks.failed', { task: controller, force: true });
    return { controller, data };
  }
  const a = await run('e2e run A', 'completed');
  await run('e2e run B', 'failed');
  ids.runC = (await run('e2e run C', 'created')).controller;
  return { projectId, runA: a.controller, stepA: a.data };
}

let datasetProjectId = '';

async function seedDataset(): Promise<{ v1: string; v2: string }> {
  created.roots.add(await project(dsRoot, []));
  await project(`${dsRoot}/.datasets`, ['hidden']);
  const projectId = await project(`${dsRoot}/.datasets/${datasetName}`, ['hidden', 'dataset']);
  datasetProjectId = projectId;
  const make = async (name: string, comment: string) =>
    (await api<{ id: string }>('tasks.create', { name, type: 'data_processing', project: projectId, system_tags: ['dataset'], comment })).id;
  const v1 = await make('e2e ver 1', 'first version');
  const v2 = await make('e2e ver 2', 'second version');
  const struct = {
    [v1]: { job_id: v1, status: 'completed', parents: [], job_size: 1000, file_count: 2 },
    [v2]: { job_id: v2, status: 'completed', parents: [v1], job_size: 2000, file_count: 3 },
  };
  for (const id of [v1, v2]) {
    await api('tasks.edit_configuration', {
      task: id,
      configuration: [
        { name: 'Dataset Struct', type: 'json', value: JSON.stringify(struct) },
        { name: 'Dataset Content', type: 'csv', value: 'File Name, File Size, Hash\ne2e-a.csv, 100, abc\ne2e-b.csv, 200, def\n' },
      ],
    });
    await api('events.add', { task: id, type: 'log', msg: `e2e dataset log ${id}`, level: 'info', worker: 'e2e-worker' });
    await api('tasks.started', { task: id });
    await api('tasks.completed', { task: id, force: true });
  }
  return { v1, v2 };
}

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

const card = (page: Page, name: string) => page.locator('.dp-card').filter({ has: page.getByText(name, { exact: true }) }).first();
const row = (page: Page, name: string) => page.locator('.dp-table tbody tr', { hasText: name }).first();

async function openRowMenu(page: Page, name: string): Promise<void> {
  const target = row(page, name);
  await target.hover();
  await target.locator('.dp-row-menu__button').click();
}

test.beforeAll(async () => {
  seed = parseJson<Seed>(await readFile(path.join(process.cwd(), 'test-results', 'seed.json'), 'utf8'));
  await seedPipeline();
  await seedDataset();
  created.queue = (await api<{ id: string }>('queues.create', { name: queueName })).id;
});

test.afterAll(async () => {
  for (const id of created.roots) {
    await api('projects.delete', { project: id, force: true, delete_contents: true });
  }
  if (created.queue) await api('queues.delete', { queue: created.queue, force: true });
});

test('new dataset and new pipeline dialogs show the SDK snippets', async ({ page }) => {
  await signIn(page);
  await page.goto('/datasets');
  await page.getByText('NEW DATASET', { exact: true }).click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText('CREATE NEW DATASET')).toBeVisible();
  await expect(dialog.getByText('clearml-data create --project DatasetProject --name HelloDataset')).toBeVisible();
  await dialog.locator('[data-id=SDKTab]').click();
  await expect(dialog.getByText('Dataset.create(')).toBeVisible();
  await dialog.getByRole('button', { name: 'Close dialog' }).click();
  await expect(dialog).toBeHidden();

  await page.goto('/pipelines');
  await page.getByText('NEW PIPELINE', { exact: true }).click();
  await expect(dialog.getByText('CREATE NEW PIPELINE')).toBeVisible();
  await expect(dialog.getByText('PipelineDecorator.pipeline(')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
});

test('pipeline runs: run, abort, archive, restore and delete', async ({ page }) => {
  await signIn(page);
  await page.goto('/pipelines');
  await card(page, pipelineName).click();
  await page.locator('.dp-table').waitFor();
  await expect(row(page, 'e2e run A')).toContainText('Completed');
  await expect(row(page, 'e2e run B')).toContainText('Failed');

  await openRowMenu(page, 'e2e run A');
  await expect(page.getByRole('menuitem')).toHaveText(['Details', 'Run', 'Run in New Pipeline', 'Abort', 'Continue', 'Add Tag', 'Archive', 'Export']);
  await page.keyboard.press('Escape');

  await openRowMenu(page, 'e2e run B');
  await page.locator('[data-id=runButton]').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText('NEW RUN')).toBeVisible();
  await dialog.locator('input').last().click();
  await page.getByText(queueName, { exact: false }).first().click();
  const started = page.waitForResponse((response) => response.url().includes('pipelines.start_pipeline'));
  await dialog.getByRole('button', { name: 'RUN' }).click();
  expect((await started).status()).toBe(200);
  await expect(page.getByRole('dialog').getByText('NO WORKERS ON QUEUE')).toBeVisible();
  await page.getByRole('dialog').getByRole('button', { name: 'OK' }).click();
  await page.goBack();
  await page.locator('.dp-table').waitFor();

  const pending = page.locator('.dp-table tbody tr', { hasText: 'Pending' }).first();
  await expect(pending).toBeVisible();
  await pending.hover();
  await pending.locator('.dp-row-menu__button').click();
  await page.locator('[data-id=abortButton]').click();
  await page.getByRole('dialog').getByRole('button', { name: 'ABORT' }).click();
  await expect(page.locator('.dp-table tbody tr', { hasText: 'Pending' })).toHaveCount(0);
  await expect(page.locator('.dp-table tbody tr', { hasText: 'Aborted' }).first()).toBeVisible();

  await openRowMenu(page, 'e2e run C');
  await page.locator('[data-id=archiveButton]').click();
  await expect(row(page, 'e2e run C')).toHaveCount(0);
  await page.getByText('OPEN ARCHIVE').click();
  await expect(row(page, 'e2e run C')).toBeVisible();
  await openRowMenu(page, 'e2e run C');
  await expect(page.getByRole('menuitem', { name: 'Restore from Archive' })).toBeVisible();
  await page.locator('[data-id=deleteButton]').click();
  await expect(page.getByRole('dialog').getByText('DELETE PIPELINE RUN')).toBeVisible();
  await page.getByRole('dialog').getByRole('button', { name: /^delete$/i }).click();
  await expect(row(page, 'e2e run C')).toHaveCount(0);
  await expectDeleted('tasks.get_by_id', { task: ids.runC });
});

test('pipeline run detail: DAG, step info and console', async ({ page }) => {
  await signIn(page);
  await page.goto('/pipelines');
  await card(page, pipelineName).click();
  await page.locator('.dp-table').waitFor();
  await row(page, 'e2e run A').dblclick();
  await expect(page.getByText('stage_data', { exact: true }).first()).toBeVisible();
  await expect(page.getByText('stage_train', { exact: true }).first()).toBeVisible();
  await page.getByText('stage_data', { exact: true }).first().click();
  await expect(page.getByText('STEP INFO')).toBeVisible();
  await page.locator('[data-id=consoleDetailsButton]').click();
  await expect(page.getByText('e2e step log e2e run A')).toBeVisible();
});

test('pipeline card menu: rename, tag, clone into a new run', async ({ page }) => {
  await signIn(page);
  await page.goto('/pipelines');
  const target = card(page, pipelineName);
  await target.getByTitle('Card menu').click();
  await expect(page.getByRole('menuitem')).toHaveText(['Clone', 'Rename', 'Add Tag', 'Delete']);
  await page.locator('[data-id=renameButton]').click();
  await page.locator('.dp-card input').first().fill(renamedPipeline);
  await page.keyboard.press('Enter');
  await expect(card(page, renamedPipeline)).toBeVisible();

  await card(page, renamedPipeline).getByTitle('Card menu').click();
  await page.locator('[data-id=addTagButton]').hover();
  await page.getByPlaceholder('Search or add tag').fill('e2e-dp-tag');
  await page.keyboard.press('Enter');
  await expect(card(page, renamedPipeline).getByText('e2e-dp-tag')).toBeVisible();

  await card(page, renamedPipeline).getByTitle('Card menu').click();
  await page.locator('[data-id=runInNewPipelineButton]').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText('RUN IN NEW PIPELINE')).toBeVisible();
  await dialog.locator('input').nth(0).fill('e2e-cloned-pipeline');
  await dialog.locator('input').last().click();
  await page.getByText(queueName, { exact: false }).first().click();
  const started = page.waitForResponse((response) => response.url().includes('pipelines.start_pipeline'));
  await dialog.getByRole('button', { name: 'RUN' }).click();
  expect((await started).status()).toBe(200);
  await expect(page).toHaveURL(/\/pipelines\/[^/]+\/tasks\/[^/]+$/);
});

test('dataset versions: info, content, preview and console tabs', async ({ page }) => {
  await signIn(page);
  await page.goto('/datasets');
  await card(page, datasetName).click();
  await expect(page.getByText('e2e ver 1', { exact: true }).first()).toBeVisible();
  await page.getByText('e2e ver 2', { exact: true }).first().click();
  await expect(page.getByText('VERSION INFO')).toBeVisible();
  await expect(page.getByText('second version')).toBeVisible();
  await page.locator('[data-id=detailsButton]').click();
  await page.getByRole('button', { name: 'CONTENT', exact: true }).click();
  await expect(page.getByText('e2e-a.csv')).toBeVisible();
  await page.getByRole('button', { name: 'CONSOLE', exact: true }).click();
  await expect(page.getByText(/e2e dataset log/)).toBeVisible();
  await page.getByRole('button', { name: 'PREVIEW', exact: true }).click();
  await expect(page.getByRole('button', { name: 'PREVIEW', exact: true })).toBeVisible();
});

test('dataset version menu publishes and dataset card renames then deletes', async ({ page }) => {
  await signIn(page);
  await page.goto('/datasets');
  await card(page, datasetName).click();
  await expect(page.getByText('VERSION INFO')).toBeVisible();
  await page.locator('.dp-view-toggle--tasks .dp-toggle__button', { has: page.locator('.al-ico-table-view') }).click();
  await expect(row(page, 'e2e ver 2')).toBeVisible();
  const published = page.waitForResponse((response) => response.url().includes('tasks.publish_many'));
  await row(page, 'e2e ver 2').click({ button: 'right' });
  await page.locator('[data-id="Publish Option"]').click();
  await page.getByRole('dialog').getByRole('button', { name: /publish/i }).click();
  expect((await published).status()).toBe(200);
  await expect(row(page, 'e2e ver 2')).toContainText('Published');

  await page.goto('/datasets');
  await card(page, datasetName).getByTitle('Card menu').click();
  await expect(page.getByRole('menuitem')).toHaveText(['Rename', 'Add Tag', 'Delete']);
  await page.locator('[data-id=renameButton]').click();
  await page.locator('.dp-card input').first().fill('e2e-hello-renamed');
  await page.keyboard.press('Enter');
  await expect(card(page, 'e2e-hello-renamed')).toBeVisible();

  await card(page, 'e2e-hello-renamed').getByTitle('Card menu').click();
  await page.locator('[data-id=deleteButton]').click();
  const dialog = page.getByRole('dialog');
  await expect(dialog.getByText('DELETE DATASET')).toBeVisible();
  await dialog.getByRole('button', { name: 'DELETE' }).click();
  await expect(dialog.getByText(/non-empty datasets/)).toBeVisible();
  await dialog.getByRole('button', { name: 'CANCEL' }).click();

  // The server only deletes a dataset once all its versions are archived.
  const versions = await api<{ tasks: { id: string }[] }>('tasks.get_all_ex', { project: [datasetProjectId], search_hidden: true, only_fields: ['name'] });
  await api('tasks.archive_many', { ids: versions.tasks.map((task) => task.id) });
  await page.reload();
  await card(page, 'e2e-hello-renamed').getByTitle('Card menu').click();
  await page.locator('[data-id=deleteButton]').click();
  await dialog.getByRole('button', { name: 'DELETE' }).click();
  await expect(card(page, 'e2e-hello-renamed')).toHaveCount(0);
  await expectDeleted('projects.get_by_id', { project: datasetProjectId });
  for (const version of versions.tasks) await expectDeleted('tasks.get_by_id', { task: version.id });
});
