// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { conversations, onPhone, openConversation, openDirect } from './navigation';
import { closeThread, messageAction, openReleaseThread, send } from './chat';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('a person joins a channel, writes Markdown, edits and opens a direct message', async ({
  page,
}) => {
  await join(page, 'Ada');
  await expect((await conversations(page)).getByRole('link', { name: /^general/ })).toBeVisible();
  await openConversation(page, 'Browse channels');
  await expectAccessible(page);

  await page.getByRole('button', { name: 'Join #random' }).click();
  await expect(page.getByRole('heading', { name: '#random', level: 1 })).toBeVisible();
  const composer = page.getByLabel('Message #random');
  await composer.fill('Hello, **random**');
  await send(page, composer);
  const messages = page.getByRole('feed', { name: 'Messages' });
  await expect(messages.getByRole('strong').filter({ hasText: 'random' })).toBeVisible();
  await expectAccessible(page);

  await messageAction(page, messages.getByRole('article').last(), 'Edit');
  await page.getByLabel('Edit message').fill('Hello, everyone');
  await page.getByLabel('Edit message').press('Enter');
  await expect(messages.getByText('(edited)')).toBeVisible();

  await openDirect(page, 'bob', /^Bob(?![’'])/);
  await expect(page.getByRole('heading', { name: 'Bob', level: 1 })).toBeVisible();
  await expectAccessible(page);
});

test('the notes to self are a direct message with oneself, own messages read', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /\(you\)$/);
  await expect(page.getByRole('heading', { name: /\(you\)$/, level: 1 })).toBeVisible();
  const composer = page.getByLabel(/^Message .*\(you\)$/);
  await composer.fill('Buy milk');
  await send(page, composer);
  await expect(page.getByRole('feed', { name: 'Messages' }).getByText('Buy milk')).toBeVisible();
  // Its own messages are read: no unread count in the sidebar.
  await expect(
    (await conversations(page)).getByRole('link', { name: /\(you\)$/ }),
  ).not.toHaveAccessibleDescription(/unread/);
  await expectAccessible(page);
});

test('a message shows its lines and its empty line as written', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /\(you\)$/);
  const composer = page.getByLabel(/^Message .*\(you\)$/);
  // Enter adds a line on a phone, Shift+Enter at a desk; twice, an empty one.
  const newLine = onPhone(page) ? 'Enter' : 'Shift+Enter';
  await composer.pressSequentially('Line one');
  await composer.press(newLine);
  await composer.pressSequentially('Line two');
  await composer.press(newLine);
  await composer.press(newLine);
  await composer.pressSequentially('Line four');
  await send(page, composer);
  const text = page
    .getByRole('feed', { name: 'Messages' })
    .getByRole('article')
    .last()
    .locator('.md > [role="paragraph"]');
  await expect(text).toHaveCount(2);
  await expect(text.nth(0)).toHaveText(/^Line one\s*Line two$/);
  await expect(text.nth(0).locator('br')).toHaveCount(1);
  await expect(text.nth(1)).toHaveText('Line four');
  const [lines, four] = await Promise.all([0, 1].map((i) => text.nth(i).boundingBox()));
  const line = (lines?.height ?? 0) / 2;
  const gap = (four?.y ?? 0) - (lines?.y ?? 0) - (lines?.height ?? 0);
  // One empty line between them.
  expect(gap).toBeGreaterThanOrEqual(line - 1);
  expect(gap).toBeLessThan(2 * line);
});

test('a thread opens beside its channel, and on its own on a phone', async ({ page }) => {
  await join(page, 'Ada');
  const thread = await openReleaseThread(page);
  await expect(thread.getByText('Integration tests pass on main.')).toBeVisible();
  const channel = page.getByRole('heading', { name: '#engineering', level: 1 });
  if (onPhone(page)) await expect(channel).toBeHidden();
  else await expect(channel).toBeVisible();
  await expectAccessible(page);

  await thread.getByLabel('Message the thread').fill('Shipped');
  await thread.getByRole('button', { name: 'Also send to #engineering' }).click();
  await send(page, thread.getByLabel('Message the thread'));
  await expect(thread.getByText('Shipped')).toBeVisible();
  await closeThread(page);
  await expect(channel).toBeVisible();
  await expect(page.getByRole('feed', { name: 'Messages' }).getByText('Shipped')).toBeVisible();
  await expectAccessible(page);
});

test('the chat, its mention chips and the mention list are accessible after dark too', async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  await expect(page.getByRole('button', { name: '@Ada' }).first()).toBeVisible();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  const composer = page.getByLabel('Message #engineering');
  await composer.pressSequentially('@c');
  await expect(page.getByRole('listbox', { name: 'People to mention' })).toBeVisible();
  await expectAccessible(page);
  await composer.fill('');
  await page.getByRole('button', { name: '4 replies' }).click();
  await expect(page.getByRole('region', { name: 'Thread' })).toBeVisible();
  await expectAccessible(page);
});

test('the thread is followed or unfollowed from its head', async ({ page }) => {
  await join(page, 'Ada');
  const thread = await openReleaseThread(page);
  await thread.getByRole('button', { name: 'Following', exact: true }).click();
  await thread.getByRole('button', { name: 'Follow', exact: true }).click();
  await expect(thread.getByRole('button', { name: 'Following', exact: true })).toBeVisible();
  await expectAccessible(page);
});

test('the thread beside the channel is resized by its divider', async ({ page, isMobile }) => {
  test.skip(isMobile, 'a phone shows the thread on its own');
  await join(page, 'Ada');
  const thread = await openReleaseThread(page);
  const before = (await thread.boundingBox())?.width ?? 0;
  const divider = page.getByRole('separator', { name: 'Resize the thread' });
  const box = await divider.boundingBox();
  if (!box) throw new Error('no divider');
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.down();
  await page.mouse.move(box.x - 100, box.y + box.height / 2);
  await page.mouse.up();
  await expect
    .poll(async () => (await thread.boundingBox())?.width ?? 0)
    .toBeGreaterThan(before + 50);
  await divider.focus();
  await page.keyboard.press('Home');
  await expect(divider).toHaveAttribute('aria-valuenow', '320');
  await expectAccessible(page);
});

test('a notice above a conversation leaves its composer in view without scrolling the page', async ({
  page,
  context,
}) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  const composer = page.getByLabel('Message #general');
  await expect(composer).toBeVisible();
  // The offline notice stands above the page at a desk, as the push
  // prompt and the other notices do; a phone shows them on its start
  // screen only.
  await context.setOffline(true);
  if (!onPhone(page)) await expect(page.getByText('You are offline')).toBeVisible();
  await expect(composer).toBeInViewport({ ratio: 1 });
  expect(
    await page.evaluate(() => document.documentElement.scrollHeight <= window.innerHeight),
  ).toBe(true);
  await context.setOffline(false);
});
