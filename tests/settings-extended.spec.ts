import { test, expect, type Page } from '@playwright/test';
import { TEST_USER } from './helpers';

// ---------------------------------------------------------------------------
// Settings — Design tab
// ---------------------------------------------------------------------------

test.describe('Settings — Design tab', () => {
  async function goToDesignTab(page: Page) {
    await page.goto('/settings');
    await page.waitForLoadState('networkidle');
    await page.getByRole('tab', { name: 'Design' }).click();
    await expect(page.getByRole('heading', { name: 'Appearance' })).toBeVisible({ timeout: 8_000 });
  }

  test('loads accent color picker with preset swatches', async ({ page }) => {
    await goToDesignTab(page);

    // Neon and pastel preset swatches
    const presetNames = [
      'Neon Pink', 'Neon Purple', 'Neon Blue', 'Neon Cyan', 'Neon Green', 'Neon Yellow', 'Neon Orange', 'Neon Red',
      'Pastel Pink', 'Pastel Blue', 'Pastel Green', 'Pastel Red',
    ];
    for (const name of presetNames) {
      await expect(page.getByRole('button', { name, exact: true })).toBeVisible();
    }

    // Verify the custom color input exists
    await expect(page.locator('input[type="color"]')).toBeVisible();
  });

  test('background image section exists with presets', async ({ page }) => {
    await goToDesignTab(page);

    // The "Background Image" card heading should be visible
    await expect(page.getByRole('heading', { name: 'Background Image' })).toBeVisible();

    // The "None" button for no background
    await expect(page.getByRole('button', { name: 'None' })).toBeVisible();

    // Preset background options should be present (aria-label based buttons)
    const bgPresets = ['Cyber Cat', 'Digital Garden', 'Shoggoth City', 'AI Garden'];
    for (const preset of bgPresets) {
      await expect(page.getByRole('button', { name: preset })).toBeVisible();
    }
  });

  test('font picker section exists', async ({ page }) => {
    await goToDesignTab(page);

    // The "Font" heading should be visible
    await expect(page.getByRole('heading', { name: 'Font', exact: true })).toBeVisible();

    // Font options should be present
    const fontNames = ['Vend Sans', 'Inter', 'Nunito', 'Merriweather', 'Fira Code'];
    for (const font of fontNames) {
      await expect(page.getByRole('button', { name: font, exact: true })).toBeVisible();
    }
  });

  test('Save Design and Reset buttons exist', async ({ page }) => {
    await goToDesignTab(page);

    await expect(page.getByRole('button', { name: 'Save Design' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Reset' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Design System' })).toBeVisible();
  });
});

// ---------------------------------------------------------------------------
// Settings — Notifications tab
// ---------------------------------------------------------------------------

test.describe('Settings — Notifications tab', () => {
  test('loads notification sound toggle', async ({ page }) => {
    await page.goto('/settings');
    await page.waitForLoadState('networkidle');

    await page.getByRole('tab', { name: 'Notifications' }).click();
    await expect(page.getByRole('heading', { name: 'Sound' })).toBeVisible({ timeout: 8_000 });

    // Notification Sound toggle
    await expect(page.getByText('Notification Sound')).toBeVisible();
    await expect(page.getByRole('switch', { name: /notification sound/i })).toBeVisible();

    // Preview sound link
    await expect(page.getByRole('button', { name: 'Preview sound' })).toBeVisible();
  });
});

// ---------------------------------------------------------------------------
// Settings — Danger tab
// ---------------------------------------------------------------------------

test.describe('Settings — Danger tab', () => {
  test('shows warning and danger actions', async ({ page }) => {
    await page.goto('/settings');
    await page.waitForLoadState('networkidle');

    await page.getByRole('tab', { name: 'Danger' }).click();

    // Irreversible warning
    await expect(page.getByText("This can't be undone.").first()).toBeVisible({ timeout: 8_000 });

    // Delete All Data section
    await expect(page.getByText('Delete All Data')).toBeVisible();
    await expect(page.getByRole('button', { name: 'Delete Data' })).toBeVisible();

    // Delete Account section
    await expect(page.getByRole('heading', { name: 'Delete Account' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Delete Account' })).toBeVisible();
  });

  test('delete data modal requires typing DELETE', async ({ page }) => {
    await page.goto('/settings');
    await page.waitForLoadState('networkidle');

    await page.getByRole('tab', { name: 'Danger' }).click();
    await expect(page.getByText('Delete All Data')).toBeVisible({ timeout: 8_000 });

    // Open the delete data modal
    await page.getByRole('button', { name: 'Delete Data' }).click();

    const modal = page.getByRole('dialog', { name: /delete all data/i });
    await expect(modal).toBeVisible({ timeout: 5_000 });

    // The "Delete All Data" button inside the modal should be disabled
    const confirmBtn = modal.getByRole('button', { name: /delete all data/i });
    await expect(confirmBtn).toBeDisabled();

    // Type something wrong — button stays disabled
    await modal.getByPlaceholder('DELETE').fill('WRONG');
    await expect(confirmBtn).toBeDisabled();

    // Type DELETE — button becomes enabled
    await modal.getByPlaceholder('DELETE').clear();
    await modal.getByPlaceholder('DELETE').fill('DELETE');
    await expect(confirmBtn).toBeEnabled();

    // Close modal without deleting
    await modal.getByRole('button', { name: 'Cancel' }).click();
    await expect(modal).not.toBeVisible({ timeout: 5_000 });
  });
});

// ---------------------------------------------------------------------------
// Settings — Profile tab
// ---------------------------------------------------------------------------

test.describe('Settings — Profile tab', () => {
  test('shows account info and username field', async ({ page }) => {
    await page.goto('/settings');
    await page.waitForLoadState('networkidle');

    // Profile is the default tab
    await expect(page.getByText('Account')).toBeVisible({ timeout: 8_000 });

    // Username input
    await expect(page.getByLabel('Username')).toBeVisible();

    // Update Username button
    await expect(page.getByRole('button', { name: 'Update Username' })).toBeVisible();
  });

  test('Update Username button disabled when username unchanged', async ({ page }) => {
    await page.goto('/settings');
    await page.waitForLoadState('networkidle');

    // Profile is the default tab
    await expect(page.getByText('Account')).toBeVisible({ timeout: 8_000 });

    // The button should be disabled since username is not changed
    const updateBtn = page.getByRole('button', { name: 'Update Username' });
    await expect(updateBtn).toBeDisabled();

    // Change the username — button should become enabled
    const usernameInput = page.getByLabel('Username');
    const original = await usernameInput.inputValue();
    await usernameInput.clear();
    await usernameInput.fill(original + '_test');
    await expect(updateBtn).toBeEnabled();

    // Restore to original — button should be disabled again
    await usernameInput.clear();
    await usernameInput.fill(original);
    await expect(updateBtn).toBeDisabled();
  });

  test('password change section shows correct fields', async ({ page }) => {
    await page.goto('/settings');
    await page.waitForLoadState('networkidle');

    // Profile is the default tab — scroll to Change Password
    await expect(page.getByText('Change Password')).toBeVisible({ timeout: 8_000 });

    // All three password fields should be present
    await expect(page.getByLabel('Current Password')).toBeVisible();
    await expect(page.getByLabel('New password', { exact: true })).toBeVisible();
    await expect(page.getByLabel('Confirm New Password')).toBeVisible();

    // Update Password button should be disabled when fields are empty
    await expect(page.getByRole('button', { name: 'Update Password' })).toBeDisabled();
  });

  test('password mismatch shows error toast', async ({ page }) => {
    await page.goto('/settings');
    await page.waitForLoadState('networkidle');

    await expect(page.getByText('Change Password')).toBeVisible({ timeout: 8_000 });

    // Fill in mismatched passwords
    await page.getByLabel('Current Password').fill(TEST_USER.password);
    await page.getByLabel('New password', { exact: true }).fill('Mismatch1234');
    await page.getByLabel('Confirm New Password').fill('Different5678');

    // Click Update Password
    await page.getByRole('button', { name: 'Update Password' }).click();

    // Should show error toast about mismatch
    await expect(page.getByText(/passwords do not match/i)).toBeVisible({ timeout: 8_000 });
  });
});

// ---------------------------------------------------------------------------
// Settings — all tabs navigate correctly
// ---------------------------------------------------------------------------

test.describe('Settings — tab navigation', () => {
  test('all tabs can be activated without errors', async ({ page }) => {
    const errors: string[] = [];
    page.on('console', msg => {
      if (msg.type() === 'error') errors.push(msg.text());
    });

    await page.goto('/settings');
    await page.waitForLoadState('networkidle');

    const tabNames = [
      'Profile', 'General', 'Engines', 'Design',
      'Keyboard', 'Notifications', 'Danger',
    ];
    await expect(page.getByRole('tab', { name: 'Dreaming' })).toHaveCount(0);

    for (const tabName of tabNames) {
      await page.getByRole('tab', { name: tabName }).click();
      await page.waitForTimeout(500);
    }

    // Filter out known acceptable errors
    const realErrors = errors.filter(e =>
      !e.includes('favicon') &&
      !e.includes('WebSocket') &&
      !e.includes('net::ERR')
    );
    expect(realErrors).toEqual([]);
  });
});
