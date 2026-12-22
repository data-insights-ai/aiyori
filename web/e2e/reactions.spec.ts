// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { onPhone, openConversation } from './navigation';
import { messageButton, openReleaseThread, showActions } from './chat';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('reactions toggle, and the picker works with the keyboard', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  const messages = page.getByRole('feed', { name: 'Messages' });
  const welcome = messages.getByRole('article').filter({ hasText: 'Welcome to Aiyori' });
  const wave = welcome.getByRole('button', { name: /reacted with waving hand/ });
  await expect(wave).toBeVisible();
  const before = await wave.getAttribute('aria-pressed');
  await wave.click();
  await expect(wave).not.toHaveAttribute('aria-pressed', before ?? '');
  await expectAccessible(page);

  await showActions(page, welcome);
  await welcome.getByRole('button', { name: 'Add a reaction' }).first().click();
  const picker = page.getByRole('dialog', { name: 'Add a reaction' });
  await expect(picker.getByRole('searchbox', { name: 'Search emoji' })).toBeFocused();
  await expectAccessible(page);
  await page.keyboard.type('rocket');
  await page.keyboard.press('ArrowDown');
  await page.keyboard.press('Enter');
  await expect(welcome.getByRole('button', { name: /reacted with rocket/ })).toBeVisible();
  await expect(picker).toBeHidden();
});

test('threads with new replies are listed, and a channel shows where one left off', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openConversation(page, 'Threads');
  await expect(page.getByRole('heading', { name: 'Threads', level: 1 })).toBeVisible();
  await expect(page.getByRole('link', { name: /in #general/ })).toBeVisible();
  await expectAccessible(page);

  await openConversation(page, /^engineering/);
  const messages = page.getByRole('feed', { name: 'Messages' });
  // The unread messages are in view, so the line is there and no jump.
  await expect(messages.getByText('New messages')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Jump to the first unread message' })).toHaveCount(
    0,
  );
  await expectAccessible(page);
});

test('the picker stays inside the window in a thread; quick reactions are one press', async ({
  page,
}) => {
  await join(page, 'Ada');
  const thread = await openReleaseThread(page);
  const reply = thread.getByRole('article').last();
  await messageButton(page, reply, 'Add a reaction');
  const picker = page.getByRole('dialog', { name: 'Add a reaction' });
  await expect(picker.getByRole('searchbox', { name: 'Search emoji' })).toBeFocused();
  await expect(picker).toBeInViewport({ ratio: 1 });
  // A search finds every standard emoji by its short code.
  await page.keyboard.type('joy_cat');
  await expect(picker.getByRole('button', { name: ':joy_cat:' })).toBeVisible();
  await page.keyboard.press('Escape');
  // On a phone the picker came from the action sheet, which is there again.
  const sheet = page.getByRole('dialog', { name: 'Message actions' });
  if (onPhone(page)) await sheet.getByRole('button', { name: 'Close' }).click();
  await expect(sheet).toBeHidden();

  await messageButton(page, reply, 'React with thumbs up');
  await expect(reply.getByRole('button', { name: /reacted with thumbs up/ })).toBeVisible();
  await expectAccessible(page);
});
