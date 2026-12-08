/* global window, document, requestAnimationFrame -- used inside page.evaluate / addInitScript callbacks */
// Measures page load metrics in Chromium for the main screens (see docs/performance/baseline.md).
// Env: PERF_WEB_URL (required), PERF_MANIFEST (perfctl seed manifest), PERF_OUT, PERF_REPS (default 3), PERF_LABEL,
// PERF_NET="downKbps,upKbps,latencyMs" to throttle the network (unset: no throttling), PERF_ONLY="0,1" to pick pages by index,
// PERF_CPU=4 to slow the CPU down by that factor.
import { readFileSync, writeFileSync } from 'node:fs';
import { chromium } from '@playwright/test';

const base = process.env.PERF_WEB_URL;
const manifest = JSON.parse(readFileSync(process.env.PERF_MANIFEST ?? 'manifest.json', 'utf8'));
const reps = Number(process.env.PERF_REPS ?? 3);
const cpu = Number(process.env.PERF_CPU ?? 1);
const net = process.env.PERF_NET ? process.env.PERF_NET.split(',').map(Number) : null;
const label = process.env.PERF_LABEL ?? 'web';
if (!base) throw new Error('PERF_WEB_URL is required');

const compareIds = manifest.scalar_tasks.slice(0, 3);
const pages = [
  { name: 'ダッシュボード', path: '/dashboard' },
  { name: 'タスク一覧 (10,000 件)', path: '/projects/*/tasks', scroll: true },
  { name: 'タスク詳細 scalars (10 系列 x 4,000 iter)', path: `/projects/*/tasks/${manifest.scalar_tasks[0]}/output/scalars` },
  { name: '比較 scalars (3 タスク)', path: `/projects/*/compare-tasks;ids=${compareIds.join(',')}/scalars/graph` },
];

const init = () => {
  const p = { lcp: 0, fcp: 0, longtasks: [], frames: [] };
  window.__perf = p;
  new PerformanceObserver((l) => l.getEntries().forEach((e) => { p.lcp = e.startTime; })).observe({ type: 'largest-contentful-paint', buffered: true });
  new PerformanceObserver((l) => l.getEntries().forEach((e) => p.longtasks.push([e.startTime, e.duration]))).observe({ type: 'longtask', buffered: true });
  new PerformanceObserver((l) => l.getEntries().forEach((e) => { if (e.name === 'first-contentful-paint') p.fcp = e.startTime; })).observe({ type: 'paint', buffered: true });
  let last = performance.now();
  const tick = (t) => { p.frames.push(t - last); last = t; requestAnimationFrame(tick); };
  requestAnimationFrame(tick);
};

async function signIn(browser) {
  const context = await browser.newContext();
  const page = await context.newPage();
  await page.goto(`${base}/login`);
  await page.locator('input').first().fill('perf');
  await page.getByText('START', { exact: true }).click();
  await page.waitForURL(/dashboard/, { timeout: 30000 });
  const state = await context.storageState();
  await context.close();
  return state;
}

async function measure(browser, state, spec) {
  const context = await browser.newContext({ storageState: state, viewport: { width: 1440, height: 1000 } });
  await context.addInitScript(init);
  const page = await context.newPage();
  const cdp = await context.newCDPSession(page);
  await cdp.send('Network.enable');
  if (cpu > 1) await cdp.send('Emulation.setCPUThrottlingRate', { rate: cpu });
  if (net) await cdp.send('Network.emulateNetworkConditions', { offline: false, downloadThroughput: (net[0] * 1024) / 8, uploadThroughput: (net[1] * 1024) / 8, latency: net[2] });
  await cdp.send('Performance.enable');
  let bytes = 0;
  let jsBytes = 0;
  let fontBytes = 0;
  let fontCount = 0;
  const types = new Map();
  cdp.on('Network.responseReceived', (e) => types.set(e.requestId, e.type));
  cdp.on('Network.loadingFinished', (e) => {
    bytes += e.encodedDataLength;
    if (types.get(e.requestId) === 'Script') jsBytes += e.encodedDataLength;
    if (types.get(e.requestId) === 'Font') { fontBytes += e.encodedDataLength; fontCount++; }
  });
  const started = Date.now();
  await page.goto(`${base}${spec.path}`, { waitUntil: 'load' });
  await page.waitForLoadState('networkidle', { timeout: 120000 }).catch(() => {});
  const networkIdleMs = Date.now() - started;
  await page.waitForTimeout(2000);
  const read = () => page.evaluate(() => {
    const nav = performance.getEntriesByType('navigation')[0];
    const p = window.__perf;
    const lt = p.longtasks;
    return {
      domContentLoadedMs: nav.domContentLoadedEventEnd, loadMs: nav.loadEventEnd, fcpMs: p.fcp, lcpMs: p.lcp,
      longTasks: lt.length, tbtMs: lt.reduce((s, [, d]) => s + Math.max(0, d - 50), 0),
      lastLongTaskEndMs: lt.length ? Math.max(...lt.map(([s, d]) => s + d)) : 0,
      domNodes: document.getElementsByTagName('*').length,
      fontsEndMs: Math.max(0, ...performance.getEntriesByType('resource').filter((r) => /\.(?:woff2?|ttf)(?:\?|$)/.test(r.name)).map((r) => r.responseEnd)),
    };
  });
  const result = { ...(await read()), networkIdleMs, transferKiB: bytes / 1024, scriptKiB: jsBytes / 1024, fontKiB: fontBytes / 1024, fontCount };
  if (spec.scroll) {
    await page.evaluate(() => { window.__perf.frames.length = 0; });
    await page.mouse.move(720, 500);
    for (let i = 0; i < 30; i++) { await page.mouse.wheel(0, 1500); await page.waitForTimeout(80); }
    await page.waitForTimeout(500);
    const frames = await page.evaluate(() => window.__perf.frames);
    result.scrollMaxFrameMs = Math.max(...frames);
    result.scrollSlowFrames = frames.filter((f) => f > 50).length;
    result.scrollRows = await page.locator('tbody tr').count();
  }
  if (process.env.PERF_SHOT_DIR) await page.screenshot({ path: `${process.env.PERF_SHOT_DIR}/${label}-${pages.indexOf(spec)}.png` });
  await cdp.send('HeapProfiler.collectGarbage');
  const metrics = await cdp.send('Performance.getMetrics');
  result.jsHeapMiB = metrics.metrics.find((m) => m.name === 'JSHeapUsedSize').value / (1 << 20);
  await context.close();
  return result;
}

const median = (xs) => [...xs].sort((a, b) => a - b)[Math.floor(xs.length / 2)];

const browser = await chromium.launch({ args: ['--enable-precise-memory-info'] });
const state = await signIn(browser);
const out = [];
const only = process.env.PERF_ONLY ? new Set(process.env.PERF_ONLY.split(',').map(Number)) : null;
for (const spec of pages.filter((_, i) => !only || only.has(i))) {
  const runs = [];
  for (let i = 0; i < reps; i++) runs.push(await measure(browser, state, spec));
  const merged = Object.fromEntries(Object.keys(runs[0]).map((k) => [k, Number(median(runs.map((r) => r[k] ?? 0)).toFixed(1))]));
  console.log(label, spec.name, JSON.stringify(merged));
  out.push({ label, page: spec.name, reps, ...merged });
}
await browser.close();
if (process.env.PERF_OUT) writeFileSync(process.env.PERF_OUT, JSON.stringify(out, null, 2));
