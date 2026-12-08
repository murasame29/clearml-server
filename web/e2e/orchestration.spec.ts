import { expect, test, type Page } from '@playwright/test';
import { seed } from './api';

const SIMPLE_USER = process.env.E2E_SIMPLE_USER ?? 'Default User';
const USERNAME = process.env.E2E_USERNAME ?? 'demo';
const PASSWORD = process.env.E2E_PASSWORD ?? 'demo1234';

async function signIn(page: Page): Promise<void> {
  await page.goto('/login');
  if (seed().loginMode === 'simple') {
    await page.getByLabel('Full Name').fill(SIMPLE_USER);
    await page.getByRole('button', { name: 'START' }).click();
  } else {
    await page.getByLabel('Username').fill(USERNAME);
    await page.getByLabel('Password').fill(PASSWORD);
    await page.getByRole('button', { name: 'LOGIN' }).click();
  }
  await expect(page).toHaveURL(/\/dashboard$/);
}


test('model endpoints list, details and monitor', async ({ page }) => {
  await signIn(page);
  await page.goto('/endpoints/active');
  const cell = page.getByRole('cell', { name: seed().endpointName, exact: true });
  await expect(cell).toBeVisible();
  await cell.click();
  await expect(page).toHaveURL(/\/endpoints\/active\/[0-9a-f-]{36}\/general/);
  await expect(page.getByText('MODEL INSTANCES LIST')).toBeVisible();
  await page.getByRole('tab', { name: 'MONITOR' }).click();
  await expect(page.getByText('NUMBER OF REQUESTS')).toBeVisible();
  await page.getByRole('tab', { name: 'LOADING' }).click();
  await expect(page).toHaveURL(/\/endpoints\/loading$/);
});
