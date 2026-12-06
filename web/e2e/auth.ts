import { readFileSync } from 'node:fs';
import path from 'node:path';
import { expect, type Page } from '@playwright/test';
import { parseJson } from '../src/lib/json';

// Shared sign-in for both server login modes (simple Full Name, fixed users).
const USERNAME = process.env.E2E_USERNAME ?? 'demo';
const PASSWORD = process.env.E2E_PASSWORD ?? 'demo1234';
const SIMPLE_USER = process.env.E2E_SIMPLE_USER ?? 'Default User';

function loginMode(): string {
  const seed = parseJson<{ loginMode: string }>(readFileSync(path.join(process.cwd(), 'test-results', 'seed.json'), 'utf8'));
  return seed.loginMode;
}

/** Signs in through the login page in simple or fixed-user mode. */
export async function signIn(page: Page): Promise<void> {
  await page.goto('/login');
  if (loginMode() === 'simple') {
    await page.getByLabel('Full Name').fill(SIMPLE_USER);
    await page.getByRole('button', { name: 'START' }).click();
  } else {
    await page.getByLabel('Username').fill(USERNAME);
    await page.getByLabel('Password').fill(PASSWORD);
    await page.getByRole('button', { name: 'LOGIN' }).click();
  }
  await expect(page).toHaveURL(/\/dashboard$/);
}
