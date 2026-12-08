import { test, expect, type Page } from '@playwright/test';

// Mutations need the CSRF cookie echoed back as a header.
async function csrf(page: Page) {
  const cookies = await page.context().cookies();
  return { 'X-CSRF-Token': cookies.find(c => c.name === 'openpaw_csrf')?.value || '' };
}

const composer = 'textarea[placeholder*="Ask anything"]';

test.describe('Team room', () => {
  test('opens on the team room with the team in the header', async ({ page }) => {
    await page.goto('/chat');
    await expect(page.locator(composer)).toBeVisible({ timeout: 10_000 });
    await expect(page.getByRole('heading', { name: 'Team', exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: /^Team: \d+ agents$/ })).toBeVisible();
  });

  test('the room is one forever chat: same id every time, never deletable', async ({ page }) => {
    const a = await (await page.request.get('/api/v1/chat/room')).json();
    const b = await (await page.request.get('/api/v1/chat/room')).json();
    expect(a.id).toBe(b.id);
    expect(a.is_room).toBe(true);
    const list = await (await page.request.get('/api/v1/chat/threads')).json();
    expect(list.some((t: { id: string }) => t.id === a.id)).toBe(false);
    const del = await page.request.delete(`/api/v1/chat/threads/${a.id}`, { headers: await csrf(page) });
    expect(del.status()).toBe(400);
  });

  test('send button follows the composer', async ({ page }) => {
    await page.goto('/chat');
    const input = page.locator(composer);
    await expect(input).toBeVisible({ timeout: 10_000 });
    const sendBtn = page.locator('button:has(svg.lucide-arrow-up)').last();
    await expect(sendBtn).toBeDisabled();
    await input.fill('test message');
    await expect(sendBtn).toBeEnabled();
  });

  test('picking a teammate from the header mentions them', async ({ page }) => {
    await page.goto('/chat');
    await expect(page.locator(composer)).toBeVisible({ timeout: 10_000 });
    await page.getByRole('button', { name: /^Team: / }).click();
    const team = page.getByRole('dialog', { name: 'Team' });
    await expect(team).toBeVisible();
    const first = team.locator('li button').first();
    const name = (await first.locator('span.block').first().textContent())?.trim();
    await first.click();
    await expect(page.locator(composer)).toHaveValue(new RegExp(`^@${name} `));
  });

  test('a long message sends and renders without overflow', async ({ page }) => {
    await page.goto('/chat');
    const input = page.locator(composer);
    await expect(input).toBeVisible({ timeout: 10_000 });
    const longMessage = 'This is a long test message. '.repeat(20).trim();
    await input.fill(longMessage);
    await input.press('Enter');
    await expect(page.getByRole('paragraph').filter({ hasText: longMessage.substring(0, 30) }).first()).toBeVisible({ timeout: 10_000 });
    const [scrollWidth, clientWidth] = await page.evaluate(() => [document.documentElement.scrollWidth, document.documentElement.clientWidth]);
    expect(scrollWidth).toBeLessThanOrEqual(clientWidth + 5);
  });

  test('past chats open from the history menu and lead back to the room', async ({ page }) => {
    await page.goto('/chat');
    const headers = await csrf(page);
    const past = await (await page.request.post('/api/v1/chat/threads', { data: { agent: '' }, headers })).json();
    await page.request.put(`/api/v1/chat/threads/${past.id}`, { data: { title: 'An older chat' }, headers });
    await page.reload();
    await expect(page.locator(composer)).toBeVisible({ timeout: 10_000 });
    await page.getByRole('button', { name: 'Past chats' }).click();
    await page.getByRole('dialog', { name: 'Past chats' }).getByText('An older chat').click();
    await expect(page).toHaveURL(new RegExp(`/chat/${past.id}$`));
    await expect(page.getByText('This chat is outside the team room.')).toBeVisible();
    await page.getByRole('button', { name: 'Back to the team' }).click();
    await expect(page).toHaveURL(/\/chat$/);
    await expect(page.getByRole('heading', { name: 'Team', exact: true })).toBeVisible();
  });
});
