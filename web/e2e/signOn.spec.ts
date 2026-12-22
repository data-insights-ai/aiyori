// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import {
  conversations,
  openConversation,
  openNew,
  openTab,
  signedOut,
  signOut,
} from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// The sign-in page asks who is signed in before anyone is: 401.
test.use({ failingRequests: [signedOut] });

test('the sign-in page offers single sign-on, which comes back signed in', async ({ page }) => {
  await page.goto('/sign-in?signOn=unknown');
  await expect(page.getByRole('alert')).toContainText('No account belongs to this sign-in yet');
  await expectAccessible(page);
  await page.getByRole('button', { name: 'Sign in with Example SSO' }).click();
  // Signed in: the conversations are listed.
  await conversations(page);
});

test('an admin configures single sign-on and a person links an account', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'Single sign-on');
  const add = await openNew(page, 'Add provider');
  await expectAccessible(page);
  await add.getByRole('button', { name: 'Cancel' }).click();
  await expect(page.getByRole('button', { name: 'Add provider' })).toBeFocused();

  await openTab(page, 'Settings', 'Devices');
  await page.getByRole('button', { name: 'Link Example SSO' }).click();
  await expect(
    page.getByRole('status').filter({ hasText: 'Your account is linked' }),
  ).toBeVisible();
  await expect(page.getByRole('button', { name: 'Remove Example SSO' })).toBeVisible();
  await expectAccessible(page);
});

test('signing out and in again with single sign-on shows the conversations', async ({ page }) => {
  await join(page, 'Ada Lovelace');
  await openConversation(page, /^general/);
  await expect(page).toHaveTitle('#general · Aiyori');
  await signOut(page, 'Ada Lovelace');
  await expect(page).toHaveTitle('Sign in · Aiyori');
  await page.getByRole('button', { name: 'Sign in with Example SSO' }).click();
  await openConversation(page, /^general/);
  await expect(page.getByText('Who writes the release notes this time?')).toBeVisible();
});
