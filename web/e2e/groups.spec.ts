// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';
import { send } from './chat';

import { openConversation, openNew, openRecord, openTab } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('a person creates a group, mentions it and adds it to a channel', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'Groups');
  await expect(page.getByRole('heading', { name: '@backend', level: 3 })).toBeVisible();
  await expectAccessible(page);

  const form = await openNew(page, 'New group');
  await form.getByRole('textbox', { name: 'Handle' }).fill('qa');
  await form.getByRole('textbox', { name: 'Name' }).fill('Quality');
  await form.getByRole('combobox', { name: 'Members' }).fill('bob');
  await page.getByRole('option', { name: /^Bob(?![’'])/ }).click();
  await expectAccessible(page);
  await form.getByRole('button', { name: 'Create group' }).click();
  const group = await openRecord(page, '@qa');
  await expect(group.getByRole('list', { name: 'Members of @qa' })).toContainText('Bob');
  await expectAccessible(page);
  await group.getByRole('button', { name: 'Close' }).click();

  await openConversation(page, /^general/);
  const composer = page.getByLabel('Message #general');
  await composer.fill('');
  await composer.pressSequentially('Ready? @q');
  const list = page.getByRole('listbox', { name: 'People to mention' });
  await expect(list.getByRole('option', { name: /qa/ })).toContainText('Quality, 1 person');
  await expectAccessible(page);
  await page.keyboard.press('Enter');
  await send(page, composer);
  const feed = page.getByRole('feed', { name: 'Messages' });
  await expect(feed.getByText('@qa', { exact: true })).toBeVisible();

  await openConversation(page, /^design/);
  await page.getByRole('button', { name: '2 members' }).click();
  await page
    .getByRole('dialog', { name: 'Members of #design' })
    .getByRole('button', { name: 'Add people' })
    .click();
  const members = page.getByRole('dialog', { name: 'Add people' });
  const field = members.getByRole('combobox', { name: 'People or groups to add' });
  await field.fill('backend');
  await members.getByRole('option', { name: /^@backend – Backend/ }).click();
  // The list stays open for more choices and covers Add; Escape closes it.
  await field.press('Escape');
  await members.getByRole('button', { name: 'Add', exact: true }).click();
  await expect(members.getByRole('status').filter({ hasText: 'Added 2 people.' })).toBeVisible();
  await expectAccessible(page);
});
