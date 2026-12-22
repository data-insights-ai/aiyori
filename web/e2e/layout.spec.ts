// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Locator } from '@playwright/test';

import { onPhone } from './navigation';
import { expect, test } from './test';

// What only a browser with a real layout can tell: nothing is cut off, and
// nothing touches what follows it. Signed in as Ada, an admin, at once.

const general = '0193a5d0-0000-7000-9000-000000000001';

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    sessionStorage.setItem('aiyori.mock.session', '{"signedIn":true}');
  });
});

/** Where an element stands, once it does. */
async function box(l: Locator) {
  await expect(l).toBeVisible();
  const at = await l.boundingBox();
  if (!at) throw new Error('not shown');
  return { ...at, right: at.x + at.width, bottom: at.y + at.height };
}

/** Expects room between two elements, one under the other. */
async function expectGap(above: Locator, below: Locator) {
  await expect
    .poll(async () => (await box(below)).y - (await box(above)).bottom)
    .toBeGreaterThanOrEqual(8);
}

test.describe('at a desk', () => {
  test.use({ viewport: { width: 1440, height: 900 } });

  test('the audit log shows what an entry is about and how it ended', async ({ page }) => {
    await page.goto('/admin/audit');
    const table = page.getByRole('table');
    await expect(table.getByText('Ada Admin').first()).toBeVisible();
    const frame = await box(page.getByRole('main'));
    await expect
      .poll(async () => (await box(table.getByText('Done').first())).right)
      .toBeLessThanOrEqual(frame.right);
  });

  test('the collapsed sidebar holds "New section" within it', async ({ page }) => {
    await page.goto('/');
    const nav = page.getByRole('navigation', { name: 'Workspace' });
    const add = nav.getByRole('button', { name: 'New section' });
    await expect(add).toBeVisible();
    await page.getByRole('button', { name: 'Show or hide the navigation' }).click();
    await expect.poll(async () => (await box(nav)).width).toBeLessThan(80);
    expect((await box(add)).right).toBeLessThanOrEqual((await box(nav)).right);
  });

  test('the setup list stands apart from the redirect URI', async ({ page }) => {
    await page.goto('/admin/google-workspace');
    await expectGap(
      page.getByRole('link', { name: /^Setup list/ }),
      page.getByText('Redirect URI', { exact: true }),
    );
  });

  test('do not disturb stands apart from its buttons', async ({ page }) => {
    await page.goto('/settings/notifications');
    await expectGap(
      page.getByText('Notifications alert as set below.'),
      page.getByRole('button', { name: 'For 1 hour' }),
    );
  });

  test('the linked groups stand apart from the field to link one', async ({ page }) => {
    await page.goto(`/channels/${general}/details/members`);
    await expectGap(
      page.getByText('No group is linked.'),
      page.getByText('Group', { exact: true }),
    );
  });
});

test.describe('in German on a phone', () => {
  test.use({ locale: 'de-DE' });

  test('the theme’s label is not cut off', async ({ page }) => {
    test.skip(!onPhone(page), 'the page of the phone layout');
    await page.goto('/you');
    const label = page.locator('.you-theme-label');
    await expect(label).toHaveText('Darstellung');
    const cut = await label.evaluate((e) => e.scrollWidth - e.clientWidth);
    expect(cut).toBeLessThanOrEqual(0);
  });
});
