// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';
import { openDetails } from './chat';

import { openConversation } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// The record of #general on the mocks (src/features/memory/mocks/memory.ts): a proposed
// open question, a decision and an action item of the signed-in person.

test('a channel’s record: accept a proposal, edit an action item', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  await openDetails(page, 'Record');
  const proposed = page.getByRole('region', { name: 'Proposed' });
  await expect(proposed.getByText('Who writes the release notes?')).toBeVisible();
  await expectAccessible(page);

  await proposed.getByRole('button', { name: 'Accept: Who writes the release notes?' }).click();
  const questions = page.getByRole('region', { name: 'Open questions' });
  await expect(questions.getByText('Who writes the release notes?')).toBeVisible();

  const items = page.getByRole('region', { name: 'Action items' });
  await items.getByRole('button', { name: /^Check the release notes\./ }).click();
  const entry = page.getByRole('dialog', { name: 'Check the release notes.' });
  await expectAccessible(page);
  await entry.getByRole('button', { name: 'Edit' }).click();
  const dialog = page.getByRole('dialog', { name: 'Edit entry' });
  await expect(dialog.getByRole('combobox', { name: 'Owner' })).toBeVisible();
  await expectAccessible(page);
  await dialog.getByRole('textbox', { name: 'Text' }).fill('Check and publish the release notes.');
  await dialog.getByRole('button', { name: 'Save' }).click();
  await expect(items.getByText('Check and publish the release notes.')).toBeVisible();
  await expectAccessible(page);
});
