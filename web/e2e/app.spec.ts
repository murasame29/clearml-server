import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import type { Seed } from './global-setup';
import { parseJson } from '../src/lib/json';

const USERNAME = process.env.E2E_USERNAME ?? 'demo';
const PASSWORD = process.env.E2E_PASSWORD ?? 'demo1234';
const SIMPLE_USER = process.env.E2E_SIMPLE_USER ?? 'Default User';
const ACCESS_KEY = process.env.E2E_ACCESS_KEY ?? 'EGRTCO8JMSIGI6S39GTP43NFWXDQOW';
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
  await expect(page.getByText('RECENT PROJECTS')).toBeVisible();
}

// Official list pages hide the search box behind a "Search" icon button.
async function searchFor(page: Page, value: string): Promise<void> {
  await page.getByRole('button', { name: 'Search', exact: true }).first().click();
  await page.getByRole('textbox', { name: /^Search(?! all)/ }).first().fill(value);
}

async function navigate(page: Page, label: string): Promise<void> {
  await page.getByRole('link', { name: label, exact: true }).click();
}

test.beforeAll(async () => {
  seed = parseJson<Seed>(await readFile(path.join(process.cwd(), 'test-results', 'seed.json'), 'utf8'));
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
  await page.getByRole('button', { name: 'User menu' }).click();
  await page.getByRole('menuitem', { name: 'Logout' }).click();
  await expect(page).toHaveURL(/\/login$/);
});

test('dashboard shows projects, reports, and tasks', async ({ page }) => {
  await signIn(page);
  await expect(page.getByText('RECENT PROJECTS')).toBeVisible();
  await expect(page.locator('.project-card').getByText(seed.projectName)).toBeVisible();
  await expect(page.getByText('RECENT REPORTS')).toBeVisible();
  await expect(page.getByText(seed.reportName)).toBeVisible();
  await expect(page.getByText('RECENT TASKS')).toBeVisible();
  await expect(page.getByText(seed.taskName)).toBeVisible();
  await page.getByText(seed.taskName).click();
  await expect(page).toHaveURL(new RegExp(`/projects/[^/]+/tasks/${seed.taskId}`));
});

test('projects list, search, and detail', async ({ page }) => {
  await signIn(page);
  await navigate(page, 'Projects');
  await expect(page).toHaveURL(/\/dashboard$/);
  await page.getByRole('link', { name: 'VIEW ALL' }).first().click();
  await expect(page).toHaveURL(/\/projects$/);
  await expect(page.getByRole('button', { name: 'NEW PROJECT' })).toBeVisible();
  await searchFor(page, seed.projectName);
  await expect(page.getByText(seed.projectName)).toBeVisible();
  await page.getByText(seed.projectName).click();
  // Official projectRedirectGuard: projects with a description open on the overview.
  await expect(page).toHaveURL(new RegExp(`/projects/${seed.projectId}/overview`));
  await page.goto(`/projects/${seed.projectId}/tasks`);
  await expect(page.getByText(seed.taskName).first()).toBeVisible();
});

test('experiment detail tabs render seeded data', async ({ page }) => {
  await signIn(page);
  await page.goto('/projects/*/tasks');
  await searchFor(page, seed.taskName);
  await page.getByText(seed.taskName).first().click();
  await expect(page).toHaveURL(new RegExp(`/projects/[^/]+/tasks/${seed.taskId}`));

  await page.getByRole('button', { name: 'CONFIGURATION' }).click();
  await expect(page.getByText('learning_rate').first()).toBeVisible();
  await expect(page.getByText('0.001').first()).toBeVisible();

  await page.getByRole('button', { name: 'ARTIFACTS' }).click();
  await page.getByRole('button', { name: 'CONSOLE' }).click();
  await expect(page.getByText('E2E console output: training started').first()).toBeVisible();

  await page.getByRole('button', { name: 'SCALARS' }).click();
  await expect(page.locator('.js-plotly-plot').first()).toBeVisible();

  await page.getByRole('button', { name: 'PLOTS' }).click();
  await expect(page.locator('.js-plotly-plot').first()).toBeVisible();

  await page.getByRole('button', { name: 'DEBUG SAMPLES' }).click();
  await expect(page.getByText('debug').first()).toBeVisible();
});

test('models list and detail', async ({ page }) => {
  await signIn(page);
  await page.goto('/projects/*/models');
  await searchFor(page, seed.modelName);
  await page.getByText(seed.modelName).first().dblclick();
  await expect(page).toHaveURL(new RegExp(`/projects/[^/]+/models/${seed.modelId}`));
  await expect(page.getByText('PyTorch').first()).toBeVisible();
  await expect(page.getByText('file:///tmp/e2e-model.bin').first()).toBeVisible();
});

test('workers and queues pages render seeded queue', async ({ page }) => {
  await signIn(page);
  await navigate(page, 'Workers & Queues');
  await expect(page).toHaveURL(/\/workers-and-queues\/workers$/);
  await page.goto('/workers-and-queues/queues');
  await expect(page.getByText('E2E Queue').first()).toBeVisible();
});

test('reports list and markdown detail', async ({ page }) => {
  await signIn(page);
  await page.getByRole('link', { name: 'VIEW ALL' }).nth(1).click();
  await expect(page).toHaveURL(/\/reports$/);
  await searchFor(page, seed.reportName);
  await page.getByText(seed.reportName).first().click();
  await expect(page).toHaveURL(new RegExp(`/reports/[^/]+/${seed.reportId}`));
  await expect(page.getByRole('heading', { name: 'E2E Report' })).toBeVisible();
  await expect(page.getByRole('cell', { name: 'accuracy' })).toBeVisible();
});

test('pipelines, endpoints and datasets pages render', async ({ page }) => {
  await signIn(page);
  await navigate(page, 'Pipelines');
  await expect(page.getByText(seed.pipelineName).first()).toBeVisible();
  await navigate(page, 'Model Endpoints');
  await expect(page).toHaveURL(/\/endpoints\/active$/);
  await expect(page.getByText(seed.endpointName).first()).toBeVisible();
  await navigate(page, 'Datasets');
  await expect(page).toHaveURL(/\/datasets$/);
});

test('settings sections render and navigate', async ({ page }) => {
  await signIn(page);
  await page.getByRole('button', { name: 'User menu' }).click();
  await page.getByRole('menuitem', { name: 'Settings' }).click();
  await expect(page).toHaveURL(/\/settings\/profile$/);
  await expect(page.getByRole('button', { name: 'Copy user ID' })).toBeVisible();

  await page.getByRole('link', { name: 'Configuration', exact: true }).click();
  await expect(page).toHaveURL(/\/settings\/webapp-configuration$/);
  await expect(page.getByText('USER PREFERENCES')).toBeVisible();
  await expect(page.getByText('Show Hidden Projects')).toBeVisible();

  await page.getByRole('link', { name: 'Workspace', exact: true }).click();
  await expect(page).toHaveURL(/\/settings\/workspace-configuration$/);
  await expect(page.getByText('API CREDENTIALS')).toBeVisible();
  if (seed.loginMode === 'simple') {
    await expect(page.getByText(ACCESS_KEY)).toBeVisible();
  }

  await page.getByRole('link', { name: 'Storage Cleanup', exact: true }).click();
  await expect(page).toHaveURL(/\/settings\/storage-credentials$/);
  await page.getByRole('button', { name: /AWS S3 Storage/ }).click();
  await expect(page.getByText('AWS STORAGE CREDENTIALS')).toBeVisible();
  await expect(page.getByRole('button', { name: 'SAVE' })).toBeDisabled();
  await page.getByLabel('Default Region').fill('us-east-1');
  await expect(page.getByRole('button', { name: 'SAVE' })).toBeEnabled();
  await page.getByRole('button', { name: 'RESET CHANGES' }).click();
  await expect(page.getByLabel('Default Region')).toHaveValue('');
});

test('appearance and help dialogs open from the header', async ({ page }) => {
  await signIn(page);
  await page.getByRole('button', { name: 'User menu' }).click();
  await page.getByRole('menuitem', { name: 'Appearance' }).click();
  await page.getByRole('radio', { name: 'Dark' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await page.getByRole('radio', { name: 'Light' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await page.getByRole('button', { name: 'Close dialog' }).click();

  await page.getByRole('button', { name: 'Help' }).click();
  await page.getByRole('menuitem', { name: 'Pro Tips' }).click();
  await expect(page.getByText('1 / ')).toBeVisible();
  await page.getByRole('button', { name: 'Next tip' }).click();
  await expect(page.getByText('2 / ')).toBeVisible();
  await page.getByRole('button', { name: 'Close dialog' }).click();

  await page.getByRole('button', { name: 'Help' }).click();
  await page.getByRole('menuitem', { name: 'ClearML Python Package setup' }).click();
  await expect(page.getByText('pip install clearml')).toBeVisible();
  await page.getByRole('tab', { name: 'JUPYTER NOTEBOOK' }).click();
  await expect(page.getByText(/%env CLEARML_API_HOST=/)).toBeVisible();
});

test('global search navigates to experiments', async ({ page }) => {
  await signIn(page);
  await page.getByRole('button', { name: 'Search all' }).click();
  await page.getByRole('tab', { name: 'TASKS' }).click();
  const input = page.getByRole('textbox', { name: 'Search all' });
  await input.fill(seed.taskName);
  await expect(page.getByRole('dialog').getByText(seed.taskName)).toBeVisible();
  await input.press('Enter');
  await expect(page).toHaveURL(/\/projects\/\*\/tasks\?search=/);
  await expect(page.getByText(seed.taskName)).toBeVisible();
});
