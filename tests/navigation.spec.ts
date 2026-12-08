import { test, expect } from '@playwright/test';

test.describe('Navigation', () => {
  test('sidebar shows all nav items', async ({ page }) => {
    await page.goto('/chat');
    await page.waitForLoadState('networkidle');

    const sidebar = page.locator('aside');
    for (const item of ['Team', 'Inbox', 'Agents', 'Files', 'Tasks', 'Scheduler', 'Logs', 'Settings']) {
      await expect(sidebar.getByText(item, { exact: true })).toBeVisible();
    }
  });

  test('navigates to each page without errors', async ({ page }) => {
    const routes = [
      '/chat', '/inbox', '/files', '/todo-lists', '/agents',
      '/scheduler', '/logs', '/settings',
    ];

    for (const route of routes) {
      await page.goto(route);
      await page.waitForLoadState('networkidle');
      await expect(page).toHaveURL(new RegExp(route));
      await expect(page.locator('body')).toBeVisible();
    }
  });

  test('old /context and /knowledge-base routes redirect to /files', async ({ page }) => {
    for (const route of ['/context', '/knowledge-base']) {
      await page.goto(route);
      await expect(page).toHaveURL(/\/files$/);
    }
  });

  test('sidebar has no removed groups or pages', async ({ page }) => {
    await page.goto('/chat');
    await page.waitForLoadState('networkidle');
    const sidebar = page.locator('aside');
    for (const gone of ['Knowledge', 'System', 'Heartbeat', 'Context']) {
      await expect(sidebar.getByText(gone, { exact: true })).toHaveCount(0);
    }
  });

  test('sidebar navigation links work', async ({ page }) => {
    await page.goto('/chat');
    await page.waitForLoadState('networkidle');

    const sidebar = page.locator('aside');

    await sidebar.getByText('Inbox', { exact: true }).click();
    await expect(page).toHaveURL(/\/inbox/);

    await sidebar.getByText('Agents', { exact: true }).click();
    await expect(page).toHaveURL(/\/agents/);

    await sidebar.getByText('Files', { exact: true }).click();
    await expect(page).toHaveURL(/\/files/);

    await sidebar.getByText('Settings', { exact: true }).click();
    await expect(page).toHaveURL(/\/settings/);

    await sidebar.getByText('Team', { exact: true }).click();
    await expect(page).toHaveURL(/\/chat/);
  });

  test('redirects unknown routes to /chat', async ({ page }) => {
    await page.goto('/nonexistent-page-xyz');
    await expect(page).toHaveURL(/\/chat/);
  });
});
