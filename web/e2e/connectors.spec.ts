// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { openNew, openRecord, openTab } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('an admin binds a server to the organization and imports its skills', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'AI', 'Connectors');
  await expect(page.getByRole('heading', { name: 'Drive', exact: true })).toBeVisible();
  await expectAccessible(page);
  // The organization's connectors are among its rules for agents.
  await openTab(page, 'Administration', 'AI', 'Rules for agents');
  const bind = await openNew(page, 'Add connector');
  await bind.getByRole('button', { name: 'Add connector' }).click();
  const drive = await openRecord(page, 'Drive');
  await drive.getByRole('button', { name: 'Import skills of Drive' }).click();
  await expect(drive.getByText('1 skill imported')).toBeVisible();
  await expectAccessible(page);
});

test('a person signs in to a server and comes back to the callback page', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'Connectors');
  await page
    .getByRole('region', { name: 'Your sign-ins' })
    .getByRole('button', { name: 'Connect Drive' })
    .click();
  // The server sends the browser back: the app loads anew.
  await page.waitForURL(/\/connectors\/callback/);
  await expect(page.getByText('Connected to Drive.')).toBeVisible();
  await expectAccessible(page);
  await page.getByRole('link', { name: 'Back to the connectors' }).click();
  await expect(
    page.getByRole('region', { name: 'Your sign-ins' }).getByText('Connected', { exact: true }),
  ).toBeVisible();
  await expectAccessible(page);
});
