// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { openConversation } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// The deploy bot's message in #engineering carries buttons and a form
// (src/features/chat/mocks/chatSeedExtras.ts): a table, a text field, a required choice
// and two buttons, all from the design system.

test('a message with buttons and a form is answered by keyboard and says so', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  const form = page.getByRole('form', { name: 'Form from Deploy bot' });
  await expect(form.getByRole('table', { name: 'Table from Deploy bot' })).toBeVisible();
  await expectAccessible(page);

  await form.getByLabel('Note for the release log').focus();
  await page.keyboard.type('Smoke tests passed');
  await page.keyboard.press('Tab');
  await page.keyboard.press('Space'); // the first choice of the radio group
  await expect(form.getByRole('radio', { name: 'Now' })).toBeChecked();
  await form.getByRole('button', { name: 'Approve' }).focus();
  await page.keyboard.press('Enter');

  await expect(form.getByRole('status')).toContainText('You answered: Approve');
  await expect(form.getByRole('button', { name: 'Approve' })).toBeDisabled();
  await expect(form.getByLabel('Note for the release log')).toHaveValue('Smoke tests passed');
  await expectAccessible(page);
});

test('a form is accessible after dark too', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  await expect(page.getByRole('form', { name: 'Form from Deploy bot' })).toBeVisible();
  await expectAccessible(page);
});
