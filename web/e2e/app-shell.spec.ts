import { expect, test, type Page } from '@playwright/test';
import { api, seed, apiAs } from './api';
import type { Preferences } from '../src/lib/preferences';
import { signIn } from './auth';

const PROTO = { cookies: [], origins: [] };


async function reactPrefs(page: Page): Promise<Partial<Preferences>> {
  const data = await apiAs<{ preferences: Record<string, Partial<Preferences> | undefined> }>(page, 'users.get_preferences', {});
  return data.preferences.react_web ?? {};
}

async function setReactPrefs(page: Page, value: Partial<Preferences>) {
  await apiAs(page, 'users.set_preferences', { preferences: { react_web: value }, return_updated: false });
}

test('SigV4 presign matches the AWS documentation example', async () => {
  // Runs in Node: the deployed build does not serve source modules.
  const { presignGet } = await import('../src/features/app/sigv4');
  const url = await presignGet({
    host: 'examplebucket.s3.amazonaws.com', protocol: 'https:', path: '/test.txt', region: 'us-east-1',
    accessKey: 'AKIAIOSFODNN7EXAMPLE', secret: 'wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY', expiresIn: 86400, now: new Date('2013-05-24T00:00:00Z'),
  });
  expect(url).toContain('X-Amz-Signature=aeeed9bbccd4d02ee5c0109b86d86835f995330da4c265957d157751f604d404');
});

test('s3:// media asks for credentials and is signed once they are saved', async ({ page }) => {
  await signIn(page);
  const before = await reactPrefs(page);
  try {
    await page.evaluate(() => {
      const img = document.createElement('img');
      img.id = 'e2e-s3-image';
      img.src = 's3://e2e-shell-bucket/dir/pic one.png';
      document.body.appendChild(img);
    });
    const dialog = page.getByRole('dialog', { name: 'S3 Credentials' });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByText('Please provide credentials for bucket')).toContainText('e2e-shell-bucket');
    await dialog.getByRole('button', { name: 'SAVE CREDENTIALS' }).click();
    await expect(dialog.getByText('*Required').first()).toBeVisible();
    await dialog.getByPlaceholder('Key', { exact: true }).fill('AKIAE2ESHELL');
    await dialog.getByPlaceholder('Secret', { exact: true }).fill('e2e-shell-secret');
    await dialog.getByPlaceholder('AWS Region (e.g. us-east-2)').fill('eu-west-1');
    await dialog.getByRole('button', { name: 'SAVE CREDENTIALS' }).click();
    await expect(dialog).toBeHidden();
    await expect.poll(() => page.locator('#e2e-s3-image').getAttribute('src')).toContain('e2e-shell-bucket.s3.eu-west-1.amazonaws.com/dir/pic%20one.png?X-Amz-Algorithm=AWS4-HMAC-SHA256');
    const saved = (await reactPrefs(page)).s3Credentials ?? [];
    expect(saved.some((row) => row.Bucket === 'e2e-shell-bucket' && row.Key === 'AKIAE2ESHELL')).toBe(true);
  } finally {
    await setReactPrefs(page, before);
  }
});

test.describe('first login', () => {
  test.use({ storageState: PROTO });

  test('shows the welcome dialog once, then pro tips after the cooldown', async ({ page }) => {
    await signIn(page);
    // The official first-login flag is a missing `version` in the server-side preferences.
    await apiAs(page, 'users.set_preferences', { preferences: { version: null }, return_updated: false });
    await page.evaluate(() => { localStorage.removeItem('firstLogin'); localStorage.removeItem('nextTimeToShowTips'); });
    await page.reload();
    const welcome = page.getByRole('dialog', { name: 'Welcome to ClearML' });
    await expect(welcome).toBeVisible();
    await expect(welcome.getByText('Browse "Pro Tips" in the Help menu')).toBeVisible();
    await welcome.getByRole('button', { name: 'GET STARTED' }).click();
    await expect(page.getByRole('dialog', { name: 'Getting Started' })).toBeVisible();
    await expect(page.getByText('pip install clearml')).toBeVisible();
    await page.getByRole('button', { name: 'Close dialog' }).click();

    await page.reload();
    await expect(page.getByRole('button', { name: 'Help' })).toBeVisible();
    await expect(page.getByRole('dialog', { name: 'Welcome to ClearML' })).toHaveCount(0);
    // Tips appear about a second after a route change, with the opt-out checkbox of the automatic variant.
    await page.getByRole('link', { name: 'Projects' }).click();
    await expect(page.getByText('1 / ')).toBeVisible({ timeout: 10_000 });
    await expect(page.getByLabel("Don't show again")).toBeVisible();
    await page.getByRole('button', { name: 'Close dialog' }).click();
    expect(await page.evaluate(() => localStorage.getItem('nextTimeToShowTips'))).not.toBeNull();
    await page.getByRole('link', { name: 'Pipelines' }).click();
    await page.waitForTimeout(2000);
    await expect(page.getByText('1 / ')).toHaveCount(0);
  });
});

test.describe('pro tips preference', () => {
  test.use({
    storageState: { cookies: [], origins: [{ origin: new URL(process.env.E2E_BASE_URL ?? 'http://127.0.0.1:5173').origin, localStorage: [{ name: 'firstLogin', value: '1' }] }] },
  });

  test("'Don't show again' stores the Settings preference and stops the popup", async ({ page }) => {
    await signIn(page);
    const before = await reactPrefs(page);
    try {
      await expect(page.getByText('1 / ')).toBeVisible({ timeout: 10_000 });
      await page.getByLabel("Don't show again").check();
      await page.getByRole('button', { name: 'Close dialog' }).click();
      await expect.poll(async () => (await reactPrefs(page)).hideProTips).toBe(true);
      await page.evaluate(() => localStorage.removeItem('nextTimeToShowTips'));
      await page.getByRole('link', { name: 'Projects' }).click();
      await page.waitForTimeout(2000);
      await expect(page.getByText('1 / ')).toHaveCount(0);
    } finally {
      await setReactPrefs(page, before);
    }
  });
});

test('leaving the report editor with unsaved changes asks for confirmation', async ({ page }) => {
  const name = `e2e-shell-report-${Date.now()}`;
  await signIn(page);
  await page.goto('/reports');
  await page.getByRole('button', { name: 'NEW REPORT' }).first().click();
  await page.getByLabel('Report name').fill(name);
  await page.getByRole('button', { name: 'CREATE REPORT' }).click();
  await expect(page).toHaveURL(/\/reports\/[^/]+\/[0-9a-f]+$/);
  const reportId = page.url().split('/').at(-1) ?? '';
  try {
    await page.getByRole('button', { name: 'START EDITING THE REPORT' }).click();
    await page.locator('.ace_editor').evaluate((el) => {
    const env: unknown = Reflect.get(el, 'env');
    const editor: unknown = typeof env === 'object' && env !== null ? Reflect.get(env, 'editor') : undefined;
    const setValue: unknown = typeof editor === 'object' && editor !== null ? Reflect.get(editor, 'setValue') : undefined;
    if (typeof setValue === 'function') Reflect.apply(setValue, editor, ['# unsaved edit', -1]);
  });
    await page.getByRole('link', { name: 'Projects' }).click();
    const dialog = page.getByRole('dialog', { name: 'Attention' });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByText('You have unsaved changes. Do you want to stay on this page or leave without saving?')).toBeVisible();
    await dialog.getByRole('button', { name: 'Stay' }).click();
    await expect(page).toHaveURL(new RegExp(`/reports/.*${reportId}`));
    await page.getByRole('link', { name: 'Projects' }).click();
    await page.getByRole('dialog', { name: 'Attention' }).getByRole('button', { name: 'Leave' }).click();
    await expect(page).toHaveURL(/\/dashboard/);
  } finally {
    await api('reports.delete', { task: reportId, force: true });
  }
});

test('full-screen task menu offers View in Task Table', async ({ page }) => {
  await signIn(page);
  await page.goto(`/projects/${seed().projectId}/tasks/${seed().taskId}/output/execution`);
  await page.locator('[data-id="menuIcon"]').first().click();
  await page.getByRole('menuitem', { name: 'View in Task Table' }).click();
  await expect(page).toHaveURL(new RegExp(`/projects/${seed().projectId}/tasks/${seed().taskId}/execution$`));
  await page.locator('[data-id="menuIcon"]').first().click();
  await expect(page.getByRole('menuitem', { name: 'View Full Screen' })).toBeVisible();
});
