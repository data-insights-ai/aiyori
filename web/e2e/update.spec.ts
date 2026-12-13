// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';
import { join } from './passkeys';

test('a required update stays through two Escapes and leaves only by Reload now', async ({
  page,
}) => {
  await join(page, 'Ada');
  await page.evaluate(() => {
    (window as unknown as { mockRequiredUpdate: () => void }).mockRequiredUpdate();
  });
  const dialog = page.getByRole('alertdialog', { name: 'Update required' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('button')).toHaveCount(1);
  // A page may refuse one close request per press; the second closed the
  // native dialog until the design system's required dialog opened it again.
  await page.keyboard.press('Escape');
  await page.keyboard.press('Escape');
  await expect(dialog).toBeVisible();
  await expect(page.locator('dialog[open]')).toHaveCount(1);
  // The mock server's release fits this page, so Reload asks it again and
  // closes the dialog instead of reloading.
  await dialog.getByRole('button', { name: 'Reload now' }).click();
  await expect(dialog).toBeHidden();
});
