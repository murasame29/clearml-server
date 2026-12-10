import { expect, request, test, type Page } from '@playwright/test';
import { parseJson } from '../src/lib/json';
import { API_URL, apiChecked, apiRaw } from './api';

// SAML SSO against the Keycloak realm in test/sso (see test/sso/README.md). Skipped when the server has no SSO provider.
const IDP_PASSWORDS: Record<string, string> = { ada: 'synthetic-pass-ada', grace: 'synthetic-pass-grace' };

type Modes = { sso_providers?: Array<{ name: string; display_name: string; url: string }> };

async function providers(): Promise<Modes['sso_providers']> {
  return (await apiChecked<Modes>('login.supported_modes', {})).sso_providers ?? [];
}

test.beforeAll(async () => {
  test.skip((await providers())?.length === 0, 'SSO is not enabled on this server');
});

async function openSSOLogin(page: Page): Promise<void> {
  const flowResponse = page.waitForResponse((response) => response.url().includes('/sso/saml/kc/login'));
  await page.getByRole('link', { name: 'SIGN IN WITH KEYCLOAK' }).click();
  const setCookie = await (await flowResponse).headerValue('set-cookie');
  const flow = /clearml_sso_flow=([^;]+)/.exec(setCookie ?? '')?.[1];
  expect(flow).toBeTruthy();
  await page.context().addCookies([{
    name: 'clearml_sso_flow', value: flow ?? '', domain: '127.0.0.1', path: '/api/sso/saml/kc/acs', secure: true, sameSite: 'None',
  }]);
}

/** Signs in through Keycloak and returns the SAMLResponse form the browser posted to the ACS. */
async function ssoSignIn(page: Page, user: string): Promise<URLSearchParams> {
  const seen: { form?: URLSearchParams } = {};
  page.on('request', (req) => {
    if (req.method() === 'POST' && req.url().includes('/sso/saml/kc/acs')) seen.form = new URLSearchParams(req.postData() ?? '');
  });
  await page.goto('/login');
  await openSSOLogin(page);
  await page.locator('#username').fill(user);
  await page.locator('#password').fill(IDP_PASSWORDS[user]);
  await page.locator('#kc-login').click();
  await expect(page).toHaveURL(/\/dashboard$/);
  await expect(page.getByText('RECENT PROJECTS')).toBeVisible();
  expect(seen.form?.get('SAMLResponse')).toBeTruthy();
  return seen.form ?? new URLSearchParams();
}

async function currentUser(token: string): Promise<{ id: string; name: string; role?: string }> {
  const data = await apiChecked<{ user: { id: string; name: string; role?: string } }>('users.get_current_user', {}, `Bearer ${token}`);
  return data.user;
}

async function storedToken(page: Page): Promise<string> {
  const token = await page.evaluate(() => localStorage.getItem('clearml-react-token'));
  expect(token).toBeTruthy();
  return token ?? '';
}

/** Posts a SAMLResponse to the ACS like a browser would and returns where the server redirects. */
async function postToACS(form: URLSearchParams): Promise<string> {
  const ctx = await request.newContext();
  try {
    const response = await ctx.post(`${API_URL}/sso/saml/kc/acs`, { form: Object.fromEntries(form), maxRedirects: 0 });
    expect(response.status()).toBe(303);
    return response.headers().location ?? '';
  } finally {
    await ctx.dispose();
  }
}

test('login page lists the SSO provider next to the usual form', async ({ page }) => {
  await page.goto('/login');
  await expect(page.getByRole('link', { name: 'SIGN IN WITH KEYCLOAK' })).toBeVisible();
  await expect(page.getByRole('button', { name: /START|LOGIN/ })).toBeVisible();
});

test('SAML login creates the user just in time and maps the group to a role', async ({ page }) => {
  const before = await apiRaw<{ users: Array<{ name: string }> }>('users.get_all', {}, `Bearer ${await adminToken()}`);
  const existed = before.data.users.some((u) => u.name === 'Grace Hopper');
  await ssoSignIn(page, 'grace');
  const grace = await currentUser(await storedToken(page));
  expect(grace.name).toBe('Grace Hopper');
  expect(existed, 'run against a fresh stack so that the first login creates the user').toBe(false);

  await page.context().clearCookies();
  await page.evaluate(() => localStorage.clear());
  const adaPage = await page.context().newPage();
  await ssoSignIn(adaPage, 'ada');
  const ada = await currentUser(await storedToken(adaPage));
  expect(ada.name).toBe('Ada Lovelace');
  // clearml-admins maps to admin in test/sso/compose.yaml; ml-engineers has no mapping.
  expect(ada.role).toBe('admin');
  expect(grace.role).toBe('user');
});

test('replayed and tampered responses are rejected', async ({ page }) => {
  const form = await ssoSignIn(page, 'ada');
  expect(await postToACS(form)).toContain('sso_error=invalid_response');

  const xml = Buffer.from(form.get('SAMLResponse') ?? '', 'base64').toString('utf8');
  const forged = xml.replaceAll('ada@example.com', 'root@example.com');
  expect(forged).not.toBe(xml);
  const tampered = new URLSearchParams(form);
  tampered.set('SAMLResponse', Buffer.from(forged, 'utf8').toString('base64'));
  expect(await postToACS(tampered)).toContain('sso_error=invalid_response');

  // A signed-in user is redirected away from /login, so show the message the way a fresh browser sees it.
  await page.context().clearCookies();
  await page.evaluate(() => localStorage.clear());
  await page.goto('/login?sso_error=replay');
  await expect(page.getByRole('alert')).toContainText('already used');
});

test('logout ends the ClearML session and the Keycloak session', async ({ page }) => {
  await ssoSignIn(page, 'ada');
  const token = await storedToken(page);
  await page.getByRole('button', { name: 'User menu' }).click();
  const logoutRequest = page.waitForRequest((request) => request.method() === 'POST' && request.url().includes('/sso/saml/kc/logout'));
  await page.getByRole('menuitem', { name: 'Logout' }).click();
  expect(new URLSearchParams((await logoutRequest).postData() ?? '').get('token')).toBe(token);
  await expect(page).toHaveURL(/\/login$/);
  const after = await apiRaw('users.get_current_user', {}, `Bearer ${token}`);
  expect(after.httpStatus).toBe(401);
  await page.getByRole('link', { name: 'SIGN IN WITH KEYCLOAK' }).click();
  await expect(page.locator('#username'), 'single logout must end the identity provider session').toBeVisible();
});

const SCIM_TOKEN = process.env.E2E_SCIM_TOKEN ?? 'synthetic-scim-token-0001';

type ScimUser = { id: string; userName: string; active: boolean };

/** Calls the SCIM API of the server under test the way an IdP does. */
async function scim<T>(method: string, path: string, body?: unknown): Promise<{ status: number; body: T }> {
  const response = await fetch(`${API_URL}/scim/v2${path}`, {
    method,
    headers: { Authorization: `Bearer ${SCIM_TOKEN}`, 'Content-Type': 'application/scim+json', Accept: 'application/scim+json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await response.text();
  return { status: response.status, body: parseJson<T>(text || '{}') };
}

const PATCH_OP = 'urn:ietf:params:scim:api:messages:2.0:PatchOp';

test('SCIM deactivation blocks SAML login, existing tokens and API keys', async ({ page }) => {
  await ssoSignIn(page, 'grace');
  const token = await storedToken(page);
  const created = await apiChecked<{ credentials: { access_key: string; secret_key: string } }>('auth.create_credentials', {}, `Bearer ${token}`);
  const { access_key: key, secret_key: secret } = created.credentials;
  const basic = `Basic ${Buffer.from(`${key}:${secret}`).toString('base64')}`;
  expect((await apiRaw('auth.login', {}, basic)).httpStatus).toBe(200);

  // Okta and Entra look the user up by userName before they change it.
  const found = await scim<{ totalResults: number; Resources: ScimUser[] }>('GET', `/Users?filter=${encodeURIComponent('userName eq "grace@example.com"')}`);
  expect(found.status).toBe(200);
  expect(found.body.totalResults).toBe(1);
  const id = found.body.Resources[0].id;

  // Okta deactivates with a path-less replace.
  const off = await scim<ScimUser>('PATCH', `/Users/${id}`, { schemas: [PATCH_OP], Operations: [{ op: 'replace', value: { active: false } }] });
  expect(off.status).toBe(200);
  expect(off.body.active).toBe(false);
  expect((await apiRaw('users.get_current_user', {}, `Bearer ${token}`)).httpStatus).toBe(401);
  expect((await apiRaw('auth.login', {}, basic)).httpStatus).toBe(401);

  await page.context().clearCookies();
  await page.evaluate(() => localStorage.clear());
  await page.goto('/login');
  await openSSOLogin(page);
  await page.locator('#username').fill('grace');
  await page.locator('#password').fill(IDP_PASSWORDS.grace);
  await page.locator('#kc-login').click();
  await expect(page).toHaveURL(/sso_error=user_disabled/);
  await expect(page.getByRole('alert')).toContainText('deactivated');

  // Entra reactivates with a string boolean; the API key works again, the old token stays revoked.
  const on = await scim<ScimUser>('PATCH', `/Users/${id}`, { schemas: [PATCH_OP], Operations: [{ op: 'Replace', path: 'active', value: 'True' }] });
  expect(on.status).toBe(200);
  expect(on.body.active).toBe(true);
  expect((await apiRaw('auth.login', {}, basic)).httpStatus).toBe(200);
  expect((await apiRaw('users.get_current_user', {}, `Bearer ${token}`)).httpStatus).toBe(401);
});

const adminCache: { token?: string } = {};

/** Token of the built-in tests user, which can list every user. */
async function adminToken(): Promise<string> {
  if (!adminCache.token) {
    const key = process.env.E2E_ACCESS_KEY ?? 'EGRTCO8JMSIGI6S39GTP43NFWXDQOW';
    const secret = process.env.E2E_SECRET_KEY ?? 'LPEJbGJ6bK4tujQcmrD3i1dbMBDdwUwelVa-LG0K0FFmY9bzH_H0Sw';
    const login = await apiChecked<{ token: string }>('auth.login', {}, `Basic ${Buffer.from(`${key}:${secret}`).toString('base64')}`);
    adminCache.token = login.token;
  }
  return adminCache.token;
}
