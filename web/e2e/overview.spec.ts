import { test, expect, type Page } from '@playwright/test';
import AxeBuilder from '@axe-core/playwright';

const PASSWORD = process.env.GBACKUP_E2E_PASSWORD ?? 'e2e-password-123456';
const USERNAME = process.env.GBACKUP_E2E_USER ?? 'admin';

async function login(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Username').fill(USERNAME);
  await page.getByLabel('Password').fill(PASSWORD);
  await page.getByRole('button', { name: /sign in/i }).click();
  await expect(page).toHaveURL(/\/$/);
}

test.beforeAll(async ({ request }) => {
  // Seed one client/server so tables and filters have data on a fresh DB.
  const loginRes = await request.post('/api/v1/auth/login', {
    data: { username: USERNAME, password: PASSWORD },
  });
  if (!loginRes.ok()) return;
  const clients = await (await request.get('/api/v1/clients')).json();
  if ((clients.clients ?? []).length > 0) return;
  const c = await request.post('/api/v1/clients', { data: { name: 'Acme', notes: 'Playwright seed' } });
  if (!c.ok()) return;
  const client = (await c.json()).client;
  await request.post('/api/v1/groups', { data: { client_id: client.id, name: 'Default' } });
  await request.post('/api/v1/servers', { data: { client_id: client.id, name: 'web-01', hostname: 'web-01.example.test' } });
});

for (const theme of ['light', 'dark'] as const) {
  test(`overview in ${theme} theme`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: theme });
    await login(page);
    await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();
    await expect(page.getByRole('table').first()).toBeVisible();
    const bg = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
    // light --background #EDF0F5 = rgb(237, 240, 245); dark #0A0F1A = rgb(10, 15, 26)
    expect(bg).toBe(theme === 'light' ? 'rgb(237, 240, 245)' : 'rgb(10, 15, 26)');
    const cls = await page.evaluate(() => document.documentElement.className);
    expect(cls).toContain(theme);
  });

  test(`no serious axe violations on overview (${theme})`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: theme });
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page);
    await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();
    const results = await new AxeBuilder({ page })
      .withTags(['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa'])
      .analyze();
    const serious = results.violations.filter((v) => v.impact === 'serious' || v.impact === 'critical');
    expect(serious, JSON.stringify(serious.map((v) => ({ id: v.id, nodes: v.nodes.slice(0, 3) })), null, 2)).toEqual([]);
  });
}

test('keyboard: Ctrl+K opens search and Escape closes it', async ({ page }) => {
  await login(page);
  await page.keyboard.press('Control+k');
  await expect(page.getByRole('dialog', { name: 'Search' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog', { name: 'Search' })).toBeHidden();
});

test('theme toggle switches class', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'light' });
  await login(page);
  const toggle = page.getByRole('button', { name: /theme/i });
  await expect(page.locator('html')).toHaveClass(/light/);
  await toggle.click();
  await expect(page.locator('html')).toHaveClass(/dark/);
});

test('server page tabs render and commands tab works', async ({ page }) => {
  await login(page);
  await page.goto('/servers');
  await expect(page.getByRole('heading', { name: 'Servers' })).toBeVisible();
  const link = page.locator('a[href^="/servers/"]').first();
  if (await link.count()) {
    await link.click();
    await expect(page.getByRole('tab', { name: 'Overview' })).toBeVisible();
    await page.getByRole('tab', { name: /Commands/ }).click();
    await expect(page.getByRole('tab', { name: /Commands/ })).toHaveAttribute('aria-selected', 'true');
    await page.getByRole('tab', { name: 'Runs' }).click();
    await expect(page.getByRole('tab', { name: 'Runs' })).toHaveAttribute('aria-selected', 'true');
  }
});
