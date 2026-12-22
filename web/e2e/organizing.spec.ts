// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { messageAction, openPinned, openReleaseThread, send } from './chat';
import { expectStatus, openConversation, openStatus } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('a person sets a status, pins and saves a message, and sees who is here', async ({ page }) => {
  await join(page, 'Ada');
  const dialog = await openStatus(page, 'Ada');
  await dialog.getByRole('button', { name: 'Use 🚀' }).click();
  await dialog.getByLabel('What are you up to?').fill('Shipping v0.4');
  await dialog.getByLabel('Clear after').selectOption('1h');
  await expectAccessible(page);
  await dialog.getByRole('button', { name: 'Save status' }).click();
  await expect(dialog).toBeHidden();
  await expectStatus(page, 'Ada', '🚀 Shipping v0.4');

  await openConversation(page, /^engineering/);
  const messages = page.getByRole('feed', { name: 'Messages' });
  const message = messages
    .getByRole('article')
    .filter({ hasText: 'Build times since the cache change' });
  await messageAction(page, message, 'Pin to the channel');
  await messageAction(page, message, 'Save for later');
  await expect(message.getByText('Saved', { exact: true })).toBeVisible();
  const pins = await openPinned(page, '#engineering');
  await expect(pins.getByText('Build times since the cache change')).toBeVisible();
  await expectAccessible(page);
  await pins.getByRole('button', { name: 'Close' }).click();

  await page.getByRole('button', { name: '7 members' }).click();
  const members = page.getByRole('dialog', { name: 'Members of #engineering' });
  await expect(members.getByRole('listitem').filter({ hasText: 'Bob' })).toContainText('Online');
  await expect(members.getByRole('listitem').filter({ hasText: 'Carla' })).toContainText('Away');
  // The release helper, an assistant, has no presence.
  const helper = members.getByRole('listitem').filter({ hasText: 'Release Helper' });
  await expect(helper).toBeVisible();
  await expect(helper).not.toContainText(/Online|Away|Offline/);
  await expectAccessible(page);
  await members.getByRole('button', { name: 'Close' }).click();

  await openConversation(page, 'Saved');
  await expect(page.getByRole('heading', { name: 'Saved', level: 1 })).toBeVisible();
  await expect(page.getByText('Build times since the cache change')).toBeVisible();
  await expectAccessible(page);
});

test('typing shows under the composer, in the channel and in a thread', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, 'general');
  // The demo answers typing with Bob's (src/features/chat/mocks/organizing.ts).
  await page.getByLabel('Message #general').fill('Hello');
  await expect(page.getByText('\u2068Bob\u2069 is typing…')).toBeVisible();
  await expectAccessible(page);

  const thread = await openReleaseThread(page);
  await thread.getByLabel('Message the thread').fill('On it');
  await expect(thread.getByText('\u2068Bob\u2069 is typing…')).toBeVisible();
  await expect(page.getByText('\u2068Bob\u2069 is typing…')).toHaveCount(1);
});

// "Bob is typing…" lay over the foot of the list, there over the Cancel
// of a message being edited.
test('who is typing never covers the message being edited or its buttons', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, 'general');
  const composer = page.getByLabel('Message #general');
  await composer.fill('Ship it');
  await send(page, composer);
  const feed = page.getByRole('feed', { name: 'Messages' });
  const mine = feed.getByRole('article').filter({ hasText: 'Ship it' });
  await messageAction(page, mine, 'Edit');
  // The demo answers typing with Bob's (src/features/chat/mocks/organizing.ts).
  await page.getByLabel('Edit message').press('End');
  await page.keyboard.type(' now');
  await composer.fill('Hello');
  const typing = page.getByText('\u2068Bob\u2069 is typing…');
  await expect(typing).toBeVisible();
  const line = await typing.boundingBox();
  if (!line) throw new Error('the typing line has no box');
  for (const covered of [
    mine,
    mine.getByRole('button', { name: 'Cancel', exact: true }),
    mine.getByRole('button', { name: 'Save', exact: true }),
  ]) {
    const box = await covered.boundingBox();
    if (!box) throw new Error('no box');
    const apart = line.y >= box.y + box.height || line.y + line.height <= box.y;
    expect(apart).toBe(true);
  }
});
