// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Page } from '@playwright/test';

import { expectAccessible } from './accessibility';
import { composerTool, messageAction, send } from './chat';
import { onPhone, openConversation } from './navigation';
import { join } from './passkeys';
import { expect, test } from './test';

// What a person wrote reaches the conversation in order or comes back to
// them; nothing of it is lost on the way.

// The sends made while the server is away fail on purpose.
test.use({ failingRequests: [/\/api\/v1\//] });

const away = (page: Page, now: boolean) =>
  page.evaluate((now) => {
    (window as unknown as { mockServerAway: (now: boolean) => void }).mockServerAway(now);
  }, now);

// SCREENSHOTS names a directory to keep pictures of the pages in.
const shot = async (page: Page, name: string) => {
  const dir = process.env.SCREENSHOTS;
  if (!dir) return;
  await page.evaluate(() => Promise.allSettled(document.getAnimations().map((a) => a.finished)));
  await page.screenshot({ path: `${dir}/${name}-${onPhone(page) ? 'phone' : 'desk'}.png` });
};

test('what is typed while a message is sent goes after it', async ({ page, isMobile }) => {
  test.skip(isMobile, 'Enter starts a new line on a phone');
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  await page.getByLabel('Message #general').click();
  await page.keyboard.type('one');
  await page.keyboard.press('Enter');
  await page.keyboard.type('two');
  await page.keyboard.press('Enter');
  await page.keyboard.type('three');
  const texts = page.getByRole('feed', { name: 'Messages' }).getByRole('article');
  await expect(texts.last()).toContainText('two');
  await expect(texts.nth(-2)).toContainText('one');
  await expect(page.getByLabel('Message #general')).toHaveText('three');
});

test('a message that fails gives its text back, before what was written since', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  const composer = page.getByLabel('Message #general');
  await composer.fill('the first');
  await away(page, true);
  await send(page, composer);
  await expect(page.getByRole('alert').first()).toBeVisible();
  await expect(composer).toContainText('the first');
  // The caret is behind it, so the person goes on where they were.
  await composer.pressSequentially(' and on');
  await expect(composer).toHaveText('the first and on');
  await shot(page, 'not-sent');
  await away(page, false);
  await send(page, composer);
  await expect(composer).toHaveText('');
  await expect(
    page.getByRole('feed', { name: 'Messages' }).getByText('the first and on'),
  ).toBeVisible();
});

test('a file that cannot be attached holds the message until it is removed', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  const composer = page.getByLabel('Message #general');
  await expect(composer).toBeVisible();
  await away(page, true);
  const chooser = page.waitForEvent('filechooser');
  await composerTool(page, page, 'Attach files');
  await (
    await chooser
  ).setFiles({
    name: 'report.txt',
    mimeType: 'text/plain',
    buffer: Buffer.from('numbers'),
  });
  const files = page.getByRole('list', { name: 'Files for this message' });
  await expect(files.getByText('upload failed')).toBeVisible();
  await away(page, false);
  await composer.fill('The numbers');
  await send(page, composer);
  await expect(page.getByText(/^Not sent: a file could not be attached/)).toBeVisible();
  await expect(composer).toHaveText('The numbers');
  await expectAccessible(page);
  await shot(page, 'held-file');
  await page.getByRole('button', { name: /^Remove report\.txt/ }).click();
  await send(page, composer);
  await expect(composer).toHaveText('');
});

test('a /word that is no command asks before everyone reads it', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  const composer = page.getByLabel('Message #general');
  await composer.fill('/shrgu hello');
  await send(page, composer);
  const question = page.getByRole('dialog', { name: 'There is no command /shrgu here' });
  await expect(question).toBeVisible();
  await shot(page, 'unknown-command');
  await expectAccessible(page);
  await question.getByRole('button', { name: 'Keep writing' }).click();
  await expect(composer).toHaveText('/shrgu hello');
  await send(page, composer);
  await question.getByRole('button', { name: 'Send as a message' }).click();
  await expect(
    page.getByRole('feed', { name: 'Messages' }).getByText('/shrgu hello'),
  ).toBeVisible();
});

test('an edit goes on after a look at another conversation', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  await page.getByLabel('Message #general').fill('my message');
  await send(page, page.getByLabel('Message #general'));
  const own = page.getByRole('article').filter({ hasText: 'my message' });
  await messageAction(page, own, 'Edit');
  const edit = page.getByRole('textbox', { name: 'Edit message' });
  await expect(edit).toBeFocused();
  await edit.pressSequentially(' half');
  await openConversation(page, /^engineering/);
  await openConversation(page, /^general/);
  await expect(edit).toHaveText('my message half');
  await shot(page, 'edit-kept');
});

test('Back on a phone closes a new poll, not the conversation', async ({ page, isMobile }) => {
  test.skip(!isMobile, 'a desk shows a dialog, which Back leaves with its page');
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  await composerTool(page, page, 'Poll…');
  const poll = page.getByRole('dialog', { name: 'New poll' });
  await expect(poll).toBeVisible();
  await shot(page, 'poll');
  await page.goBack();
  await expect(poll).toBeHidden();
  await expect(page.getByLabel('Message #general')).toBeVisible();
});
