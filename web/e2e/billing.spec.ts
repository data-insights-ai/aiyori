// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { chooseFilter, openNew, openRecord, openTab } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test('an admin sets the policy, adds a write-only key and reads the usage', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'AI', 'AI providers and usage');
  const policy = page.getByRole('region', { name: 'Who pays' });
  await policy.getByRole('button', { name: 'Edit' }).click();
  await policy.getByLabel('Billing policy').selectOption('mixed');
  await policy.getByRole('button', { name: 'Save the policy' }).click();
  await expectAccessible(page);

  const add = await openNew(page, 'Add AI provider');
  await add.getByLabel('API key').fill('sk-ant-e2e-secret-9876');
  await add.getByLabel('Monthly limit in US dollars').fill('25');
  await expectAccessible(page);
  await add.getByRole('button', { name: 'Add AI provider' }).click();
  const key = await openRecord(page, 'anthropic, key ending in 9876');
  await expect(page.getByText('sk-ant-e2e-secret')).toHaveCount(0);
  await expectAccessible(page);
  await key.getByRole('button', { name: 'Close' }).click();

  const usage = page.getByRole('region', { name: 'Usage' });
  await chooseFilter(page, 'Show by', 'Model');
  await expect(usage.getByRole('cell', { name: 'anthropic · claude-sonnet-5-5' })).toBeVisible();
  await expectAccessible(page);

  // The model list now marks anthropic as having a key.
  await openTab(page, 'Administration', 'Agents');
  await expect(page.getByText('No AI provider is in place')).toHaveCount(0);
});

test('a person adds a key of their own and sees their usage', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Settings', 'AI', 'AI providers and usage');
  const add = await openNew(page, 'Add AI provider');
  await add.getByLabel('Provider').selectOption('openai');
  await add.getByLabel('API key').fill('sk-openai-e2e-1234');
  await add.getByRole('button', { name: 'Add AI provider' }).click();
  await expect(
    page.getByRole('heading', { name: 'openai, key ending in 1234', exact: true }),
  ).toBeVisible();
  await expect(page.getByRole('region', { name: 'Your usage' })).toBeVisible();
  await expectAccessible(page);
});
