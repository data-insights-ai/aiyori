// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import {
  conversationAction,
  conversations,
  openConversation,
  openDirect,
  openRecord,
  openTab,
} from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// A deactivated person's profile is gone (404), Bob's once he is disabled.
test.use({ failingRequests: [/\/api\/v1\/users\/0193a5d0-0000-7000-8000-000000000002\/profile$/] });

test('a person closes a direct conversation, which a new visit shows again', async ({ page }) => {
  await join(page, 'Ada');
  const direct = (await conversations(page)).getByRole('group', { name: /^Direct messages/ });
  await expect(direct.getByRole('link', { name: /^Bob/ })).toBeVisible();
  await conversationAction(page, 'Bob', 'Close conversation');
  await expect(direct.getByRole('link', { name: /^Bob/ })).toBeHidden();
  await expectAccessible(page);

  await openDirect(page, 'bob', /^Bob(?![’'])/);
  await expect(page.getByRole('heading', { name: 'Bob', level: 1 })).toBeVisible();
  await conversations(page);
  await expect(direct.getByRole('link', { name: /^Bob/ })).toBeVisible();
});

test('a direct conversation with a deactivated person is read-only', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'People');
  const bob = await openRecord(page, 'Bob');
  await bob.getByRole('button', { name: 'Disable Bob' }).click();
  await expect(bob.getByRole('button', { name: 'Enable Bob' })).toBeVisible();
  await page.keyboard.press('Escape');

  await openConversation(page, /^Bob/);
  await expect(
    page.getByText('Bob is deactivated. You can read this conversation but not reply.'),
  ).toBeVisible();
  await expect(page.getByRole('textbox', { name: /^Message/ })).toBeHidden();
  await expectAccessible(page);
});

test('unread conversations grouped on top are reached from the keyboard', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'Preferences');
  await page.getByRole('switch', { name: /Group unread conversations/ }).click();
  const unreads = (await conversations(page)).getByRole('group', { name: /^Unreads/ });
  const engineering = unreads.getByRole('link', { name: /^engineering/ });
  await expect(engineering).toBeVisible();
  await expectAccessible(page);

  await engineering.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: /engineering/, level: 1 })).toBeVisible();
});

test('a channel shows a line when its topic changes', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  await expect(page.getByRole('heading', { name: '#general', level: 1 })).toBeVisible();
  const id = page.url().split('/').at(-1) ?? '';
  await page.evaluate(async (channelId) => {
    await fetch(`/api/v1/channels/${channelId}`, {
      method: 'PATCH',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ topic: 'Ship it' }),
    });
  }, id);
  await expect(page.getByRole('article', { name: /set the topic to “Ship it”\./ })).toBeVisible();
  await expectAccessible(page);
});
