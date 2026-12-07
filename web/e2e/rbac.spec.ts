import { expect, test, type Page } from '@playwright/test';
import { apiChecked, apiRaw } from './api';

// RBAC screens against the SSO stack in test/sso with compose.multicompany.yaml and compose.rbac.yaml.
// The server does not enforce access yet, so these specs only check what the screens show.
const stamp = Date.now();
const PASSWORDS: Record<string, string> = { ada: 'synthetic-pass-ada', ken: 'synthetic-pass-ken', lin: 'synthetic-pass-lin' };
const GROUP = 'team-a';

type Me = { rbac?: { enabled?: boolean } };

// The first grant needs an administrator: `ada` is mapped to admin by test/sso/compose.rbac.yaml.
const admin: { token?: string } = {};

async function api<T = Record<string, unknown>>(endpoint: string, body: Record<string, unknown> = {}): Promise<T> {
  return apiChecked<T>(endpoint, body, `Bearer ${admin.token}`);
}

async function ssoSignIn(page: Page, user: string): Promise<void> {
  await page.goto('/login');
  await page.getByRole('link', { name: 'SIGN IN WITH KEYCLOAK' }).click();
  await page.locator('#username').fill(user);
  await page.locator('#password').fill(PASSWORDS[user]);
  await page.locator('#kc-login').click();
  await expect(page).toHaveURL(/\/dashboard$/);
  await dismissWelcome(page);
}

async function dismissWelcome(page: Page): Promise<void> {
  const welcome = page.getByRole('button', { name: 'GET STARTED' });
  try {
    await welcome.waitFor({ state: 'visible', timeout: 8000 });
    await welcome.click();
    await page.getByText('GETTING STARTED').waitFor({ state: 'visible', timeout: 5000 });
    await page.keyboard.press('Escape');
    await expect(page.getByText('GETTING STARTED')).toBeHidden();
  } catch {
    // The dialog only opens on a first login.
  }
}


test.beforeAll(async ({ browser }) => {
  const modes = await apiRaw<{ sso_providers?: unknown[] }>('login.supported_modes', {});
  test.skip((modes.data.sso_providers ?? []).length === 0, 'SSO is not enabled on this server');
  const page = await browser.newPage();
  await ssoSignIn(page, 'ada');
  admin.token = (await page.evaluate(() => localStorage.getItem('clearml-react-token'))) ?? '';
  await page.close();
  const me = await api<Me>('users.get_current_user', {});
  test.skip(me.rbac?.enabled !== true, 'RBAC is not enabled on this server');
});

function card(page: Page, name: string) {
  return page.locator('.project-card', { has: page.locator('.project-name', { hasText: new RegExp(`^${name}$`) }) });
}

type Fixture = { parent: string; parentId: string; view: string; viewId: string; edit: string; editId: string; manage: string; manageId: string };

const fixture: Fixture = { parent: '', parentId: '', view: '', viewId: '', edit: '', editId: '', manage: '', manageId: '' };

async function createProject(name: string): Promise<string> {
  return (await api<{ id: string }>('projects.create', { name })).id;
}

async function grant(project: string, groups: string[], level: string): Promise<void> {
  await api('access_rules.create', { project, groups, level });
}

test.beforeAll(async () => {
  const parent = `rbac-e2e-${stamp}`;
  const parentId = await createProject(parent);
  const view = `${parent}/sub-view`;
  const edit = `${parent}/sub-edit`;
  const manage = `${parent}/sub-manage`;
  const [viewId, editId, manageId] = [await createProject(view), await createProject(edit), await createProject(manage)];
  // Only the owners group holds the parent, so team-a sees it as a name-only row.
  await grant(parentId, [`owners-${stamp}`], 'manage');
  await grant(viewId, [GROUP], 'view');
  await grant(editId, [GROUP], 'edit');
  await grant(manageId, [GROUP], 'manage');
  Object.assign(fixture, { parent, parentId, view, viewId, edit, editId, manage, manageId });
});

test('Access Rules page lists grants for an administrator', async ({ page }) => {
  await ssoSignIn(page, 'ada');
  await page.goto('/settings/access-rules');
  const row = page.locator('tr', { hasText: fixture.view });
  await expect(row).toContainText('Read Only');
  await expect(row).toContainText(GROUP);
  await expect(page.locator('tr', { hasText: fixture.manage })).toContainText('Manage');
  await expect(page.locator('tr', { hasText: fixture.edit })).toContainText('Read & Modify');
});

test('team-a member sees restricted ancestors by name only and buttons follow the level', async ({ page }) => {
  await ssoSignIn(page, 'lin');
  await page.goto('/projects');
  const parent = card(page, fixture.parent);
  await expect(parent).toHaveClass(/project-card--restricted/);
  await expect(parent.getByText('Restricted')).toBeVisible();
  await parent.locator('.card-name').click();
  await expect(page).toHaveURL(new RegExp(`/projects/${fixture.parentId}/projects$`));
  await expect(card(page, 'sub-view')).toBeVisible();
  await expect(card(page, 'sub-edit')).toBeVisible();

  await page.goto(`/projects/${fixture.viewId}/tasks`);
  await expect(page.locator('[data-id="New Experiment"]')).toBeDisabled();
  await page.goto(`/projects/${fixture.editId}/tasks`);
  await expect(page.locator('[data-id="New Experiment"]')).toBeEnabled();
  await page.goto(`/projects/${fixture.viewId}/models`);
  await expect(page.locator('.mdl-page')).toBeVisible();
});

test('Access tab shows for manage only and edits that project grants', async ({ page }) => {
  await ssoSignIn(page, 'lin');
  await page.goto(`/projects/${fixture.parentId}/projects`);
  await card(page, 'sub-view').getByRole('button', { name: 'Project menu' }).click();
  await page.locator('.pr-menu-item', { hasText: 'Settings' }).click();
  await expect(page.getByRole('tab', { name: 'GENERAL' })).toBeVisible();
  await expect(page.getByRole('tab', { name: 'ACCESS' })).toHaveCount(0);
  await page.keyboard.press('Escape');

  await card(page, 'sub-manage').getByRole('button', { name: 'Project menu' }).click();
  await page.locator('.pr-menu-item', { hasText: 'Settings' }).click();
  await page.getByRole('tab', { name: 'ACCESS' }).click();
  await expect(page.getByText(GROUP).first()).toBeVisible();
  await expect(page.getByText(fixture.parent).first()).toBeVisible();
});

test('a person in two groups switches workspace', async ({ page }) => {
  await ssoSignIn(page, 'ken');
  const current = async (): Promise<string> => {
    await page.getByRole('button', { name: 'User menu' }).click();
    await expect(page.getByRole('menuitemradio')).toHaveCount(2);
    const name = (await page.getByRole('menuitemradio', { checked: true }).innerText()).trim();
    return name;
  };
  const first = await current();
  const other = page.getByRole('menuitemradio', { checked: false });
  const otherName = (await other.innerText()).trim();
  expect(otherName).not.toBe(first);
  await other.click();
  await expect(page.getByRole('button', { name: 'User menu' })).toBeVisible();
  await dismissWelcome(page);
  expect(await current()).toBe(otherName);
  await page.keyboard.press('Escape');

  // ken is an admin of Beta and a plain user of the default company, so only Beta lists Access Rules.
  const inBeta = otherName === 'Beta';
  await page.goto('/settings/profile');
  await dismissWelcome(page);
  await expect(page.getByText('Access Rules', { exact: true })).toHaveCount(inBeta ? 1 : 0);
});

test('a person with one group has no Workspace menu and no Access Rules page', async ({ page }) => {
  await ssoSignIn(page, 'lin');
  await page.getByRole('button', { name: 'User menu' }).click();
  await expect(page.getByRole('menuitemradio')).toHaveCount(0);
  await page.keyboard.press('Escape');
  await page.goto('/settings/access-rules');
  await expect(page.getByRole('heading', { name: 'ACCESS RULES' })).toHaveCount(0);
});

test('queue changes are for administrators only', async ({ page }) => {
  await ssoSignIn(page, 'lin');
  await page.goto('/workers-and-queues/queues');
  await expect(page.getByRole('button', { name: 'NEW QUEUE' })).toBeDisabled();
  await page.context().clearCookies();
  await page.evaluate(() => localStorage.clear());
  await ssoSignIn(page, 'ada');
  await page.goto('/workers-and-queues/queues');
  await expect(page.getByRole('button', { name: 'NEW QUEUE' })).toBeEnabled();
});
