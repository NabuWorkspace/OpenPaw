import { test, expect } from '@playwright/test';

// ---------------------------------------------------------------------------
// Schedules CRUD
// ---------------------------------------------------------------------------

test.describe('Schedules CRUD', () => {
  test('can create a schedule', async ({ page }) => {
    await page.goto('/scheduler');
    await page.waitForLoadState('networkidle');

    // Page heading visible
    await expect(page.getByText('Scheduler').first()).toBeVisible();

    // Open the Create Schedule modal
    await page.getByRole('button', { name: /create schedule/i }).click();

    // The modal is size="lg" with title "Create Schedule"
    const modal = page.getByRole('dialog', { name: /create schedule/i });
    await expect(modal).toBeVisible({ timeout: 5_000 });

    // Fill in the schedule name
    await modal.getByLabel('Name').fill('E2E Test Schedule');

    // Monthly keeps the schedule from firing a real engine run mid-suite.
    const presetSelect = modal.getByLabel('Schedule', { exact: true });
    await expect(presetSelect).toBeVisible({ timeout: 3_000 });
    await presetSelect.selectOption({ label: 'Monthly on the 1st' });

    // Select an agent from the Agent dropdown (pick the first non-placeholder option)
    const agentSelect = modal.getByLabel('Agent');
    await expect(agentSelect).toBeVisible({ timeout: 3_000 });
    // Get all options and pick the first real agent (not the placeholder "Select an agent...")
    const agentOptions = await agentSelect.locator('option').all();
    if (agentOptions.length > 1) {
      const firstAgentValue = await agentOptions[1].getAttribute('value');
      if (firstAgentValue) {
        await agentSelect.selectOption(firstAgentValue);
      }
    }

    // Fill in the prompt textarea
    const promptTextarea = modal.locator('textarea[placeholder*="Enter the prompt"]');
    await expect(promptTextarea).toBeVisible({ timeout: 3_000 });
    await promptTextarea.fill('E2E test prompt: summarize recent activity.');

    // Click "Create Schedule"
    await modal.getByRole('button', { name: /create schedule/i }).click();

    // Modal should close
    await expect(modal).not.toBeVisible({ timeout: 10_000 });

    // The new schedule should appear in the list
    await expect(page.getByText('E2E Test Schedule')).toBeVisible({ timeout: 10_000 });
  });

  test('can toggle a schedule', async ({ page }) => {
    await page.goto('/scheduler');
    await page.waitForLoadState('networkidle');

    // Find the row containing our test schedule
    const row = page.locator('tr, div[role="row"]').filter({ hasText: 'E2E Test Schedule' });

    // The Toggle component renders as a button with role="switch" and aria-label="Enable schedule"
    const toggle = row.getByRole('switch', { name: /enable schedule/i });
    await expect(toggle).toBeVisible({ timeout: 5_000 });

    // Record current state
    const initiallyChecked = await toggle.getAttribute('aria-checked');

    // Click the toggle
    await toggle.click();

    // The aria-checked value should change
    await expect(toggle).not.toHaveAttribute('aria-checked', initiallyChecked ?? 'true', { timeout: 5_000 });
  });

  test('can delete a schedule', async ({ page }) => {
    await page.goto('/scheduler');
    await page.waitForLoadState('networkidle');

    // Schedules delete immediately — no confirm dialog
    // Find the delete button (title="Delete") in the row for our test schedule.
    // In list view the DataTable renders rows; the delete button is hidden on small
    // screens (hidden sm:block) so we target by title.
    const row = page.locator('tr, div[role="row"]').filter({ hasText: 'E2E Test Schedule' });
    await expect(row).toBeVisible({ timeout: 5_000 });

    const deleteBtn = row.locator('button[title="Delete"]');
    await expect(deleteBtn).toBeVisible({ timeout: 5_000 });
    await deleteBtn.click();

    // No modal — the row should simply disappear
    await expect(page.getByText('E2E Test Schedule')).not.toBeVisible({ timeout: 10_000 });
  });
});
