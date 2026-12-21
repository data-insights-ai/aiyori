// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Page } from '@playwright/test';

import { expect, test } from './test';
import { chooseSegment, openAccountMenu, openConversation, openTab } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// A theme change fades its colours; axe and the eye judge the end of it.
const settled = (page: Page) =>
  page.waitForFunction(() => document.getAnimations().every((a) => a.playState !== 'running'));

/** Chooses a radio of a segmented choice by the keyboard: its segment's
 * word and its hidden input overlap differently at a desk and on a phone,
 * so a pointer's target depends on the layout. */
test('the settings apply at once, in every theme', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'Preferences');
  await expectAccessible(page);

  const theme = page.getByRole('group', { name: 'Theme' });
  await chooseSegment(page, theme, 'Dark');
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await settled(page);
  await expectAccessible(page);
  await chooseSegment(page, page.getByRole('group', { name: 'Density' }), 'Compact');
  await expect(page.locator('html')).toHaveAttribute('data-density', 'compact');

  await page.getByLabel('Language', { exact: true }).selectOption('es');
  // A phone names the tab it shows, a desk the place.
  await expect(
    page.getByRole('heading', { name: /^(Configuración|Preferencias)$/, level: 1 }),
  ).toBeVisible();
  await expect(page.locator('html')).toHaveAttribute('lang', 'es');
  await expectAccessible(page);
  await page.getByLabel('Idioma', { exact: true }).selectOption('auto');
  await expect(
    page.getByRole('heading', { name: /^(Settings|Preferences)$/, level: 1 }),
  ).toBeVisible();
});

test('the theme is also in the account menu, and it is the same preference', async ({
  page,
  isMobile,
}) => {
  test.skip(isMobile, "the account menu is the desk's; phone.spec.ts sets it on the You tab");
  await join(page, 'Ada');
  await (await openAccountMenu(page, 'Ada')).getByRole('menuitemradio', { name: 'Light' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await settled(page);
  await openTab(page, 'Settings', 'Preferences');
  await expect(
    page.getByRole('group', { name: 'Theme' }).getByRole('radio', { name: 'Light' }),
  ).toBeChecked();
});

test('the density spaces the messages, from compact to spacious', async ({ page }) => {
  await join(page, 'Ada');
  const spacing: number[] = [];
  for (const density of ['Compact', 'Comfortable', 'Spacious']) {
    await openTab(page, 'Settings', 'Preferences');
    await chooseSegment(page, page.getByRole('group', { name: 'Density' }), density);
    await expect(page.locator('html')).toHaveAttribute('data-density', density.toLowerCase());
    await openConversation(page, /^general/);
    const row = page.locator('.msg').first();
    await expect(row).toBeVisible();
    spacing.push(
      await row.evaluate((el) => {
        const style = getComputedStyle(el);
        return parseFloat(style.paddingTop) + parseFloat(style.paddingInlineStart);
      }),
    );
  }
  expect(spacing[0]).toBeLessThan(spacing[1] ?? 0);
  expect(spacing[1]).toBeLessThan(spacing[2] ?? 0);
});
