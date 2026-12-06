import { expect, test, type Page } from '@playwright/test';
import { signIn } from './auth';

async function call<T>(page: Page, endpoint: string, body: Record<string, unknown>): Promise<T> {
  return page.evaluate(async ([ep, payload]) => {
    const token = localStorage.getItem('clearml-react-token');
    const res = await fetch(`/api/${ep as string}`, { method: 'POST', headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: `Bearer ${token}` } : {}) }, body: JSON.stringify(payload) });
    return ((await res.json()) as { data: unknown }).data;
  }, [endpoint, body] as const) as Promise<T>;
}

/** Measures, with the page's monotonic clock (wall clock can be slewed on CI hosts), the time from the APPLY click to the debounced color preferences request. */
async function watchColorSave(page: Page): Promise<() => Promise<number>> {
  await page.evaluate(() => {
    const w = window as unknown as { __applyAt?: number; __savedAt?: number; __origFetch?: typeof fetch };
    w.__applyAt = undefined;
    w.__savedAt = undefined;
    document.addEventListener('click', (event) => { if ((event.target as HTMLElement).closest('[data-id="colorPickerApply"]')) w.__applyAt = performance.now(); }, { capture: true, once: true });
    w.__origFetch ??= window.fetch;
    const orig = w.__origFetch;
    window.fetch = (input, init) => {
      if (String(input).endsWith('/users.set_preferences') && String(init?.body ?? '').includes('colorsPreference') && w.__savedAt === undefined) w.__savedAt = performance.now();
      return orig(input, init);
    };
  });
  return async () => {
    await page.waitForFunction(() => (window as unknown as { __savedAt?: number }).__savedAt !== undefined, undefined, { timeout: 5000 });
    return page.evaluate(() => { const w = window as unknown as { __applyAt: number; __savedAt: number }; return w.__savedAt - w.__applyAt; });
  };
}

const plot = (task: string, metric: string, variant: string, plotStr: Record<string, unknown>) => ({ task, type: 'plot', metric, variant, iter: 0, plot_str: JSON.stringify(plotStr) });

async function createPlotTask(page: Page): Promise<string> {
  const { id } = await call<{ id: string }>(page, 'tasks.create', { name: `e2e-graphs-${Date.now()}`, type: 'training' });
  await call(page, 'tasks.started', { task: id });
  // Two plain scatter variants of one metric are merged into one chart, like the official groupIterations.
  await call(page, 'events.add', plot(id, 'merged', 'first', { data: [{ x: [0, 1], y: [1, 2], type: 'scatter', name: 'first' }], layout: { title: 'merged' } }));
  await call(page, 'events.add', plot(id, 'merged', 'second', { data: [{ x: [0, 1], y: [2, 1], type: 'scatter', name: 'second' }], layout: { title: 'merged' } }));
  // A single series without its own title shows the color dot instead of a legend.
  await call(page, 'events.add', plot(id, 'single', 'only', { data: [{ x: [0, 1, 2], y: [3, 1, 2], type: 'scatter', name: 'only' }], layout: {} }));
  await call(page, 'events.add', { task: id, type: 'training_debug_image', metric: 'debug', variant: 'sample', iter: 0, url: 'https://placehold.co/320x180/png' });
  return id;
}

test('task plots: merged variants, title dot, embed code and hidden traces in the viewer', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await signIn(page);
  const id = await createPlotTask(page);
  try {
    await page.goto(`/projects/*/tasks/${id}/output/plots`);
    const groups = page.locator('[data-id="plotGroup"]');
    await expect(groups).toHaveCount(2);
    const merged = groups.filter({ hasText: 'merged' });
    await expect(merged.locator('[data-id="plotChart"]')).toHaveCount(1);
    await expect(merged.locator('.legend .traces')).toHaveCount(2);
    await expect(merged.locator('[data-id="graphTitleColor"]')).toHaveCount(0);

    const single = groups.filter({ hasText: 'single' });
    await expect(single.locator('[data-id="graphTitleColor"]')).toBeVisible();
    await expect(single.locator('[data-id="graphTitleName"]')).toHaveText('only');
    await expect(single.locator('.legend')).toHaveCount(0);

    // Single chart embed: both merged variants, no series parameter (task details have no series names).
    const chart = merged.locator('.js-plotly-plot');
    await chart.hover();
    await merged.locator('.modebar-btn[data-title="Copy embed code"]').click();
    const code = await page.evaluate(() => navigator.clipboard.readText());
    expect(code).toContain(`objects=${id}&metrics=merged&variants=first&variants=second`);
    expect(code).not.toContain('series=');

    // Hide the second trace through the legend; the viewer keeps it hidden.
    await merged.locator('.legend .traces').nth(1).locator('.legendtoggle').click();
    await expect.poll(() => chart.evaluate((el) => (el as unknown as { data: { visible?: unknown }[] }).data.map((trace) => trace.visible))).toEqual([true, 'legendonly']);
    await chart.hover();
    await merged.locator('.modebar-btn[data-title="Maximize Graph"]').click();
    const viewerPlot = page.locator('[data-id="graphViewer"] .js-plotly-plot');
    await expect(viewerPlot).toBeVisible();
    await expect.poll(() => viewerPlot.evaluate((el) => (el as unknown as { data: { visible?: unknown }[] }).data.map((trace) => trace.visible))).toEqual([true, 'legendonly']);
    await page.keyboard.press('Escape');
  } finally {
    await call(page, 'tasks.delete', { task: id, force: true });
  }
});

test('task plots: title dot color is saved after the official 2 second debounce', async ({ page }) => {
  await signIn(page);
  const saved = (await call<{ preferences?: { colorsPreference?: unknown } }>(page, 'users.get_preferences', {})).preferences?.colorsPreference ?? { colorPreferences: {} };
  const id = await createPlotTask(page);
  try {
    await page.goto(`/projects/*/tasks/${id}/output/plots`);
    const dot = page.locator('[data-id="plotGroup"]').filter({ hasText: 'single' }).locator('[data-id="graphTitleColor"]');
    await expect(dot).toBeVisible();
    const before = await dot.evaluate((el) => getComputedStyle(el).backgroundColor);
    await dot.click();
    const presets = page.locator('[data-id="colorPreset"]');
    const colors = await presets.evaluateAll((els) => els.map((el) => getComputedStyle(el).backgroundColor));
    const index = colors.findIndex((color) => color !== before);
    await presets.nth(index).click();
    const saveDelay = await watchColorSave(page);
    await page.locator('[data-id="colorPickerApply"]').click();
    await expect.poll(() => dot.evaluate((el) => getComputedStyle(el).backgroundColor)).toBe(colors[index]);
    expect(await saveDelay()).toBeGreaterThanOrEqual(1900);
    await expect.poll(async () => Object.keys((await call<{ preferences?: { colorsPreference?: { colorPreferences?: Record<string, unknown> } } }>(page, 'users.get_preferences', {})).preferences?.colorsPreference?.colorPreferences ?? {})).toContain('only?');
  } finally {
    await call(page, 'users.set_preferences', { preferences: { colorsPreference: saved }, return_updated: false });
    await call(page, 'tasks.delete', { task: id, force: true });
  }
});

test('debug sample viewer reloads the current sample every 60 seconds', async ({ page }) => {
  await signIn(page);
  const id = await createPlotTask(page);
  try {
    await page.clock.install();
    await page.goto(`/projects/*/tasks/${id}/output/debugImages`);
    await page.locator('[data-id="debugSnippet"]').first().click();
    await expect(page.locator('[data-id="debugSampleViewer"]')).toBeVisible();
    let requests = 0;
    page.on('request', (request) => { if (request.url().endsWith('/events.get_debug_image_sample')) requests += 1; });
    await page.clock.runFor(59_000);
    expect(requests).toBe(0);
    await page.clock.runFor(2_000);
    await expect.poll(() => requests).toBe(1);
    await expect(page.locator('[data-id="debugSampleName"]')).toContainText('debug');
  } finally {
    await call(page, 'tasks.delete', { task: id, force: true });
  }
});
