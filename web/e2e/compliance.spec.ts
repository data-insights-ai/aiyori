// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { openTab } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// Deleting the account signs out: who is signed in answers 401, and the
// deletion's own realtime event may refetch the gone profile once (404).
test.use({ failingRequests: [/\/api\/v1\/(me|users\/[^/]+\/profile)$/] });

test('the privacy tab is accessible and deletes the account after a confirmation', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'Privacy');
  await expect(page.getByRole('link', { name: 'Download your data' })).toBeVisible();
  await expectAccessible(page);
  await page.getByRole('button', { name: 'Delete my account' }).click();
  const dialog = page.getByRole('dialog', { name: 'Delete your account for good?' });
  await expect(dialog).toBeVisible();
  await expectAccessible(page);
  await dialog.getByRole('button', { name: 'Delete my account' }).click();
  await expect(page).toHaveURL(/\/sign-in/);
});

test('the retention panel is accessible', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'Retention');
  const panel = page.getByRole('region', { name: 'Periods' });
  await panel.getByRole('button', { name: 'Edit' }).click();
  await expect(panel.getByLabel('Keep messages (days)')).toHaveValue('0');
  await expectAccessible(page);
});
