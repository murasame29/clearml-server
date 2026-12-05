import { readFile } from 'node:fs/promises';
import path from 'node:path';
import type { Seed } from './global-setup';

const API_URL = process.env.E2E_API_URL ?? 'http://127.0.0.1:28008';
const ACCESS_KEY = process.env.E2E_ACCESS_KEY ?? 'EGRTCO8JMSIGI6S39GTP43NFWXDQOW';
const SECRET_KEY = process.env.E2E_SECRET_KEY ?? 'LPEJbGJ6bK4tujQcmrD3i1dbMBDdwUwelVa-LG0K0FFmY9bzH_H0Sw';
const USERNAME = process.env.E2E_USERNAME ?? 'demo';
const PASSWORD = process.env.E2E_PASSWORD ?? 'demo1234';

function basicFor(seed: Seed): string {
  const [key, secret] = seed.loginMode === 'password' ? [USERNAME, PASSWORD] : [ACCESS_KEY, SECRET_KEY];
  return `Basic ${Buffer.from(`${key}:${secret}`).toString('base64')}`;
}

async function call(endpoint: string, body: Record<string, unknown>, token?: string): Promise<void> {
  const auth = token
    ? `Bearer ${token}`
    : `Basic ${Buffer.from(`${ACCESS_KEY}:${SECRET_KEY}`).toString('base64')}`;
  const response = await fetch(`${API_URL}/${endpoint}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', Authorization: auth },
    body: JSON.stringify(body),
  });
  if (!response.ok) throw new Error(`${endpoint}: ${response.statusText}`);
}

export default async function globalTeardown(): Promise<void> {
  let seed: Seed;
  try {
    seed = JSON.parse(await readFile(path.join(process.cwd(), 'test-results', 'seed.json'), 'utf8')) as Seed;
  } catch {
    return;
  }
  const login = await fetch(`${API_URL}/auth.login`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: basicFor(seed),
    },
    body: '{}',
  }).then((response) => response.json());
  const token = login.data.token as string;
  await call('serving.unregister_container', { container_id: `e2e-container-${seed.endpointName.split('-').at(-1)}` }, token).catch(() => undefined);
  await call('reports.delete', { task: seed.reportId, force: true }, token).catch(() => undefined);
  await call('models.delete', { model: seed.modelId }, token).catch(() => undefined);
  await call('queues.delete', { queue: seed.queueId }, token).catch(() => undefined);
  await call('tasks.delete', { task: seed.taskId, force: true }, token).catch(() => undefined);
  await call('tasks.delete', { task: seed.pipelineId, force: true }, token).catch(() => undefined);
  await call('projects.delete', { project: seed.projectId, force: true }, token).catch(() => undefined);
}
