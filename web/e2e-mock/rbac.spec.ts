import { expect, test } from '@playwright/test';
import type { Page } from '@playwright/test';
import { ADMIN, MEMBER, baseApi, stringList } from './mock';

async function storedToken(page: Page): Promise<string | null> {
  try {
    return await page.evaluate(() => localStorage.getItem('clearml-react-token'));
  } catch {
    return null;
  }
}

const project = (id: string, name: string, extra: Record<string, unknown> = {}) => ({
  id,
  name,
  basename: name.split('/').at(-1),
  company: { id: 'c1' },
  stats: { active: { total_tasks: 3 } },
  ...extra,
});

test.describe('company switch', () => {
  test('lists workspaces and switches with auth.login', async ({ page }) => {
    const api = baseApi()
      .on('organization.get_user_companies', {
        companies: [
          { id: 'c1', name: 'Acme', current: true },
          { id: 'c2', name: 'Globex' },
        ],
      })
      .on('auth.login', { token: 'token-for-c2' })
      .unregister('access_rules.get_my_access');
    await api.install(page);
    await page.goto('/dashboard');
    await page.getByRole('button', { name: 'User menu' }).click();
    await expect(page.getByText('Workspace', { exact: true })).toBeVisible();
    await expect(page.getByRole('menuitemradio', { name: 'Acme' })).toHaveAttribute('aria-checked', 'true');
    await page.getByRole('menuitemradio', { name: 'Globex' }).click();
    await expect.poll(() => api.callsTo('auth.login').length).toBe(1);
    expect(api.callsTo('auth.login')[0].body).toEqual({ company: 'c2' });
    await expect.poll(() => storedToken(page)).toBe('token-for-c2');
  });

  test('hides the Workspace section with a single company', async ({ page }) => {
    const api = baseApi().on('organization.get_user_companies', { companies: [{ id: 'c1', name: 'Acme', current: true }] }).unregister('access_rules.get_my_access');
    await api.install(page);
    await page.goto('/dashboard');
    await page.getByRole('button', { name: 'User menu' }).click();
    await expect(page.getByRole('menuitem', { name: 'Appearance' })).toBeVisible();
    await expect(page.getByText('Workspace', { exact: true })).toHaveCount(0);
  });

  test('keeps My Work and Team\'s Work', async ({ page }) => {
    const api = baseApi().unregister('access_rules.get_my_access');
    await api.install(page);
    await page.goto('/dashboard');
    await expect(page.getByRole('button', { name: /My Work|Team's Work/ })).toBeVisible();
  });
});

test.describe('Access Rules page', () => {
  const rules = [
    { id: 'r1', project: 'p1', group: 'ml', level: 'view' },
    { id: 'r2', project: 'p1', group: 'ops', level: 'view' },
    { id: 'r3', project: 'p1', group: 'leads', level: 'manage' },
  ];

  test('is absent when RBAC is off', async ({ page }) => {
    const api = baseApi().unregister('access_rules.get_my_access');
    await api.install(page);
    await page.goto('/settings/profile');
    await expect(page.getByRole('link', { name: 'Workspace' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Access Rules' })).toHaveCount(0);
    await page.goto('/settings/access-rules');
    await expect(page).toHaveURL(/\/settings\/profile$/);
  });

  test('is absent for non-admins', async ({ page }) => {
    const api = baseApi(MEMBER).on('access_rules.get_my_access', { access: {} });
    await api.install(page);
    await page.goto('/settings/profile');
    await expect(page.getByRole('link', { name: 'Workspace' })).toBeVisible();
    await expect(page.getByRole('link', { name: 'Access Rules' })).toHaveCount(0);
  });

  test('lists, adds, edits and removes rules', async ({ page }) => {
    const api = baseApi(ADMIN)
      .on('access_rules.get_my_access', { access: {} })
      .on('access_rules.get_all', { rules })
      .on('projects.get_all_ex', { projects: [project('p1', 'vision'), project('p2', 'nlp')] })
      .on('user_groups.get_all', { groups: [{ name: 'ml', source: 'scim' }, { name: 'ops', source: 'config' }, { name: 'leads' }] })
      .on('access_rules.create', { ids: ['r9'] })
      .on('access_rules.delete', {});
    await api.install(page);
    await page.goto('/settings/profile');
    await page.getByRole('link', { name: 'Access Rules' }).click();

    const table = page.locator('table.access-table');
    await expect(table.getByRole('row', { name: /vision Read Only ml ops/ })).toBeVisible();
    await expect(table.getByRole('row', { name: /vision Manage leads/ })).toBeVisible();

    await page.getByRole('button', { name: 'ADD RULES' }).click();
    const dialog = page.getByRole('dialog', { name: 'ADD ACCESS RULES' });
    await expect(dialog.getByRole('button', { name: 'ADD', exact: true })).toBeDisabled();
    await dialog.getByLabel('Project').selectOption('p2');
    await dialog.getByLabel('Permission').selectOption('edit');
    await dialog.getByRole('checkbox', { name: 'ml' }).check();
    await dialog.getByLabel('Group name').fill('Extra Team');
    await dialog.getByRole('button', { name: 'Add group' }).click();
    await dialog.getByRole('button', { name: 'ADD', exact: true }).click();
    await expect(dialog).toHaveCount(0);
    expect(api.callsTo('access_rules.create')[0].body).toEqual({ project: 'p2', groups: ['ml', 'Extra Team'], level: 'edit' });

    await table.getByRole('row', { name: /vision Read Only/ }).getByRole('button', { name: /Edit rule/ }).click();
    const edit = page.getByRole('dialog', { name: 'EDIT RULE' });
    await edit.getByRole('checkbox', { name: 'ops' }).uncheck();
    await edit.getByRole('button', { name: 'SAVE' }).click();
    await expect(edit).toHaveCount(0);
    expect(api.callsTo('access_rules.delete')[0].body).toEqual({ ids: ['r2'] });

    page.once('dialog', (confirm) => void confirm.accept());
    await table.getByRole('row', { name: /vision Manage/ }).getByRole('button', { name: /Remove rule/ }).click();
    await expect.poll(() => api.callsTo('access_rules.delete').length).toBe(2);
    expect(api.callsTo('access_rules.delete')[1].body).toEqual({ ids: ['r3'] });
  });
});

test.describe('projects', () => {
  const levels: Record<string, string> = { a: 'none', b: 'view', c: 'edit', root: 'manage' };

  test('greys restricted ancestors and disables writes for view', async ({ page }) => {
    const api = baseApi()
      .on('access_rules.get_my_access', (body) => ({
        access: Object.fromEntries(stringList(body.projects).map((id) => [id, levels[id] ?? 'manage'])),
      }))
      .on('projects.get_all_ex', {
        projects: [
          project('a', 'secret', { sub_projects: [{ id: 'a1', name: 'secret/open' }] }),
          project('b', 'readonly'),
          project('c', 'editable'),
        ],
      });
    await api.install(page);
    await page.goto('/projects');

    const cards = page.locator('[data-id="projectCard"]');
    await expect(cards).toHaveCount(4);
    const secret = cards.filter({ hasText: 'secret' }).first();
    await expect(secret).toHaveClass(/project-card--restricted/);
    await expect(secret.getByText('Restricted')).toBeVisible();
    await expect(secret.getByRole('button', { name: 'Project menu' })).toHaveCount(0);

    const readonly = cards.filter({ hasText: 'readonly' });
    await expect(readonly).not.toHaveClass(/restricted/);
    await readonly.getByRole('button', { name: 'Project menu' }).click();
    await expect(page.getByRole('button', { name: 'New Project' }).last()).toBeDisabled();
    await expect(page.getByRole('button', { name: 'Delete' })).toBeDisabled();
    await expect(page.getByRole('button', { name: 'Move to' })).toBeDisabled();
  });

  test('project Access tab shows own and inherited grants', async ({ page }) => {
    const api = baseApi()
      .on('access_rules.get_my_access', (body) => ({ access: Object.fromEntries(stringList(body.projects).map((id) => [id, 'manage'])) }))
      .on('projects.get_all_ex', (body) => {
        if (typeof body.name === 'string') return { projects: [{ id: 'root', name: 'team' }] };
        return { projects: [project('child', 'team/models', { stats: undefined })] };
      })
      .on('access_rules.get_all', (body) => {
        expect(stringList(body.project)).toEqual(['child', 'root']);
        return {
          rules: [
            { id: 'own', project: 'child', group: 'ml', level: 'edit' },
            { id: 'up', project: 'root', group: 'leads', level: 'manage' },
          ],
        };
      })
      .on('user_groups.get_all', { groups: [{ name: 'ml' }, { name: 'leads' }] })
      .on('access_rules.create', { ids: ['n'] });
    await api.install(page);
    await page.goto('/projects');
    await page.locator('[data-id="projectCard"]').filter({ hasText: 'models' }).getByRole('button', { name: 'Project menu' }).click();
    await page.getByRole('button', { name: 'Project Settings' }).click();
    await page.getByRole('tab', { name: 'ACCESS' }).click();

    const table = page.getByRole('table', { name: 'Project access' });
    await expect(table.getByRole('row', { name: /Read & Modify ml This project/ })).toBeVisible();
    const inherited = table.getByRole('row', { name: /Manage leads Inherited from team/ });
    await expect(inherited).toBeVisible();
    await expect(inherited.getByRole('button')).toHaveCount(0);
    expect(api.callsTo('projects.get_all_ex').some((call) => call.body.name === '^(?:team)$')).toBe(true);

    await page.getByRole('button', { name: 'ADD RULES' }).click();
    const dialog = page.getByRole('dialog', { name: 'ADD ACCESS RULES' });
    await expect(dialog.getByLabel('Project')).toBeDisabled();
    await dialog.getByRole('checkbox', { name: 'leads' }).check();
    await dialog.getByRole('button', { name: 'ADD', exact: true }).click();
    await expect.poll(() => api.callsTo('access_rules.create').length).toBe(1);
    expect(api.callsTo('access_rules.create')[0].body).toEqual({ project: 'child', groups: ['leads'], level: 'view' });
  });

  test('no Access tab when RBAC is off', async ({ page }) => {
    const api = baseApi().unregister('access_rules.get_my_access').on('projects.get_all_ex', { projects: [project('x', 'plain')] });
    await api.install(page);
    await page.goto('/projects');
    await page.locator('[data-id="projectCard"]').filter({ hasText: 'plain' }).getByRole('button', { name: 'Project menu' }).click();
    await page.getByRole('button', { name: 'Project Settings' }).click();
    await expect(page.getByRole('tab', { name: 'SCALAR VIEW DEFAULTS' })).toBeVisible();
    await expect(page.getByRole('tab', { name: 'ACCESS' })).toHaveCount(0);
  });
});
