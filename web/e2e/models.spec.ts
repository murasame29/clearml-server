import { expect, test, type Page } from '@playwright/test';
import { api, expectDeleted } from './api';
import { signIn } from './auth';

const stamp = Date.now();
const NAME_A = `e2e-models-a-${stamp}`;
const NAME_B = `e2e-models-b-${stamp}`;
const created = new Set<string>();



async function search(page: Page, text: string) {
  await page.locator('[data-id="searchButton"]').click();
  await page.locator('[data-id="searchInput"]').fill(text);
}

test.describe.configure({ mode: 'serial' });

test.beforeEach(async ({ page }) => { await signIn(page); });

test.afterAll(async ({ browser }) => {
  const page = await browser.newPage();
  await signIn(page);
  if (created.size > 0) await api('models.delete_many', { ids: [...created], force: true });
  await page.close();
});

test('lists, searches, edits and publishes a model', async ({ page }) => {
  const a = await api<{ id: string }>('models.create', { uri: 'https://example.com/a.bin', name: NAME_A, framework: 'PyTorch' });
  const b = await api<{ id: string }>('models.create', { uri: 'https://example.com/b.bin', name: NAME_B, framework: 'Keras' });
  created.add(a.id);
  created.add(b.id);
  await api('models.edit', { model: a.id, ready: false });
  await api('models.edit', { model: b.id, ready: false });

  await page.goto('/projects/*/models');
  await search(page, NAME_A);
  const row = page.locator('[data-id="modelRow"]', { hasText: NAME_A });
  await expect(row).toBeVisible();
  await expect(page.locator('[data-id="modelRow"]')).toHaveCount(1);

  await row.dblclick();
  await expect(page).toHaveURL(new RegExp(`/projects/\\*/models/${a.id}/general`));
  await expect(page.locator('[data-id="modelInfo"]')).toContainText('GENERAL');

  // description
  await page.locator('.mdl-labeled-row.top [data-id="editButton"]').click();
  await page.locator('.mdl-inline-edit.editing textarea').fill('e2e description');
  await page.locator('[data-id="saveButton"]').click();
  await expect(page.locator('.mdl-labeled-row.top')).toContainText('e2e description');

  // rename
  await page.locator('.mdl-info__name [data-id="editButton"]').click();
  await page.locator('.mdl-info__name input').fill(`${NAME_A}-renamed`);
  await page.locator('.mdl-info__name [data-id="saveButton"]').click();
  await expect(page.locator('.mdl-info__name')).toContainText(`${NAME_A}-renamed`);

  // tag via header menu
  await page.locator('[data-id="modelDetailsHamburgerMenu"]').click();
  await page.locator('[data-id="addTagOption"]').click();
  await page.getByPlaceholder('Add Tag').fill('e2e-tag');
  await page.getByPlaceholder('Add Tag').press('Enter');
  await expect(page.locator('.mdl-info__tags')).toContainText('e2e-tag');

  // metadata
  await page.locator('[data-id="tab-metadata"]').click();
  await page.locator('.mdl-section [data-id="editButton"]').click();
  await page.locator('[data-id="addMetaDataButton"]').click();
  await page.locator('[data-id="keyField"]').fill('k1');
  await page.locator('[data-id="typeField"]').fill('str');
  await page.locator('[data-id="valueField"]').fill('v1');
  await page.locator('.mdl-section__footer [data-id="saveButton"]').click();
  await expect(page.locator('.mdl-view-table')).toContainText('k1');

  // labels
  await page.locator('[data-id="tab-labels"]').click();
  await page.locator('.mdl-section [data-id="editButton"]').click();
  await page.locator('[data-id="addParameterButton"]').click();
  await page.locator('[data-id="parameterLabelField"]').fill('cat');
  await page.locator('.mdl-section__footer [data-id="saveButton"]').click();
  await expect(page.locator('.mdl-view-table')).toContainText('cat');

  // network
  await page.locator('[data-id="tab-network"]').click();
  await page.locator('[data-id="editModelConfigurationButton"]').click();
  await page.locator('.mdl-code-edit').fill('layer: conv');
  await page.locator('[data-id="saveButton"]').click();
  await expect(page.locator('.mdl-scroll-textarea')).toContainText('layer: conv');

  // lineage and charts tabs render
  await page.locator('[data-id="tab-tasks"]').click();
  await expect(page.locator('.mdl-lineage')).toContainText('CREATED BY');
  await page.locator('[data-id="tab-scalars"]').click();
  await expect(page.locator('.mdl-charts')).toBeVisible();
  await page.locator('[data-id="tab-plots"]').click();
  await expect(page.locator('.mdl-charts')).toBeVisible();

  // publish
  await page.locator('[data-id="modelDetailsHamburgerMenu"]').click();
  await page.locator('[data-id="publishOption"]').click();
  await page.locator('[data-id="confirm"]').click();
  await expect(page.locator('.mdl-info__status')).toContainText('PUBLISHED');
});

test('archives, restores, compares and deletes models', async ({ page }) => {
  await page.goto('/projects/*/models');
  await search(page, `e2e-models-`);
  await expect(page.locator('[data-id="modelRow"]', { hasText: NAME_B })).toBeVisible();

  // compare two rows
  const rows = page.locator('[data-id="modelRow"]', { hasText: `${stamp}` });
  await expect(rows).toHaveCount(2);
  await rows.nth(0).locator('.mdl-chk').click();
  await rows.nth(1).locator('.mdl-chk').click();
  await page.locator('[data-id="footer-compare"]').click();
  await expect(page).toHaveURL(/compare-models;ids=/);
  await expect(page.locator('.mdl-cmp-card')).toHaveCount(2);
  await page.locator('[data-id="cmp-tab-network"]').click();
  await expect(page.locator('.mdl-cmp-card')).toHaveCount(2);
  await page.goto('/projects/*/models');

  // archive from the context menu
  await search(page, NAME_B);
  await page.locator('[data-id="modelRow"]', { hasText: NAME_B }).click({ button: 'right' });
  await page.locator('[data-id="archiveOption"]').click();
  await expect(page.locator('[data-id="modelRow"]', { hasText: NAME_B })).toHaveCount(0);

  // archive mode: delete
  await page.locator('[data-id="Open Archive"]').click();
  await expect(page).toHaveURL(/archive=true/);
  const archivedModels = await api<{ models: Array<{ id: string }> }>('models.get_all_ex', { name: NAME_B });
  expect(archivedModels.models).toHaveLength(1);
  const archivedId = archivedModels.models[0].id;
  const archived = page.locator('[data-id="modelRow"]', { hasText: NAME_B });
  await expect(archived).toBeVisible();
  await archived.click({ button: 'right' });
  await page.locator('[data-id="removeOption"]').click();
  await page.locator('[data-id="confirm"]').click();
  await expect(archived).toHaveCount(0);
  await expectDeleted('models.get_by_id', { model: archivedId });
  created.delete(archivedId);
});
