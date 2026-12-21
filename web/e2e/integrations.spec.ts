// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Page } from '@playwright/test';

import { expect, test } from './test';
import { openDetails, send } from './chat';
import { openConversation, openNew, openRecord, openTab } from './navigation';
import { expectAccessible, join } from './passkeys';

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

test('a channel owner or admin manages its webhooks', async ({ page }) => {
  await openEngineering(page);
  await openDetails(page, 'Integrations');
  await expect(page).toHaveURL(/\/details\/integrations$/);
  await expectAccessible(page);

  const form = await openNew(page, 'New webhook');
  await expectAccessible(page);
  await form.getByRole('button', { name: 'Next' }).click();
  await form.getByLabel('Name').fill('Alerts');
  await form.getByRole('button', { name: 'Create webhook' }).click();
  // Done, the dialog is named after the new webhook and shows its URL once.
  const created = page.getByRole('dialog', { name: 'Alerts', exact: true });
  await expect(created.getByText('Copy the URL of Alerts now')).toBeVisible();
  await created.getByRole('button', { name: 'Done' }).click();
  const ci = await openRecord(page, 'CI');
  await ci.getByRole('button', { name: 'Deliveries of CI' }).click();
  await expect(ci.getByRole('list', { name: 'Deliveries of CI' })).toContainText('status 500');
  await expectAccessible(page);
  await ci.getByRole('button', { name: 'Close' }).click();

  const alerts = await openRecord(page, 'Alerts');
  await alerts.getByRole('button', { name: 'Delete Alerts' }).click();
  await expect(page.getByRole('dialog', { name: 'Delete Alerts?' })).toBeVisible();
  await expectAccessible(page);
  await page
    .getByRole('dialog', { name: 'Delete Alerts?' })
    .getByRole('button', { name: 'Delete' })
    .click();
  // Deleting closes the record's dialog, then its row leaves the list.
  await expect(page.getByRole('dialog', { name: 'Alerts', exact: true })).toBeHidden();
  await expect(page.getByRole('heading', { name: 'Alerts', exact: true })).toBeHidden();
});

test('an admin registers slash commands and allows hosts', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'Slash commands');
  await expect(page.getByRole('heading', { name: '/deploy', exact: true })).toBeVisible();
  await expectAccessible(page);

  const form = await openNew(page, 'Register a slash command');
  await form.getByLabel('Name').fill('status');
  await form.getByLabel('Description').fill('Shows the service status');
  await form.getByLabel('URL').fill('https://status.example.org/cmd');
  await form.getByRole('button', { name: 'Register command' }).click();
  const registered = page.getByRole('dialog', { name: '/status', exact: true });
  await expect(registered.getByText('Copy the secret of /status now')).toBeVisible();
  await registered.getByRole('button', { name: 'Done' }).click();
  await openTab(page, 'Administration', 'Internal hosts');
  const host = await openNew(page, 'Allow host');
  await host.getByLabel('Host and port').fill('ci.internal.example.org:8443');
  await host.getByRole('button', { name: 'Allow host' }).click();
  await expect(
    page.getByRole('heading', { name: 'ci.internal.example.org:8443', exact: true }),
  ).toBeVisible();
  await expectAccessible(page);
});

test('the integrations pages are accessible after dark too', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await openEngineering(page);
  await page.getByLabel('Message #engineering').pressSequentially('/');
  await expect(page.getByRole('listbox', { name: 'Commands' })).toBeVisible();
  await expectAccessible(page);
  await page.getByLabel('Message #engineering').fill('');
  await openDetails(page, 'Integrations');
  await expect(page.getByRole('heading', { name: 'Deploy bot', exact: true })).toBeVisible();
  await expectAccessible(page);
});

test('a channel owner lets an incoming webhook post under a name of its own', async ({ page }) => {
  await openEngineering(page);
  await openDetails(page, 'Integrations');
  const hook = await openRecord(page, 'Deploy bot');
  const allow = hook.getByRole('switch', { name: /Allow a name and icon of its own/ });
  await allow.click();
  await expect(allow).toBeChecked();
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
