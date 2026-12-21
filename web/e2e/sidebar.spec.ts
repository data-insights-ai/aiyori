// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { conversationAction, conversations } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('a person arranges the sidebar by dragging and from the keyboard', async ({ page }) => {
  await join(page, 'Ada');
  const nav = await conversations(page);
  const favorites = nav.getByRole('group', { name: 'Favorites' });
  await nav.getByRole('link', { name: /^engineering/ }).dragTo(favorites);
  await expect(favorites.getByRole('link', { name: /^engineering/ })).toBeVisible();

  await nav.getByRole('button', { name: 'New section' }).click();
  await page.getByRole('dialog', { name: 'New section' }).getByLabel('Name').fill('Work');
  await page.keyboard.press('Enter');
  const work = nav.getByRole('group', { name: 'Work' });
  await conversationAction(page, 'design', 'Work', 'menuitemradio');
  await expect(work.getByRole('link', { name: /^design/ })).toBeVisible();
  await nav.getByRole('button', { name: 'Channels', exact: true }).click();
  await expect(nav.getByRole('link', { name: /^general/ })).toBeHidden();
  await expectAccessible(page);
});

test('Ctrl+K jumps to a conversation, Alt+Down to the next one', async ({ page, isMobile }) => {
  test.skip(isMobile, 'keyboard shortcuts of the desk');
  await join(page, 'Ada');
  await expect(
    (await conversations(page)).getByRole('link', { name: /^engineering/ }),
  ).toBeVisible();
  await page.keyboard.press('ControlOrMeta+k');
  const dialog = page.getByRole('dialog', { name: 'Jump to' });
  await dialog.getByRole('combobox').fill('engin');
  await expectAccessible(page);
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: '#engineering', level: 1 })).toBeVisible();

  await page.keyboard.press('Alt+ArrowDown');
  await expect(page.getByRole('heading', { name: '#general', level: 1 })).toBeVisible();
});
