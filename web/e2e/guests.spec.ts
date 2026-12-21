// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { chooseFilter, conversations, openPlace, openTab, searchMessages } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

const asGuest = { name: 'Your name', action: 'Create passkey and join' };

test('an admin invites a guest to a channel until a day', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'People');
  await page.getByRole('button', { name: 'Invite guest' }).click();
  const invite = page.getByRole('dialog', { name: 'Invite guests' });
  await invite.getByLabel('Email addresses').fill('gus@partner.example');
  await invite.getByRole('combobox', { name: 'Channels' }).fill('design');
  await page.getByRole('option', { name: /^#design/ }).click();
  await invite.getByRole('combobox', { name: 'Channels' }).press('Escape');
  // 90 days ahead unless changed: the field holds a day.
  await expect(invite.getByRole('spinbutton', { name: 'year Access until' })).toHaveAttribute(
    'aria-valuenow',
    /^\d{4}$/,
  );
  await expectAccessible(page);
  await invite.getByRole('button', { name: 'Create 1 invitation' }).click();
  await expect(invite.getByText(/join#mock-guest-invite/)).toBeVisible();
  await expectAccessible(page);
  await invite.getByRole('button', { name: 'Done' }).click();
  await chooseFilter(page, 'Show', 'Guests');
  await expect(page.getByRole('heading', { name: 'Bob', level: 3 })).toHaveCount(0);
});

test('a guest sees only its channels and the people in them', async ({ page }) => {
  await join(page, 'Gus', asGuest, 'mock-guest-invite');
  const nav = await conversations(page);
  await expect(nav.getByRole('link', { name: /^design/ })).toBeVisible();
  await expect(nav.getByRole('link', { name: /^general/ })).toHaveCount(0);
  await expect(nav.getByRole('link', { name: 'Browse channels' })).toHaveCount(0);
  await expectAccessible(page);

  // Mention completion offers the people of #design, Bob is in none of its channels.
  await nav.getByRole('link', { name: /^design/ }).click();
  const composer = page.getByLabel('Message #design');
  await composer.pressSequentially('Hello @');
  const list = page.getByRole('listbox', { name: 'People to mention' });
  await expect(list.getByRole('option', { name: /Ada/ })).toBeVisible();
  await expect(list.getByRole('option', { name: /Carla/ })).toBeVisible();
  await expect(list.getByRole('option', { name: /Bob/ })).toHaveCount(0);
  await expectAccessible(page);
  await composer.press('Escape');

  // "The office is closed on Friday" is in public #general, which a guest does not read.
  await searchMessages(page, 'office');
  await expect(page.getByText('No messages found')).toBeVisible();
  await searchMessages(page, 'figma');
  await expect(page.getByRole('region', { name: '#design' })).toBeVisible();
  await expectAccessible(page);

  // Settings hold only what a guest may change: no groups.
  await openPlace(page, 'Settings');
  await expect(
    page
      .getByRole('navigation', { name: 'Settings sections' })
      .getByRole('link', { name: 'Groups' }),
  ).toHaveCount(0);
});
