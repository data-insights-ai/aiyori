// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { searchMessages } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('a search from the app bar lists results by channel and opens one', async ({ page }) => {
  await join(page, 'Ada');
  await searchMessages(page, 'release');
  // The words found are marked (<mark>, which has no role).

  const engineering = page.getByRole('region', { name: '#engineering' });
  await expect(engineering.locator('mark', { hasText: 'Release' }).first()).toBeVisible();
  await expectAccessible(page);

  await engineering.getByRole('link', { name: /Release v0.4 is cut/ }).click();
  const target = page
    .getByRole('feed', { name: 'Messages' })
    .getByRole('article')
    .filter({ hasText: 'Release v0.4 is cut' });
  await expect(target).toBeFocused();
  await expect(target).toBeInViewport();
  await expectAccessible(page);
});

test('the results page is accessible after dark', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await join(page, 'Ada');
  await searchMessages(page, 'from:@carla is:thread');
  await expect(page.getByText('Integration tests pass on main.')).toBeVisible();
  await expectAccessible(page);
  await searchMessages(page, 'nothingmatchesthis');
  await expect(page.getByText('No messages found')).toBeVisible();
  await expectAccessible(page);
});
