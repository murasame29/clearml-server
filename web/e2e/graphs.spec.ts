import { expect, test, type Page } from '@playwright/test';
import { api, apiAs } from './api';
import { signIn } from './auth';


/** Measures, with the page's monotonic clock (wall clock can be slewed on CI hosts), the time from the APPLY click to the debounced color preferences request. */
async function watchColorSave(page: Page): Promise<() => Promise<number>> {
  await page.evaluate(() => {
    window.__applyAt = undefined;
    window.__savedAt = undefined;
    document.addEventListener('click', (event) => { if (event.target instanceof Element && event.target.closest('[data-id="colorPickerApply"]')) window.__applyAt = performance.now(); }, { capture: true, once: true });
    const original = window.__origFetch ?? window.fetch.bind(window);
    window.__origFetch = original;
    window.fetch = (input, init) => {
      const target = input instanceof Request ? input.url : input.toString();
      const body = typeof init?.body === 'string' ? init.body : '';
      if (target.endsWith('/users.set_preferences') && body.includes('colorsPreference') && window.__savedAt === undefined) window.__savedAt = performance.now();
      return original(input, init);
    };
  });
  return async () => {
    await page.waitForFunction(() => window.__savedAt !== undefined, undefined, { timeout: 5000 });
    return page.evaluate(() => (window.__savedAt ?? 0) - (window.__applyAt ?? 0));
  };
}

const plot = (task: string, metric: string, variant: string, plotStr: Record<string, unknown>) => ({ task, type: 'plot', metric, variant, iter: 0, plot_str: JSON.stringify(plotStr) });

async function createPlotTask(): Promise<string> {
  const { id } = await api<{ id: string }>('tasks.create', { name: `e2e-graphs-${Date.now()}`, type: 'training' });
  await api('tasks.started', { task: id });
  // Two plain scatter variants of one metric are merged into one chart, like the official groupIterations.
  await api('events.add', plot(id, 'merged', 'first', { data: [{ x: [0, 1], y: [1, 2], type: 'scatter', name: 'first' }], layout: { title: 'merged' } }));
  await api('events.add', plot(id, 'merged', 'second', { data: [{ x: [0, 1], y: [2, 1], type: 'scatter', name: 'second' }], layout: { title: 'merged' } }));
  // A single series without its own title shows the color dot instead of a legend.
  await api('events.add', plot(id, 'single', 'only', { data: [{ x: [0, 1, 2], y: [3, 1, 2], type: 'scatter', name: 'only' }], layout: {} }));
  await api('events.add', { task: id, type: 'training_debug_image', metric: 'debug', variant: 'sample', iter: 0, url: 'https://placehold.co/320x180/png' });
  return id;
}

test('task plots: merged variants, title dot, embed code and hidden traces in the viewer', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await signIn(page);
  const id = await createPlotTask();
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
    await expect.poll(() => chart.evaluate((el): unknown[] => { const data: unknown = Reflect.get(el, 'data'); const traces: unknown[] = Array.isArray(data) ? data : []; return traces.map((trace): unknown => { const visible: unknown = typeof trace === 'object' && trace !== null ? Reflect.get(trace, 'visible') : undefined; return visible; }); })).toEqual([true, 'legendonly']);
    await chart.hover();
    await merged.locator('.modebar-btn[data-title="Maximize Graph"]').click();
    const viewerPlot = page.locator('[data-id="graphViewer"] .js-plotly-plot');
    await expect(viewerPlot).toBeVisible();
    await expect.poll(() => viewerPlot.evaluate((el): unknown[] => { const data: unknown = Reflect.get(el, 'data'); const traces: unknown[] = Array.isArray(data) ? data : []; return traces.map((trace): unknown => { const visible: unknown = typeof trace === 'object' && trace !== null ? Reflect.get(trace, 'visible') : undefined; return visible; }); })).toEqual([true, 'legendonly']);
    await page.keyboard.press('Escape');
  } finally {
    await api('tasks.delete', { task: id, force: true });
  }
});

test('task plots: title dot color is saved after the official 2 second debounce', async ({ page }) => {
  await signIn(page);
  const saved = (await apiAs<{ preferences?: { colorsPreference?: unknown } }>(page, 'users.get_preferences', {})).preferences?.colorsPreference ?? { colorPreferences: {} };
  const id = await createPlotTask();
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
    await expect.poll(async () => Object.keys((await apiAs<{ preferences?: { colorsPreference?: { colorPreferences?: Record<string, unknown> } } }>(page, 'users.get_preferences', {})).preferences?.colorsPreference?.colorPreferences ?? {})).toContain('only?');
  } finally {
    await apiAs(page, 'users.set_preferences', { preferences: { colorsPreference: saved }, return_updated: false });
    await api('tasks.delete', { task: id, force: true });
  }
});

test('debug sample viewer reloads the current sample every 60 seconds', async ({ page }) => {
  await signIn(page);
  const id = await createPlotTask();
  try {
    await page.clock.install();
    await page.goto(`/projects/*/tasks/${id}/output/debugImages`);
    await page.locator('[data-id="debugSnippet"]').first().click();
    await expect(page.locator('[data-id="debugSampleViewer"]')).toBeVisible();
    const requests = { count: 0 };
    page.on('request', (request) => { if (request.url().endsWith('/events.get_debug_image_sample')) requests.count += 1; });
    await page.clock.runFor(59_000);
    expect(requests.count).toBe(0);
    await page.clock.runFor(2_000);
    await expect.poll(() => requests.count).toBe(1);
    await expect(page.locator('[data-id="debugSampleName"]')).toContainText('debug');
  } finally {
    await api('tasks.delete', { task: id, force: true });
  }
});
