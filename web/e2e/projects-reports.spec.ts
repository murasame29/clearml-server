import { expect, test, type Page } from '@playwright/test';
import { api, expectDeleted } from './api';
import { signIn } from './auth';

const stamp = Date.now();


/** Looks up a project id through the API, failing the test unless exactly one project has that name. */
async function projectIdByName(name: string): Promise<string> {
  const { projects } = await api<{ projects: Array<{ id: string }> }>('projects.get_all_ex', { name: `^${name}$`, search_hidden: true });
  expect(projects).toHaveLength(1);
  return projects[0].id;
}

function card(page: Page, name: string) {
  return page.locator('.project-card', { has: page.locator('.project-name', { hasText: new RegExp(`^${name}$`) }) });
}

async function setMarkdown(page: Page, text: string) {
  await page.locator('.ace_editor').evaluate((el, value) => {
    const env: unknown = Reflect.get(el, 'env');
    const editor: unknown = typeof env === 'object' && env !== null ? Reflect.get(env, 'editor') : undefined;
    const setValue: unknown = typeof editor === 'object' && editor !== null ? Reflect.get(editor, 'setValue') : undefined;
    if (typeof setValue === 'function') Reflect.apply(setValue, editor, [value, -1]);
  }, text);
}

test('projects: create, sub project, move, delete', async ({ page }) => {
  const parent = `pr-parent-${stamp}`;
  const child = `pr-child-${stamp}`;
  await signIn(page);
  await page.goto('/projects');

  await page.getByRole('button', { name: 'NEW PROJECT' }).click();
  await page.getByLabel('Project name').fill(parent);
  await page.getByRole('button', { name: 'CREATE PROJECT' }).click();
  await expect(card(page, parent)).toBeVisible();

  await card(page, parent).getByRole('button', { name: 'Project menu' }).click();
  await page.locator('.pr-menu-panel').getByRole('button', { name: 'New Project' }).click();
  await expect(page.getByLabel('Create in')).toHaveValue(parent);
  await page.getByLabel('Project name').fill(child);
  await page.getByRole('button', { name: 'CREATE PROJECT' }).click();
  await expect(card(page, parent).getByText('1 sub projects')).toBeVisible();

  await card(page, parent).locator('.card-name').click();
  await expect(page).toHaveURL(/\/projects\/[0-9a-f]+\/projects$/);
  await expect(card(page, child)).toBeVisible();

  await card(page, child).getByRole('button', { name: 'Project menu' }).click();
  await page.locator('.pr-menu-item', { hasText: 'Move to' }).click();
  await page.getByLabel('Destination').fill('Projects root');
  await page.locator('.pr-select__option', { hasText: /^Projects root$/ }).click();
  await page.getByRole('button', { name: 'MOVE', exact: true }).click();
  await page.goto('/projects');
  await expect(card(page, child)).toBeVisible();

  for (const name of [child, parent]) {
    const projectId = await projectIdByName(name);
    await card(page, name).getByRole('button', { name: 'Project menu' }).click();
    await page.locator('.pr-menu-item', { hasText: 'Delete' }).click();
    await page.getByRole('button', { name: 'DELETE', exact: true }).click();
    await expect(card(page, name)).toHaveCount(0);
    await expectDeleted('projects.get_by_id', { project: projectId });
  }
});

test('project overview: edit markdown description', async ({ page }) => {
  const name = `pr-overview-${stamp}`;
  await signIn(page);
  await page.goto('/projects');
  await page.getByRole('button', { name: 'NEW PROJECT' }).click();
  await page.getByLabel('Project name').fill(name);
  await page.getByRole('button', { name: 'CREATE PROJECT' }).click();
  await expect(card(page, name)).toBeVisible();
  await card(page, name).locator('.card-name').click();
  await expect(page).toHaveURL(/\/tasks$/);
  const id = page.url().match(/projects\/([0-9a-f]+)\//)?.[1];
  await page.goto(`/projects/${id}/overview`);
  await page.getByRole('button', { name: 'ADD PROJECT OVERVIEW' }).click();
  await setMarkdown(page, '# Hello overview');
  await page.getByRole('button', { name: 'SAVE' }).click();
  await expect(page.getByRole('heading', { name: 'Hello overview' })).toBeVisible();
  await page.goto('/projects');
  await card(page, name).locator('.card-name').click();
  await expect(page).toHaveURL(/\/overview$/);

  await page.goto('/projects');
  const projectId = await projectIdByName(name);
  await card(page, name).getByRole('button', { name: 'Project menu' }).click();
  await page.locator('.pr-menu-item', { hasText: 'Delete' }).click();
  await page.getByRole('button', { name: 'DELETE', exact: true }).click();
  await expect(card(page, name)).toHaveCount(0);
  await expectDeleted('projects.get_by_id', { project: projectId });
});

test('reports: create, edit, publish, rename, archive, delete', async ({ page }) => {
  const name = `pr-report-${stamp}`;
  const renamed = `${name}-renamed`;
  await signIn(page);
  await page.goto('/reports');

  await page.getByRole('button', { name: 'NEW REPORT' }).first().click();
  await page.getByLabel('Report name').fill(name);
  await page.getByRole('button', { name: 'CREATE REPORT' }).click();
  await expect(page).toHaveURL(/\/reports\/[^/]+\/[0-9a-f]+$/);
  const reportId = page.url().split('/').at(-1) ?? '';
  expect(reportId).not.toBe('');

  await page.getByRole('button', { name: 'START EDITING THE REPORT' }).click();
  await setMarkdown(page, '# Report title\n\nBody text');
  await page.getByRole('button', { name: 'SAVE' }).click();
  await expect(page.getByRole('heading', { name: 'Report title' })).toBeVisible();

  await page.getByRole('button', { name: 'PUBLISH' }).click();
  await page.getByRole('button', { name: 'Publish', exact: true }).click();
  await expect(page.getByRole('button', { name: 'PUBLISH' })).toHaveCount(0);

  await page.goto('/reports');
  const reportCard = page.locator('.pr-report-card', { hasText: name });
  await expect(reportCard).toBeVisible();
  await expect(reportCard.getByText('Published')).toBeVisible();
  await reportCard.getByRole('button', { name: 'Report menu' }).click();
  await page.getByRole('button', { name: 'Rename' }).click();
  await page.getByLabel('Report name').fill(renamed);
  await page.getByLabel('Report name').press('Enter');
  const renamedCard = page.locator('.pr-report-card', { hasText: renamed });
  await expect(renamedCard).toBeVisible();

  await renamedCard.getByRole('button', { name: 'Report menu' }).click();
  await page.locator('.pr-menu-item', { hasText: /^Archive$/ }).click();
  await expect(renamedCard).toHaveCount(0);
  await page.getByRole('button', { name: 'OPEN ARCHIVE' }).click();
  await expect(renamedCard).toBeVisible();
  await renamedCard.getByRole('button', { name: 'Report menu' }).click();
  await page.locator('.pr-menu-item', { hasText: 'Delete' }).click();
  await page.getByRole('button', { name: 'DELETE', exact: true }).click();
  await expect(renamedCard).toHaveCount(0);
  await expectDeleted('tasks.get_by_id', { task: reportId });
});
