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
    for (const group of ['Knowledge', 'System', 'More']) await openGroup(sidebar, group);
    for (const item of ['Chats', 'Inbox', 'Context', 'Tasks', 'Agents', 'Scheduler', 'Heartbeat', 'Logs', 'Settings']) {
      await expect(sidebar.getByText(item, { exact: true })).toBeVisible();
    }
  });

  test('navigates to each page without errors', async ({ page }) => {
    const routes = [
      '/chat', '/inbox', '/knowledge-base', '/todo-lists', '/agents',
      '/scheduler', '/heartbeat', '/logs', '/settings',
    ];

    for (const route of routes) {
      await page.goto(route);
      await page.waitForLoadState('networkidle');
      await expect(page).toHaveURL(new RegExp(route));
      await expect(page.locator('body')).toBeVisible();
    }
  });

  test('/context redirects to the knowledge base', async ({ page }) => {
    await page.goto('/context');
    await expect(page).toHaveURL(/\/knowledge-base/);
  });

  test('sidebar navigation links work', async ({ page }) => {
    await page.goto('/chat');
    await page.waitForLoadState('networkidle');

    const sidebar = page.locator('aside');

    await sidebar.getByText('Inbox', { exact: true }).click();
    await expect(page).toHaveURL(/\/inbox/);

    await openGroup(sidebar, 'System');
    await sidebar.getByText('Agents', { exact: true }).click();
    await expect(page).toHaveURL(/\/agents/);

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
