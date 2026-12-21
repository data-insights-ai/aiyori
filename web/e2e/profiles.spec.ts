// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { openConversation, openRecord, openTab } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('a name opens the profile card, the profile page and one’s own profile', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  const messages = page.getByRole('feed', { name: 'Messages' });
  await expect(messages.getByRole('img', { name: 'Profile of Bob' }).first()).toBeVisible();
  await messages.getByRole('button', { name: 'Bob' }).first().click();
  const card = page.getByRole('dialog', { name: 'Bob' });
  await expect(card.getByText('Backend engineer')).toBeVisible();
  await expect(card.getByText(/local time/)).toBeVisible();
  await expectAccessible(page);

  await card.getByRole('link', { name: 'View profile' }).click();
  await expect(page.getByRole('heading', { name: /Bob/, level: 1 })).toBeVisible();
  await expect(page.getByRole('link', { name: '#engineering' })).toBeVisible();
  await expectAccessible(page);

  await openTab(page, 'Settings', 'Profile');
  const details = page.getByRole('region', { name: 'Details' });
  await details.getByRole('button', { name: 'Edit' }).click();
  await details.getByLabel('Title', { exact: true }).fill('Founder');
  await details.getByRole('button', { name: 'Save' }).click();
  await expect(details.getByText('Founder')).toBeVisible();
  await expectAccessible(page);
});

test('an admin sets a person’s title', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'People');
  const bob = await openRecord(page, 'Bob');
  await bob.getByRole('button', { name: 'Edit' }).click();
  await bob.getByRole('textbox', { name: 'Title', exact: true }).fill('Site lead');
  await bob.getByRole('button', { name: 'Save' }).click();
  await expect(bob.getByText('Site lead')).toBeVisible();
  await expectAccessible(page);
});
