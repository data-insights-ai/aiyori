// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Locator, type Page } from '@playwright/test';

import { expect, test } from './test';
import { conversations, openAccountMenu } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

/** Enter, Enter, Escape: the status dialog opens from the menu and closes
 * back onto the name, though the item that opened it is gone. axe checks
 * the open menu on the way. */
async function statusDialogReturnsToName(page: Page, trigger: Locator) {
  await trigger.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('menuitem', { name: 'Set a status' })).toBeFocused();
  await expectAccessible(page);
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Your status' });
  await expect(dialog).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(trigger).toBeFocused();
}

test.skip(({ isMobile }) => isMobile, "a desk's menu; the phone has the You tab");

test('the account menu under the name follows the menu pattern and is accessible', async ({
  page,
}) => {
  await join(page, 'Ada');
  const sidebar = await conversations(page);
  // Named by the visible name, described by what it opens.
  const trigger = sidebar.getByRole('button', { name: 'Ada', exact: true });
  await expect(trigger).toHaveAccessibleDescription('Your account');
  // The notes to self are higher up, a link of their own name.
  await expect(sidebar.getByRole('link', { name: 'Ada (you)', exact: true })).toBeVisible();
  await expect(trigger).toHaveAttribute('aria-haspopup', 'menu');
  // The foot of the sidebar: the account, the settings, the administration.
  await expect(sidebar.getByRole('link', { name: 'Settings', exact: true })).toBeVisible();
  await expect(sidebar.getByRole('link', { name: 'Administration', exact: true })).toBeVisible();
  await expect(sidebar.getByRole('button', { name: /^(Set a status|Theme|Sign out)/ })).toHaveCount(
    0,
  );

  await trigger.focus();
  await page.keyboard.press('Enter');
  const menu = page.getByRole('menu', { name: 'Your account' });
  await expect(menu.getByRole('menuitem', { name: 'Set a status' })).toBeFocused();
  await expect(menu.getByRole('group', { name: 'Theme' })).toBeVisible();
  await expect(menu.getByRole('menuitemradio', { name: 'Auto' })).toHaveAttribute(
    'aria-checked',
    'true',
  );
  await expectAccessible(page);
  await page.keyboard.press('ArrowDown');
  await expect(menu.getByRole('menuitemradio', { name: 'Auto' })).toBeFocused();
  await page.keyboard.press('End');
  await expect(
    menu.getByRole('menuitem', { name: 'Sign out and forget this device' }),
  ).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(menu).toBeHidden();
  await expect(trigger).toBeFocused();

  // Arrow keys open it too; choosing a theme closes it and keeps the focus.
  await page.keyboard.press('ArrowDown');
  await expect(menu.getByRole('menuitem', { name: 'Set a status' })).toBeFocused();
  await menu.getByRole('menuitemradio', { name: 'Dark' }).press('Enter');
  await expect(menu).toBeHidden();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(trigger).toBeFocused();
  await expectAccessible(page);
  await statusDialogReturnsToName(page, trigger);

  // At a tablet's width the sidebar is a drawer.
  await page.setViewportSize({ width: 820, height: 1180 });
  await page.getByRole('button', { name: 'Show or hide the navigation' }).click();
  await statusDialogReturnsToName(page, trigger);
  // Escape closes the menu, not also the drawer around it.
  await openAccountMenu(page, 'Ada');
  await page.keyboard.press('Escape');
  await expect(menu).toBeHidden();
  await expect(trigger).toBeFocused();
  // With nothing of the account open, Escape on the name closes the drawer.
  await page.keyboard.press('Escape');
  await expect(trigger).toBeHidden();
  await expect(page.getByRole('button', { name: 'Show or hide the navigation' })).toBeFocused();
});
