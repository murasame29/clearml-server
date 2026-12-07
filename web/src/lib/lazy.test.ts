import assert from 'node:assert/strict';
import { mock, test } from 'node:test';
import { loadWithReload } from './lazy.ts';

const memory = () => {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k) };
};
const failing = () => Promise.reject(new Error('404'));

void test('reloads once on first import failure and never resolves', async () => {
  const reload = mock.fn();
  const p = loadWithReload(failing, memory(), reload);
  assert.equal(await Promise.race([p, new Promise((r) => setTimeout(() => r('pending'), 20))]), 'pending');
  assert.equal(reload.mock.callCount(), 1);
});

void test('rethrows when a reload was already attempted', async () => {
  const s = memory();
  s.setItem('clearml-lazy-reload', '1');
  await assert.rejects(loadWithReload(failing, s, () => assert.fail('no reload')), /404/);
});

void test('success clears the flag', async () => {
  const s = memory();
  s.setItem('clearml-lazy-reload', '1');
  assert.equal(await loadWithReload(() => Promise.resolve('ok'), s, () => {}), 'ok');
  assert.equal(s.getItem('clearml-lazy-reload'), null);
});
