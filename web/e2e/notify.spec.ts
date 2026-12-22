// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';
import {
  activityList,
  bell,
  conversations,
  expectWaiting,
  openActivity,
  openTab,
} from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('the inbox has no accessibility violations, and a notification opens its place', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openActivity(page);
  const list = page.getByRole('list', { name: 'What needs you' });
  const thread = list.getByRole('link', { name: /^Thread:\s*Thread in #engineering/ });
  await expect(thread).toBeVisible();
  await expect(list.getByRole('link', { name: /^Mention:/ }).first()).toBeVisible();
  await expectAccessible(page);

  await thread.click();
  await expect(page.getByText('Images are signed and pushed.')).toBeVisible();
  await expectWaiting(page, 5);
});

test('the bell shows Activity, opens an item and marks all done', async ({ page, isMobile }) => {
  test.skip(isMobile, "the bell is the desk's; a phone has the Activity tab");
  await join(page, 'Ada');
  await expectWaiting(page, 8);
  const list = await activityList(page);
  await expect(list.getByRole('listitem')).toHaveCount(8);
  await expectAccessible(page);
  await list.getByRole('link', { name: /^Direct message:\s*Bob/ }).click();
  await expect(page.getByRole('heading', { name: 'Bob', level: 1 })).toBeVisible();
  await expectWaiting(page, 7);
  await bell(page).click();
  const panel = page.getByRole('dialog', { name: 'Activity' });
  await panel.getByRole('button', { name: 'Mark all done' }).click();
  await expect(bell(page)).toHaveAccessibleName('Activity');
  await expect(panel.getByText("You're all caught up")).toBeVisible();
});

test('do not disturb and the notification settings', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'Notifications');
  await expectAccessible(page);
  await page.getByRole('button', { name: 'For 1 hour' }).click();
  await expect(page.getByText(/Do not disturb is on until/)).toBeVisible();
  const what = page.getByRole('region', { name: 'What notifies you' });
  await what.getByRole('button', { name: 'Edit' }).click();
  await what.getByLabel('Push notifications to my phone or closed browser').selectOption('all');
  await what.getByRole('switch', { name: /Play a sound/ }).click();
  await what.getByRole('switch', { name: 'Notification hours' }).click();
  await expect(what.getByRole('group', { name: 'Days' })).toBeVisible();
  await expectAccessible(page);
  await what.getByRole('button', { name: 'Save' }).click();
  await expect(what.getByRole('button', { name: 'Save' })).toBeHidden();
  await expect(what.getByText('All new messages')).toBeVisible();
  await page.getByRole('button', { name: 'Resume notifications' }).click();
  await expect(page.getByText('Notifications alert as set below.')).toBeVisible();
});

test('an empty inbox says so, also after dark', async ({ page }) => {
  await join(page, 'Ada');
  await openActivity(page);
  await page.getByRole('button', { name: 'Mark all done' }).click();
  await expect(page.getByText("You're all caught up")).toBeVisible();
  await page.emulateMedia({ colorScheme: 'dark' });
  await expectAccessible(page);
});

test.describe('in German', () => {
  test.use({ locale: 'de-DE' });

  test('German browsers get German texts', async ({ page }) => {
    await join(page, 'Ada', { name: 'Ihr Name', action: 'Passkey erstellen und beitreten' });
    // The start page: the inbox at a desk, the conversations on a phone.
    await expect(
      page
        .getByRole('heading', { name: 'Aktivität', level: 1 })
        .or(page.getByRole('navigation', { name: 'Bereiche der App' })),
    ).toBeVisible();
    await expect(page.locator('html')).toHaveAttribute('lang', 'de');
  });
});

test('a person appears offline from the settings, and the sidebar says so', async ({
  page,
  isMobile,
}) => {
  test.skip(isMobile, "the sidebar's account button is the desk's");
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'Notifications');
  await page.getByRole('switch', { name: 'Appear offline' }).click();
  await expect(
    page.getByText('Everyone else sees you offline, also while you are here.'),
  ).toBeVisible();
  const nav = await conversations(page);
  await expect(nav.getByRole('button', { name: /Offline$/ })).toHaveAccessibleDescription(
    'Your account, You appear offline',
  );
  await expectAccessible(page);
  await page.getByRole('switch', { name: 'Appear offline' }).click();
  await expect(nav.getByRole('button', { name: /Offline$/ })).toHaveCount(0);
});
