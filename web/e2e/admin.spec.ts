// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from './test';

import { conversations, openNew, openRecord, openTab, signedOut, signOut } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

test.describe('signed out', () => {
  test.use({ failingRequests: [signedOut] });

  test('an admin renames the workspace, and the sidebar and sign-in page follow', async ({
    page,
  }) => {
    await join(page, 'Ada');
    await openTab(page, 'Administration', 'Workspace');
    await expectAccessible(page);
    const general = page.getByRole('region', { name: 'Name and logo' });
    await general.getByRole('button', { name: 'Edit' }).click();
    await general.getByLabel('Name', { exact: true }).fill('Acme');
    await general.getByRole('button', { name: 'Save' }).click();
    await expect(general.getByText('Acme')).toBeVisible();
    // The name heads the conversations: the sidebar's link home at a desk,
    // the start screen's heading on a phone.
    await conversations(page);
    await expect(
      page
        .getByRole('link', { name: 'Acme' })
        .or(page.getByRole('heading', { name: 'Acme', level: 1 })),
    ).toBeVisible();

    await signOut(page, 'Ada');
    await expect(page.getByText('Acme')).toBeVisible();
  });
});

test('the rules, statistics and people are accessible and work', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'Workspace');
  const rules = page.getByRole('region', { name: 'Rules', exact: true });
  await rules.getByRole('button', { name: 'Edit' }).click();
  await expectAccessible(page);
  await rules.getByLabel('Editing allowed for (minutes)').fill('15');
  await rules.getByRole('button', { name: 'Save' }).click();
  await expect(rules.getByText('For 15 minutes after posting', { exact: true })).toBeVisible();
  await expect(rules.getByRole('button', { name: 'Edit' })).toBeFocused();
  await expect(page.getByRole('table', { name: 'Use per week, newest first' })).toBeVisible();
  await expectAccessible(page);

  await openTab(page, 'Administration', 'People');
  const invite = await openNew(page, 'Invite people');
  await invite.getByLabel('Email addresses').fill('carol@example.org\nnot an address');
  await invite.getByRole('button', { name: 'Create 2 invitations' }).click();
  await expect(
    invite.getByText(
      'Goes by mail to this address. You do not see this link; Pending invitations shows whether the mail arrived.',
    ),
  ).toBeVisible();
  await expect(invite.getByText('not invited')).toBeVisible();
  await expectAccessible(page);
  await invite.getByRole('button', { name: 'Done' }).click();
  const bob = await openRecord(page, 'Bob');
  await bob.getByLabel('Role of Bob').selectOption('admin');
  await expect(bob.getByLabel('Role of Bob')).toHaveValue('admin');
  await expectAccessible(page);
});

test('Google Workspace takes the OAuth client and the Pub/Sub topic', async ({ page }) => {
  await join(page, 'Ada');
  await openTab(page, 'Administration', 'Google Workspace');
  await expectAccessible(page);
  const client = page.getByRole('region', { name: 'Client', exact: true });
  await client.getByRole('button', { name: 'Change the OAuth client' }).click();
  await client.getByLabel('Client ID').fill('org-e2e.apps.googleusercontent.com');
  await client.getByLabel('Client secret').fill('GOCSPX-e2e');
  await client.getByRole('button', { name: 'Save' }).click();
  await expect(client.getByText('org-e2e.apps.googleusercontent.com')).toBeVisible();

  const events = page.getByRole('region', { name: 'Events', exact: true });
  await events.getByRole('button', { name: 'Set up transcripts' }).click();
  await expectAccessible(page);
  await events.getByLabel('Pub/Sub topic').fill('projects/aiyori-e2e/topics/meet');
  await events.getByLabel('Push service account').fill('push@aiyori-e2e.iam.gserviceaccount.com');
  await events.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByText('On: they arrive through the Pub/Sub topic')).toBeVisible();
  await expectAccessible(page);
});
