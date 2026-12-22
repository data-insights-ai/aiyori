// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import path from 'node:path';

import { openNew, openRecord, openTab } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('an admin reviews a skill with scripts and approves it', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'AI', 'Rules for agents');
  await expect(page.getByText('Approved', { exact: true }).first()).toBeVisible();
  await page.getByRole('tab', { name: "People's" }).click();
  const skill = await openRecord(page, 'standup-summary');
  await expect(skill.getByText('Run scripts/collect.sh.')).toBeVisible();
  await expectAccessible(page);
  await skill.getByRole('button', { name: 'Approve standup-summary' }).click();
  await expect(skill.getByText('Approved', { exact: true })).toBeVisible();
  await expectAccessible(page);
});

test('a person adds a skill from a folder, which waits for approval', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'AI', 'Rules for agents');
  const add = await openNew(page, 'Add a skill');
  await add
    .locator('input[webkitdirectory]')
    .setInputFiles(path.join(import.meta.dirname, 'fixtures', 'weekly-summary'));
  await add.getByRole('button', { name: 'Upload' }).click();
  const skill = await openRecord(page, 'weekly-summary');
  await expect(skill.getByText('Waiting for approval')).toBeVisible();
  await expectAccessible(page);
});
