// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { chooseFilter, openConversation } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('a channel details page: about with its settings, members and files, each tab its own address', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  await page.getByRole('link', { name: 'Details' }).click();
  await expect(
    page.getByRole('heading', { name: 'Details of #engineering', level: 1 }),
  ).toBeVisible();
  await expectAccessible(page);

  await page.getByRole('link', { name: 'Files', exact: true }).click();
  await expect(page).toHaveURL(/\/details\/files$/);
  await expect(page.getByText('release-checklist-v0.4.pdf')).toBeVisible();
  await chooseFilter(page, 'Kind', 'Images');
  await expect(page.getByText('release-checklist-v0.4.pdf')).toBeHidden();
  await expectAccessible(page);

  // Back goes to the details' own address; About is a tab of its own.
  await page.goBack();
  await expect(page).toHaveURL(/\/details$/);
  await page.getByRole('link', { name: 'About', exact: true }).click();
  await expect(page).toHaveURL(/\/details\/about$/);
  await expect(
    page.getByRole('region', { name: 'Settings' }).getByText('Default channel'),
  ).toBeVisible();
  await expectAccessible(page);
  await page.getByRole('button', { name: 'Make private' }).click();
  const confirm = page.getByRole('dialog', { name: 'Make #engineering private?' });
  await expectAccessible(page);
  await confirm.getByRole('button', { name: 'Make private' }).click();
  await expect(page.getByText(/^This channel is private/)).toBeVisible();

  const about = page.getByRole('region', { name: 'Name, topic and description' });
  await about.getByRole('button', { name: 'Edit' }).click();
  await about.getByRole('textbox', { name: 'Description' }).fill('Where the release is planned');
  await expectAccessible(page);
  await about.getByRole('button', { name: 'Save' }).click();
  await expect(about.getByText('Where the release is planned')).toBeVisible();
  await expect(about.getByRole('button', { name: 'Edit' })).toBeFocused();
  await expectAccessible(page);
});
