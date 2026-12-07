import { test, expect, type Locator } from '@playwright/test';

// Nav groups are collapsed unless they hold the active page.
async function openGroup(sidebar: Locator, group: string) {
  const btn = sidebar.getByRole('button', { name: group, exact: true });
  if ((await btn.getAttribute('aria-expanded')) !== 'true') await btn.click();
}

test.describe('Navigation', () => {
  test('sidebar shows all nav items', async ({ page }) => {
    await page.goto('/chat');
    await page.waitForLoadState('networkidle');

    const sidebar = page.locator('aside');
    for (const group of ['Team', 'More']) await openGroup(sidebar, group);
    for (const item of ['Chats', 'Inbox', 'Agents', 'Files', 'Tasks', 'Scheduler', 'Logs', 'Settings']) {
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

    await openGroup(sidebar, 'Team');
    await sidebar.getByText('Agents', { exact: true }).click();
    await expect(page).toHaveURL(/\/agents/);

    await sidebar.getByText('Files', { exact: true }).click();
    await expect(page).toHaveURL(/\/files/);

    await openGroup(sidebar, 'More');
    await sidebar.getByText('Settings', { exact: true }).click();
    await expect(page).toHaveURL(/\/settings/);

    await sidebar.getByText('Chats', { exact: true }).click();
    await expect(page).toHaveURL(/\/chat/);
  });

  test('redirects unknown routes to /chat', async ({ page }) => {
    await page.goto('/nonexistent-page-xyz');
    await expect(page).toHaveURL(/\/chat/);
  });
});
