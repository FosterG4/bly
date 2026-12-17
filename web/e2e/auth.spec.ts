import { test, expect } from '@playwright/test';

const PASSWORD = process.env.GBACKUP_E2E_PASSWORD ?? 'e2e-password-123456';
const USERNAME = process.env.GBACKUP_E2E_USER ?? 'admin';

test.describe('authentication', () => {
  test('anonymous visit redirects to login and generic error on bad password', async ({ page }) => {
    await page.goto('/');
    await expect(page).toHaveURL(/\/login/);
    await page.getByLabel('Username').fill(USERNAME);
    await page.getByLabel('Password').fill('wrong-password-xyz');
    await page.getByRole('button', { name: /sign in/i }).click();
    await expect(page.locator('[role=alert]').filter({ hasText: 'invalid username or password' })).toBeVisible();
    // Generic message: does not reveal whether the user exists.
    await page.getByLabel('Username').fill('no-such-user-zzz');
    await page.getByRole('button', { name: /sign in/i }).click();
    await expect(page.locator('[role=alert]').filter({ hasText: 'invalid username or password' })).toBeVisible();
  });

  test('login lands on overview', async ({ page }) => {
    await page.goto('/login');
    await page.getByLabel('Username').fill(USERNAME);
    await page.getByLabel('Password').fill(PASSWORD);
    await page.getByRole('button', { name: /sign in/i }).click();
    await expect(page).toHaveURL(/\/$/);
    await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();
    await expect(page.getByText('Servers healthy')).toBeVisible();
  });
});
