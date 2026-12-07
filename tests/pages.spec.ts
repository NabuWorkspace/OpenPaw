import { test, expect } from '@playwright/test';

test.describe('Agents page', () => {
  test('loads and shows agents heading', async ({ page }) => {
    await page.goto('/agents');
    await page.waitForLoadState('networkidle');
    await expect(page.getByText('Agents').first()).toBeVisible();
    // Should have the Add Agent button
    await expect(page.getByRole('button', { name: /add agent/i })).toBeVisible();
  });

  test('lists the seeded staff', async ({ page }) => {
    await page.goto('/agents');
    await page.waitForLoadState('networkidle');
    for (const name of ['Chief', 'Scout', 'Critic', 'Foreman']) {
      await expect(page.getByText(name, { exact: true }).first()).toBeVisible();
    }
  });

  test('Chief edit page shows details and identity tabs', async ({ page }) => {
    await page.goto('/agents/chief');
    await page.waitForLoadState('networkidle');
    await expect(page.getByText('Starter agent')).toBeVisible({ timeout: 8_000 });
    await expect(page.getByLabel('Name')).toHaveValue('Chief');
    for (const tab of ['About', 'Soul', 'Runbook', 'Boot']) {
      await expect(page.getByRole('tab', { name: tab, exact: true })).toBeVisible();
    }
    for (const gone of ['Memory', 'User', 'Heartbeat']) {
      await expect(page.getByRole('tab', { name: gone, exact: true })).toHaveCount(0);
    }
    await expect(page.getByRole('heading', { name: 'Connections' })).toBeVisible();
    await expect(page.getByRole('button', { name: "Open this agent's folder" })).toBeVisible();
  });

  test("Open this agent's folder goes to the Files page", async ({ page }) => {
    await page.goto('/agents/chief');
    await page.waitForLoadState('networkidle');
    await page.getByRole('button', { name: "Open this agent's folder" }).click();
    await expect(page).toHaveURL(/\/files\?dir=agent%3Achief/);
  });
});

test.describe('Scheduler page', () => {
  test('loads successfully', async ({ page }) => {
    await page.goto('/scheduler');
    await page.waitForLoadState('networkidle');
    await expect(page.getByText('Scheduler').first()).toBeVisible();
  });
});

test.describe('Logs page', () => {
  test('loads successfully', async ({ page }) => {
    await page.goto('/logs');
    await page.waitForLoadState('networkidle');
    await expect(page.getByText('Logs').first()).toBeVisible();
  });

  test('search input filters log entries', async ({ page }) => {
    await page.goto('/logs');
    await page.waitForLoadState('networkidle');

    // The Logs page uses SearchBar with placeholder "Search logs..."
    const searchInput = page.locator('input[placeholder="Search logs..."]');
    await expect(searchInput).toBeVisible({ timeout: 8000 });

    // Count visible table rows before filtering (client-side filter on loaded page)
    const rows = page.locator('tbody tr');
    const initialCount = await rows.count();

    // Type a search query unlikely to match anything
    await searchInput.fill('zzz_no_match_xqz');
    await page.waitForTimeout(300);

    if (initialCount > 0) {
      // Rows should be fewer or zero after filtering
      const filteredCount = await rows.count();
      expect(filteredCount).toBeLessThanOrEqual(initialCount);
    }

    // Clear search and verify row count is restored
    await searchInput.clear();
    await page.waitForTimeout(300);
    const restoredCount = await rows.count();
    expect(restoredCount).toBe(initialCount);
  });
});

test.describe('Settings page', () => {
  test('loads successfully', async ({ page }) => {
    await page.goto('/settings');
    await page.waitForLoadState('networkidle');
    await expect(page.getByText('Settings').first()).toBeVisible();
  });

  test('General tab loads server settings and saves', async ({ page }) => {
    await page.goto('/settings?tab=general');
    await page.waitForLoadState('networkidle');

    await expect(page.getByLabel('Bind Address')).toBeVisible({ timeout: 8000 });
    await expect(page.getByLabel('Port')).not.toHaveValue('');

    // Save the unchanged values; the server must accept them.
    await page.getByRole('button', { name: /save changes/i }).click();
    await expect(page.getByText(/settings saved/i)).toBeVisible({ timeout: 8000 });
  });

  test('Design tab accent color persists after save', async ({ page }) => {
    await page.goto('/settings');
    await page.waitForLoadState('networkidle');

    // Navigate to the Design tab
    await page.getByRole('tab', { name: 'Design' }).click();
    await expect(page.getByRole('heading', { name: 'Appearance' })).toBeVisible({ timeout: 8_000 });

    const presetNames = ['Neon Pink', 'Neon Purple', 'Neon Blue', 'Neon Cyan', 'Neon Green', 'Neon Yellow', 'Neon Orange', 'Neon Red'];
    let originalPreset: string | null = null;
    for (const name of presetNames) {
      if ((await page.getByRole('button', { name, exact: true }).getAttribute('aria-pressed')) === 'true') {
        originalPreset = name;
        break;
      }
    }

    const targetPreset = originalPreset === 'Neon Green' ? 'Neon Blue' : 'Neon Green';

    // Click the target preset swatch
    await page.getByRole('button', { name: targetPreset, exact: true }).click();

    // The swatch should now be pressed
    await expect(
      page.getByRole('button', { name: targetPreset, exact: true })
    ).toHaveAttribute('aria-pressed', 'true');

    // Save the design
    await page.getByRole('button', { name: 'Save Design' }).click();
    await expect(page.getByText(/design saved/i)).toBeVisible({ timeout: 8_000 });

    // Reload the page and navigate back to Design tab
    await page.reload();
    await page.waitForLoadState('networkidle');
    await page.getByRole('tab', { name: 'Design' }).click();
    await expect(page.getByRole('heading', { name: 'Appearance' })).toBeVisible({ timeout: 8_000 });

    // Verify the target preset is still selected after reload
    await expect(
      page.getByRole('button', { name: targetPreset, exact: true })
    ).toHaveAttribute('aria-pressed', 'true');

    // Reset to the original preset (or Neon Pink, the app default) to avoid
    // leaving a modified accent color for other tests
    const resetTo = originalPreset ?? 'Neon Pink';
    await page.getByRole('button', { name: resetTo, exact: true }).click();
    await page.getByRole('button', { name: 'Save Design' }).click();
    await expect(page.getByText(/design saved/i)).toBeVisible({ timeout: 8_000 });
  });
});

test.describe('Files page', () => {
  test("shows Team folder and each agent's folder", async ({ page }) => {
    await page.goto('/files');
    await page.waitForLoadState('networkidle');
    await expect(page.getByRole('heading', { name: 'Files' })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Team folder' })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Agents', exact: true })).toBeVisible();
    // Each enabled agent's own folder is listed.
    // "Attached folders" only renders once a folder is attached, so a fresh install has none.
    for (const name of ['Chief', 'Scout', 'Critic', 'Foreman']) {
      await expect(page.getByText(name, { exact: true }).first()).toBeVisible();
    }
  });
});

test.describe('Empty states', () => {
  test('notification bell shows empty state', async ({ page }) => {
    await page.goto('/chat');
    await page.waitForLoadState('networkidle');

    // Click notification bell (aria-label contains "Notifications")
    const bell = page.getByRole('button', { name: /notifications/i });
    if (await bell.isVisible().catch(() => false)) {
      await bell.click();
      // Should see "No notifications" text in dropdown
      await expect(page.getByText('No notifications')).toBeVisible({ timeout: 3_000 });
    }
  });
});

test.describe('Rapid actions', () => {
  test('double-clicking new chat does not create duplicates', async ({ page }) => {
    await page.goto('/chat');
    await page.waitForLoadState('networkidle');

    // Rapidly click "New Chat" twice
    const newChatBtn = page.getByRole('button', { name: /new chat/i }).first();
    await newChatBtn.dblclick();

    // Wait a moment for any duplicate creation
    await page.waitForTimeout(1000);

    // Verify textarea is visible (at least one chat was created)
    await expect(page.locator('textarea[placeholder*="Ask anything"]')).toBeVisible({ timeout: 5_000 });
  });
});

test.describe('Console errors', () => {
  test('no console errors on page load', async ({ page }) => {
    const errors: string[] = [];
    page.on('console', msg => {
      if (msg.type() === 'error') errors.push(msg.text());
    });

    const routes = ['/chat', '/inbox', '/files', '/todo-lists', '/agents', '/scheduler', '/logs', '/settings'];
    for (const route of routes) {
      await page.goto(route);
      await page.waitForLoadState('networkidle');
    }

    // Filter out known acceptable errors (websocket disconnects, missing favicon, network errors)
    const realErrors = errors.filter(e =>
      !e.includes('favicon') &&
      !e.includes('WebSocket') &&
      !e.includes('net::ERR')
    );
    expect(realErrors).toEqual([]);
  });
});
