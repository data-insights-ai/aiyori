// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { startPoll } from './chat';
import { openConversation } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// A poll Ada starts in #general, which she owns, voted on and closed by
// keyboard in a real browser: the closing's dialog is modal, so the page
// behind it is inert until it closes.

test('a poll is voted on and closed by keyboard, and the focus stays in the poll', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  const poll = await startPoll(page, 'Where do we meet?', ['Vienna', 'Graz']);
  await expectAccessible(page);

  await poll.getByRole('radio', { name: 'Graz' }).focus();
  await page.keyboard.press('Space');
  await poll.getByRole('button', { name: 'Vote' }).focus();
  await page.keyboard.press('Enter');
  await expect(poll.getByRole('status')).toContainText('You voted for Graz.');
  await expect(poll).toBeFocused();

  await poll.getByRole('button', { name: 'Close poll' }).focus();
  await page.keyboard.press('Enter');
  const dialog = page.getByRole('dialog', { name: 'Close this poll?' });
  await dialog.getByRole('button', { name: 'Close poll' }).focus();
  await page.keyboard.press('Enter');
  await expect(dialog).toBeHidden();
  await expect(poll.getByRole('status')).toContainText('The poll is closed.');
  await expect(poll.getByRole('button', { name: 'Close poll' })).toHaveCount(0);
  await expect(poll).toBeFocused();
  await expectAccessible(page);
});
