import { readFile } from 'node:fs/promises';
import path from 'node:path';
import { apiChecked, apiRaw, basicAuthFor, NOT_FOUND_SUBCODES } from './api';
import type { Seed } from './global-setup';
import { parseJson } from '../src/lib/json';

type Removal = { remove: string; removeBody: Record<string, unknown>; get?: string; getBody?: Record<string, unknown> };

/** Deletes the seeded entities and checks through the API that they are gone. */
export default async function globalTeardown(): Promise<void> {
  const seed = await readSeed();
  if (!seed) return;
  const login = await apiChecked<{ token: string }>('auth.login', {}, basicAuthFor(seed.loginMode));
  const authorization = `Bearer ${login.token}`;
  const containerId = `e2e-container-${seed.endpointName.split('-').at(-1)}`;
  const removals: Removal[] = [
    { remove: 'serving.unregister_container', removeBody: { container_id: containerId } },
    { remove: 'reports.delete', removeBody: { task: seed.reportId, force: true }, get: 'tasks.get_by_id', getBody: { task: seed.reportId } },
    { remove: 'models.delete', removeBody: { model: seed.modelId }, get: 'models.get_by_id', getBody: { model: seed.modelId } },
    { remove: 'queues.delete', removeBody: { queue: seed.queueId, force: true }, get: 'queues.get_by_id', getBody: { queue: seed.queueId } },
    { remove: 'tasks.delete', removeBody: { task: seed.taskId, force: true }, get: 'tasks.get_by_id', getBody: { task: seed.taskId } },
    { remove: 'tasks.delete', removeBody: { task: seed.pipelineId, force: true }, get: 'tasks.get_by_id', getBody: { task: seed.pipelineId } },
    { remove: 'projects.delete', removeBody: { project: seed.projectId, force: true }, get: 'projects.get_by_id', getBody: { project: seed.projectId } },
  ];
  // Removals run in order: the project goes last, after the entities inside it.
  const failures = await removals.reduce<Promise<string[]>>(async (previous, item) => [...(await previous), ...(await removeAndCheck(item, authorization))], Promise.resolve([]));
  if (failures.length > 0) throw new Error(`E2E cleanup failed:\n${failures.join('\n')}`);
}

async function removeAndCheck(item: Removal, authorization: string): Promise<string[]> {
  const result = await apiRaw(item.remove, item.removeBody, authorization);
  if (result.httpStatus !== 200 || result.resultCode !== 200) return [`${item.remove}: HTTP ${result.httpStatus}, result_code ${result.resultCode}: ${result.message}`];
  if (!item.get || !item.getBody) return [];
  const check = await apiRaw(item.get, item.getBody, authorization);
  return check.resultCode === 400 && NOT_FOUND_SUBCODES.includes(check.subcode) ? [] : [`${item.get} still finds the entity after ${item.remove} (result_code ${check.resultCode}, subcode ${check.subcode})`];
}

async function readSeed(): Promise<Seed | undefined> {
  try {
    return parseJson<Seed>(await readFile(path.join(process.cwd(), 'test-results', 'seed.json'), 'utf8'));
  } catch {
    return undefined;
  }
}
