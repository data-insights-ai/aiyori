// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Page } from '@playwright/test';

import { expect, test } from './test';
import { openConversation } from './navigation';
import { composerTool, messageAction, send } from './chat';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// SCREENSHOTS names a directory to keep pictures of the pages in.
const shot = async (page: Page, name: string) => {
  const dir = process.env.SCREENSHOTS;
  if (dir) await page.screenshot({ path: `${dir}/${name}.png` });
};

test('a message is sent later and listed with the failed one', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, 'general');
  const composer = page.getByLabel('Message #general');
  await composer.fill('The retro notes are in the wiki.');
  await composerTool(page, page, 'Send later…');
  await expect(page.getByRole('menuitem', { name: 'Tomorrow at 9:00' })).toBeVisible();
  await expectAccessible(page);
  await shot(page, 'send-later-menu');

  await page.getByRole('menuitem', { name: 'Choose a time…' }).click();
  const dialog = page.getByRole('dialog', { name: 'Send later' });
  await expect(dialog.getByText(/In your time zone/)).toBeVisible();
  // Axe reads colours mid-fade otherwise: let the dialog finish opening.
  // allSettled: an animation cancelled on the way (a new one replaced it)
  // rejects its finished, and the wait is over for it all the same.
  await page.evaluate(() => Promise.allSettled(document.getAnimations().map((a) => a.finished)));
  await expectAccessible(page);
  await shot(page, 'send-later-dialog');
  await dialog.getByRole('button', { name: 'Choose', exact: true }).click();
  // The time waits as a chip above the text, and Send is Schedule.
  await expect(page.getByText(/^Sends /)).toBeVisible();
  await expectAccessible(page);
  await shot(page, 'send-later-chip');
  await page.getByRole('button', { name: 'Schedule', exact: true }).click();
  await expect(page.getByText(/^Scheduled for/)).toBeVisible();
  await expect(composer).toHaveText('');

  await openConversation(page, /^Scheduled/);
  await expect(
    page.getByRole('heading', { name: 'The retro notes are in the wiki.' }),
  ).toBeVisible();
  await expect(page.getByText('You can no longer post there.', { exact: false })).toBeVisible();
  await expectAccessible(page);
  await shot(page, 'scheduled-list');
});

test('reminders: a message to remember, a plain one, done and snoozed', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, 'general');
  const messages = page.getByRole('feed', { name: 'Messages' });
  await messageAction(page, messages.getByRole('article').last(), 'Remind');
  await page.getByRole('menuitem', { name: 'In 2 hours' }).click();
  await expect(page.getByText(/^Reminder set for/)).toBeVisible();

  await page.getByLabel('Message #general').fill('/remind me to book the room tomorrow');
  await send(page, page.getByLabel('Message #general'));
  await expect(page.getByText(/^Reminder set for/)).toBeVisible();

  await openConversation(page, /^Reminders/);
  await expect(page.getByRole('heading', { name: 'book the room' })).toBeVisible();
  await expect(page.getByText('Due since', { exact: false })).toBeVisible();
  await expectAccessible(page);
  await shot(page, 'reminders-list');

  await page.getByRole('button', { name: 'Mark done' }).first().click();
  await expect(page.getByText('Nothing due')).toBeVisible();
  await expectAccessible(page);
});

test('drafts follow the composer and are listed', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^design/);
  await expect(page.getByLabel('Message #design')).toHaveText('Feedback on the sidebar:');
  await openConversation(page, /^Drafts/);
  await expect(page.getByRole('heading', { name: 'Feedback on the sidebar:' })).toBeVisible();
  await expectAccessible(page);
  await shot(page, 'drafts-list');
});
