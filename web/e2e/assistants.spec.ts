// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { openConversation, openNew, openRecord, openTab } from './navigation';
import { expectAccessible, join } from './passkeys';

test('the assistants sections are accessible; an admin creates, changes and disables one', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'Agents');
  await expect(page.getByRole('tab', { name: 'Yours', selected: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Research Aid', exact: true })).toBeVisible();
  await expectAccessible(page);
  // Every kind's "New …" stays inside the page, on a phone too.
  const tab = page.getByRole('tabpanel', { name: 'Yours' });
  const width = page.viewportSize()?.width ?? 0;
  for (const label of ['New assistant', 'New service account']) {
    const box = await tab.getByRole('button', { name: label }).boundingBox();
    expect((box?.x ?? 0) + (box?.width ?? 0)).toBeLessThanOrEqual(width);
  }
  await expect(tab.getByRole('region', { name: 'Your agents' })).toBeVisible();

  await openTab(page, 'Administration', 'Agents');
  await expect(page.getByText('No AI provider is in place')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Release Helper', exact: true })).toBeVisible();
  await expectAccessible(page);

  const create = await openNew(page, 'New assistant');
  await create.getByLabel('Name').fill('Support Desk');
  await create.getByLabel('Instructions').fill('Answer customers kindly.');
  await expectAccessible(page);
  await create.getByRole('button', { name: 'Create assistant' }).click();
  await expect(create).toBeHidden();

  const desk = await openRecord(page, 'Support Desk');
  await desk.getByRole('button', { name: 'Edit' }).click();
  await expectAccessible(page);
  await desk.getByRole('button', { name: 'Cancel' }).click();
  await desk.getByRole('button', { name: 'Disable Support Desk' }).click();
  await expect(desk.getByRole('button', { name: 'Enable Support Desk' })).toBeVisible();
  await expectAccessible(page);
  // Escape closes the dialog and the focus returns to its row.
  await page.keyboard.press('Escape');
  await expect(desk).toBeHidden();
  await expect(page.getByRole('button', { name: 'Support Desk', exact: true })).toBeFocused();
});

test('an assistant’s message in a channel is marked', async ({ page }) => {
  await join(page, 'Ada');
  // The inbox on the start page links #engineering too; the sidebar opens it.
  await openConversation(page, /^engineering/);
  const message = page.getByRole('article', { name: /^Release Helper, assistant, at/ });
  await expect(message.getByText('Assistant', { exact: true })).toBeVisible();
  await expectAccessible(page);
});
