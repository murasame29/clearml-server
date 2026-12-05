import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import type { Seed } from './global-setup';

const USERNAME = process.env.E2E_USERNAME ?? 'demo';
const PASSWORD = process.env.E2E_PASSWORD ?? 'demo1234';
const SIMPLE_USER = process.env.E2E_SIMPLE_USER ?? 'Default User';
const ACCESS_KEY = process.env.E2E_ACCESS_KEY ?? 'EGRTCO8JMSIGI6S39GTP43NFWXDQOW';
let seed: Seed;

function currentUserName(): string {
  return seed.loginMode === 'simple' ? SIMPLE_USER : 'Demo User';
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
  await expect(page.getByText('RECENT PROJECTS')).toBeVisible();
}

async function navigate(page: Page, label: string): Promise<void> {
  await page.getByRole('link', { name: label, exact: true }).click();
}

test.beforeAll(async () => {
  seed = JSON.parse(await readFile(path.join(process.cwd(), 'test-results', 'seed.json'), 'utf8')) as Seed;
});

test('login and logout', async ({ page }) => {
  await page.goto('/login');
  await expect(page.getByAltText('ClearML')).toBeVisible();
  if (seed.loginMode === 'simple') {
    await page.getByLabel('Full Name').fill(SIMPLE_USER);
    await page.getByRole('button', { name: 'START' }).click();
  } else {
    await page.getByLabel('Username').fill(USERNAME);
    await page.getByLabel('Password').fill('invalid-password');
    await page.getByRole('button', { name: 'LOGIN' }).click();
    await expect(page.getByRole('alert')).toBeVisible();
    await page.getByLabel('Password').fill(PASSWORD);
    await page.getByRole('button', { name: 'LOGIN' }).click();
  }
  await expect(page).toHaveURL(/\/dashboard$/);
  const userName = seed.loginMode === 'simple' ? SIMPLE_USER : 'Demo User';
  await page.getByRole('button', { name: userName }).click();
  await page.getByRole('menuitem', { name: 'Logout' }).click();
  await expect(page).toHaveURL(/\/login$/);
});

test('dashboard shows projects, reports, and tasks', async ({ page }) => {
  await signIn(page);
  await expect(page.getByText('RECENT PROJECTS')).toBeVisible();
  await expect(page.getByText(seed.projectName)).toBeVisible();
  await expect(page.getByText('RECENT REPORTS')).toBeVisible();
  await expect(page.getByText(seed.reportName)).toBeVisible();
  await expect(page.getByText('RECENT TASKS')).toBeVisible();
  await expect(page.getByText(seed.taskName)).toBeVisible();
  await page.getByRole('link', { name: 'Experiments', exact: true }).click();
  await expect(page).toHaveURL(/\/experiments$/);
});

test('projects list, search, and detail', async ({ page }) => {
  await signIn(page);
  await navigate(page, 'Projects');
  await expect(page.getByRole('button', { name: 'NEW PROJECT' })).toBeVisible();
  await page.getByRole('button', { name: 'Search', exact: true }).click();
  await page.getByPlaceholder('Search projects').fill(seed.projectName);
  await expect(page.getByText(seed.projectName)).toBeVisible();
  await page.getByText(seed.projectName).click();
  await expect(page).toHaveURL(new RegExp(`/projects/${seed.projectId}`));
  await expect(page.getByRole('heading', { name: seed.projectName })).toBeVisible();
  await expect(page.getByText(seed.taskName)).toBeVisible();
});

test('experiment detail tabs render seeded data', async ({ page }) => {
  await signIn(page);
  await navigate(page, 'Experiments');
  await page.getByRole('textbox', { name: 'Search experiments' }).fill(seed.taskName);
  await page.getByText(seed.taskName).click();
  await expect(page).toHaveURL(new RegExp(`/experiments/${seed.taskId}`));
  await expect(page.getByRole('heading', { name: seed.taskName })).toBeVisible();
  await expect(page.getByText('learning_rate')).not.toBeVisible();

  await page.getByRole('tab', { name: 'Hyperparameters' }).click();
  await expect(page.getByText('learning_rate')).toBeVisible();
  await expect(page.getByText('0.001')).toBeVisible();

  await page.getByRole('tab', { name: 'Configuration' }).click();
  await expect(page.getByText('optimizer')).toBeVisible();

  await page.getByRole('tab', { name: 'Artifacts' }).click();
  await expect(page.getByRole('heading', { name: 'Artifacts' })).toBeVisible();

  await page.getByRole('tab', { name: 'Models', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Input models' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Output models' })).toBeVisible();

  await page.getByRole('tab', { name: 'Scalars' }).click();
  await expect(page.getByText('accuracy / train')).toBeVisible();

  await page.getByRole('tab', { name: 'Plots' }).click();
  await expect(page.getByText('confusion / test')).toBeVisible();

  await page.getByRole('tab', { name: 'Debug Samples' }).click();
  await expect(page.getByText('debug / sample')).toBeVisible();

  await page.getByRole('tab', { name: 'Console' }).click();
  await expect(page.getByText('E2E console output: training started')).toBeVisible();
});

test('models list and detail', async ({ page }) => {
  await signIn(page);
  await navigate(page, 'Models');
  await page.getByPlaceholder('Search models').fill(seed.modelName);
  await expect(page.getByText(seed.modelName)).toBeVisible();
  await page.getByText(seed.modelName).click();
  await expect(page).toHaveURL(new RegExp(`/models/${seed.modelId}`));
  await expect(page.getByText('PyTorch')).toBeVisible();
  await expect(page.getByText('file:///tmp/e2e-model.bin')).toBeVisible();
});

test('queues can be created and deleted, workers tab renders', async ({ page }) => {
  await signIn(page);
  await navigate(page, 'Workers & Queues');
  await expect(page.getByText(seed.queueName)).toBeVisible();
  const createdName = `e2e-ui-created-${Date.now()}`;
  await page.getByRole('button', { name: 'New queue' }).click();
  await page.getByLabel('Queue name').fill(createdName);
  await page.getByLabel('Display name').fill('Created in E2E');
  await page.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(page.getByText(createdName)).toBeVisible();
  page.once('dialog', (dialog) => void dialog.accept());
  await page.getByRole('button', { name: `Delete ${createdName}` }).click();
  await expect(page.getByText(createdName)).not.toBeVisible();
  await page.getByRole('tab', { name: 'Workers' }).click();
  await expect(page).toHaveURL(/\/workers$/);
  await expect(page.getByRole('heading', { name: 'No workers', exact: true })).toBeVisible();
});

test('reports list, detail markdown, and creation', async ({ page }) => {
  await signIn(page);
  await navigate(page, 'Reports');
  await page.getByPlaceholder('Search reports').fill(seed.reportName);
  await page.getByText(seed.reportName).click();
  await expect(page).toHaveURL(new RegExp(`/reports/${seed.reportId}`));
  await expect(page.getByRole('heading', { name: 'E2E Report' })).toBeVisible();
  await expect(page.getByText('This report is rendered from')).toBeVisible();
  await expect(page.getByRole('cell', { name: 'accuracy' })).toBeVisible();

  await page.getByRole('link', { name: 'Back to reports' }).click();
  await page.getByRole('button', { name: 'New report' }).click();
  const name = `e2e-ui-created-report-${Date.now()}`;
  await page.getByLabel('Report name').fill(name);
  await page.getByLabel('Description').fill('Created by E2E');
  await page.getByRole('button', { name: 'Create', exact: true }).click();
  await expect(page).toHaveURL(/\/reports\/.+/);
  await expect(page.getByRole('heading', { name })).toBeVisible();
  const createdId = page.url().split('/').at(-1);
  await page.evaluate(async (id) => {
    const token = localStorage.getItem('clearml-react-token');
    await fetch('/api/reports.delete', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${token}` },
      body: JSON.stringify({ task: id, force: true }),
    });
  }, createdId);
});

test('pipelines and serving pages render', async ({ page }) => {
  await signIn(page);
  await navigate(page, 'Pipelines');
  await expect(page.getByText(seed.pipelineName)).toBeVisible();
  await navigate(page, 'Model Endpoints');
  await expect(page).toHaveURL(/\/endpoints$/);
  await expect(page.getByRole('cell', { name: seed.endpointName, exact: true })).toBeVisible();
  await navigate(page, 'Datasets');
  await expect(page).toHaveURL(/\/datasets$/);
  await expect(page.getByRole('heading', { name: 'Datasets', exact: true })).toBeVisible();
});

test('settings profile, credentials, and server tabs render', async ({ page }) => {
  await signIn(page);
  await page.getByRole('button', { name: currentUserName() }).click();
  await page.getByRole('menuitem', { name: 'Settings' }).click();
  await expect(page).toHaveURL(/\/settings$/);
  await expect(page.getByRole('heading', { name: 'User profile' })).toBeVisible();
  await page.getByRole('tab', { name: 'API Credentials' }).click();
  if (seed.loginMode === 'simple') {
    await expect(page.getByText(ACCESS_KEY)).toBeVisible();
  } else {
    await expect(page.getByText('Use an access key and its secret to sign in to the API and SDK.')).toBeVisible();
  }
  await page.getByRole('tab', { name: 'Server' }).click();
  await expect(page.getByText('React 19 · Vite 8 · TypeScript 7')).toBeVisible();
});

test('global search navigates to experiments', async ({ page }) => {
  await signIn(page);
  await page.getByLabel('Global search').fill(seed.taskName);
  await page.getByLabel('Global search').press('Enter');
  await expect(page).toHaveURL(/\/experiments\?search=/);
  await expect(page.getByText(seed.taskName)).toBeVisible();
});
