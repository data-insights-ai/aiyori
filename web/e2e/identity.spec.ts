// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import {
  chooseFilter,
  chooseSegment,
  conversations,
  openNew,
  openRecord,
  openTab,
  signedOut,
  signOut,
} from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test.use({ failingRequests: [signedOut] });

test('a person joins with a passkey, signs out and signs in again', async ({ page }) => {
  await page.goto('/');
  await expect(page).toHaveURL(/\/sign-in$/);
  await expectAccessible(page);

  await join(page, 'Ada Lovelace');
  await expectAccessible(page);
  await signOut(page, 'Ada Lovelace');
  await page.getByRole('button', { name: 'Sign in with a passkey' }).click();
  // Signed in again: the conversations are listed.
  await conversations(page);
});

test('the join page explains a missing link and has no accessibility violations', async ({
  page,
}) => {
  await page.goto('/join');
  await expect(page.getByRole('alert')).toHaveText(
    'This page needs the link from your invitation.',
  );
  await expectAccessible(page);
});

test('the devices page is accessible and works', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'Devices');
  await expect(page.getByText('Safari on iPhone')).toBeVisible();
  await expectAccessible(page);
  await page.getByRole('button', { name: 'Sign out Safari on iPhone' }).click();
  await expect(page.getByText('Safari on iPhone')).toBeHidden();
});

test('the API keys page is accessible and issues a key', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'API keys');
  const form = await openNew(page, 'New key');
  await form.getByLabel('Name of the key').fill('agent');
  await chooseSegment(
    page,
    form.getByRole('group', { name: 'People and accounts', exact: true }),
    'Read',
  );
  const channels = form.getByRole('combobox', { name: 'Only these channels' });
  await channels.fill('gener');
  await page.getByRole('option', { name: /#general/ }).click();
  // axe runs with the list closed: while it is open, the design system hides
  // the page from assistive technology but leaves it focusable, until
  // @data-insights-ai/ui 0.44.2.
  await channels.press('Escape');
  await expect(form.getByRole('button', { name: 'Remove #general' })).toBeVisible();
  await expectAccessible(page);
  await form.getByRole('button', { name: 'Create key' }).click();
  // Done, the dialog is named after the new key and shows its secret once.
  const created = page.getByRole('dialog', { name: 'agent', exact: true });
  await expect(created.getByText(/aiyori_.*_mocksecret/)).toBeVisible();
  await expectAccessible(page);
  await created.getByRole('button', { name: 'Done' }).click();
  // The focus returns to what opened the dialog.
  await expect(page.getByRole('button', { name: 'New key', exact: true })).toBeFocused();
  const key = await openRecord(page, 'agent');
  await expect(key.getByText('#general')).toBeVisible();
  await expectAccessible(page);
});

test('the audit log is accessible and narrows by action', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'Audit log');
  const table = page.getByRole('table', { name: 'Audit log entries, newest first' });
  await expect(table.getByText('Sign-in failed')).toBeVisible();
  await expectAccessible(page);
  await chooseFilter(page, 'Action', 'Signed in');
  await expect(table.getByText('Sign-in failed')).toBeHidden();
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Export' }).click();
  await page.getByRole('menuitem', { name: 'Export as CSV' }).click();
  expect((await download).suggestedFilename()).toBe('audit.csv');
});
