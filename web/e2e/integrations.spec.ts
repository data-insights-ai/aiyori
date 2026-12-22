// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Page } from '@playwright/test';

import { expect, test } from './test';
import { send } from './chat';
import { openConversation, openNew, openTab } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

async function openEngineering(page: Page) {
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  await expect(page.getByRole('heading', { name: '#engineering', level: 1 })).toBeVisible();
}

test('the / menu completes and runs a command; a private answer stays near the composer', async ({
  page,
}) => {
  await openEngineering(page);
  const messages = page.getByRole('feed', { name: 'Messages' });
  await expect(messages.getByRole('article', { name: /^Deploy bot at/ })).toContainText('Workflow');

  const composer = page.getByLabel('Message #engineering');
  await composer.pressSequentially('/sh');
  const menu = page.getByRole('listbox', { name: 'Commands' });
  await expect(menu.getByRole('option')).toHaveCount(1);
  await expectAccessible(page);
  await composer.press('Enter');
  await expect(composer).toHaveText('/shrug');
  await composer.pressSequentially('done');
  await send(page, composer);
  await expect(messages.getByText('done ¯\\_(ツ)_/¯')).toBeVisible();

  await composer.pressSequentially('/weather Graz');
  await send(page, composer);
  const privately = page.getByText('Only visible to you', { exact: true });
  await expect(privately).toBeVisible();
  await expectAccessible(page);
  await page.getByRole('button', { name: 'Dismiss' }).click();
  await expect(privately).toBeHidden();

  // Ada's own assistant answers her personal commands, only to her.
  await composer.pressSequentially('/ask When is the release?');
  await send(page, composer);
  const answer = page.getByRole('note').filter({ hasText: 'Research Aid, only visible to you' });
  await expect(answer).toContainText('the release is on Friday');
  await expect(messages.getByText(/release is on/)).toHaveCount(0);
  await expectAccessible(page);
});

test('an admin allows an internal host', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'Internal hosts');
  const host = await openNew(page, 'Allow host');
  await host.getByLabel('Host and port').fill('ci.internal.example.org:8443');
  await host.getByRole('button', { name: 'Allow host' }).click();
  await expect(
    page.getByRole('heading', { name: 'ci.internal.example.org:8443', exact: true }),
  ).toBeVisible();
  await expectAccessible(page);
});

test('the command menu is accessible after dark too', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await openEngineering(page);
  await page.getByLabel('Message #engineering').pressSequentially('/');
  await expect(page.getByRole('listbox', { name: 'Commands' })).toBeVisible();
  await expectAccessible(page);
});

test("a webhook's message attachment shows as a card under its text", async ({ page }) => {
  await openEngineering(page);
  const title = page.getByRole('link', { name: 'Pipeline 1287' });
  await expect(title).toBeVisible();
  await expect(title).toHaveAttribute('href', 'https://ci.example.org/pipelines/1287');
  await expect(page.getByRole('term').filter({ hasText: 'Branch' })).toBeVisible();
  await expectAccessible(page);
});
