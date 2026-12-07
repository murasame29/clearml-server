import type { Page, Route } from '@playwright/test';
import { parseJson } from '../src/lib/json';

export type Body = Record<string, unknown>;
type Failure = { status: number; message: string };
type Handler = (body: Body) => Body | Failure;

function isFailure(value: Body | Failure): value is Failure {
  return typeof value.status === 'number' && typeof value.message === 'string';
}

/** Fixture-backed /api: handlers by endpoint name, 200 with empty data otherwise. */
export class MockApi {
  calls: { endpoint: string; body: Body }[] = [];
  private readonly handlers = new Map<string, Handler>();

  on(endpoint: string, handler: Handler | Body): this {
    this.handlers.set(endpoint, typeof handler === 'function' ? handler : () => handler);
    return this;
  }

  /** Makes the endpoint unknown to the server, as when RBAC is off. */
  unregister(endpoint: string): this {
    return this.on(endpoint, () => ({ status: 404, message: 'Not found' }));
  }

  callsTo(endpoint: string) {
    return this.calls.filter((call) => call.endpoint === endpoint);
  }

  async install(page: Page): Promise<void> {
    await page.addInitScript(() => {
      if (!localStorage.getItem('clearml-react-token')) localStorage.setItem('clearml-react-token', 'mock-token');
      localStorage.setItem('firstLogin', '1');
      localStorage.setItem('nextTimeToShowTips', new Date(Date.now() + 864e5).toISOString());
    });
    await page.route('**/api/**', (route) => this.answer(route));
  }

  private async answer(route: Route): Promise<void> {
    const endpoint = new URL(route.request().url()).pathname.replace(/^.*\/api\//, '');
    const raw = route.request().postData();
    const body = raw ? parseJson<Body>(raw) : {};
    this.calls = [...this.calls, { endpoint, body }];
    const handler = this.handlers.get(endpoint);
    const result = handler ? handler(body) : {};
    if (isFailure(result)) {
      const failure = result;
      await route.fulfill({
        status: failure.status,
        contentType: 'application/json',
        body: JSON.stringify({ meta: { result_code: failure.status, result_msg: failure.message }, data: {} }),
      });
      return;
    }
    await route.fulfill({ contentType: 'application/json', body: JSON.stringify({ meta: { result_code: 200 }, data: result ?? {} }) });
  }
}

export const ADMIN = { id: 'u1', name: 'Alice Admin', role: 'admin', company: { id: 'c1', name: 'Acme' } };
export const MEMBER = { id: 'u2', name: 'Bob Member', role: 'user', company: { id: 'c1', name: 'Acme' } };

/** Baseline endpoints every page needs. */
export function baseApi(user = ADMIN): MockApi {
  return new MockApi()
    .on('users.get_current_user', { user })
    .on('login.supported_modes', { basic: { enabled: true }, authenticated: true })
    .on('users.get_preferences', { preferences: { version: 1 } })
    .on('server.info', { version: '2.4.0', build: '1', api_version: '2.31' })
    .on('projects.get_all_ex', { projects: [] });
}

/** Reads a string-array field of a request body. */
export function stringList(value: unknown): string[] {
  return Array.isArray(value) ? value.filter((item): item is string => typeof item === 'string') : [];
}
