// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';
import { messageAction } from './chat';
import { conversations, openConversation } from './navigation';
import { join } from './passkeys';

test('a person forwards a message to another channel and keeps using the app', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  const feed = page.getByRole('feed', { name: 'Messages' });
  const message = feed.getByRole('article').filter({ hasText: 'Nice find' });
  await messageAction(page, message, 'Forward…');
  const dialog = page.getByRole('dialog', { name: 'Forward message' });
  await dialog.getByRole('combobox', { name: 'To conversations' }).fill('gen');
  await page.getByRole('option', { name: /general/ }).click();
  await dialog.getByRole('button', { name: 'Forward', exact: true }).click();
  await expect(dialog).toBeHidden();
  await expect(page.getByText('Message forwarded')).toBeVisible();

  // The app answers again: the composer takes text, and the forward is in #general.
  const composer = page.getByRole('textbox', { name: 'Message #engineering' });
  await composer.fill('Still here');
  await expect(composer).toHaveText('Still here');
  await openConversation(page, /^general/);
  await expect(feed.getByText('Nice find', { exact: false }).last()).toBeVisible();
});

test('a person closes the forward without sending and keeps using the app', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  const feed = page.getByRole('feed', { name: 'Messages' });
  await messageAction(page, feed.getByRole('article').filter({ hasText: 'Nice find' }), 'Forward…');
  const dialog = page.getByRole('dialog', { name: 'Forward message' });
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await messageAction(page, feed.getByRole('article').filter({ hasText: 'Nice find' }), 'Forward…');
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(dialog).toBeHidden();
  const composer = page.getByRole('textbox', { name: 'Message #engineering' });
  await composer.fill('Still here');
  await expect(composer).toHaveText('Still here');
  await conversations(page);
});
