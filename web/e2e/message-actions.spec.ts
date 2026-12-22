// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Page } from '@playwright/test';

import { expect, test } from './test';
import { arrowTo, composerTool, formatting, send } from './chat';
import { onPhone, openConversation } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// The permalink to a message that does not exist answers 404.
test.use({ failingRequests: [/\/api\/v1\/messages\/0193a5d0-0000-7000-9000-999999999999$/] });

async function openGeneral(page: Page) {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  return page.getByRole('feed', { name: 'Messages' });
}

test('a message is quoted in a reply and forwarded, with the menu on the keyboard', async ({
  page,
  isMobile,
}) => {
  test.skip(isMobile, 'the keyboard and the pointer of a desk');
  const messages = await openGeneral(page);
  // The first: the reply below quotes the text too.
  const welcome = messages.getByRole('article').filter({ hasText: 'Welcome to Aiyori' }).first();
  await welcome.hover();
  const more = welcome.getByRole('button', { name: 'More actions' });
  await more.focus();
  await page.keyboard.press('Enter');
  const menu = page.getByRole('menu', { name: 'More actions' });
  // The menu takes the focus on its first item; the arrows move it.
  await expect(menu.getByRole('menuitem').first()).toBeFocused();
  await arrowTo(page, menu, 'Reply with quote');
  await expectAccessible(page);
  await page.keyboard.press('Enter');

  const composer = page.getByRole('textbox', { name: 'Message #general' });
  await expect(composer).toBeFocused();
  await expect(page.getByRole('group', { name: /^Quoting/ })).toBeVisible();
  await composer.fill('Glad to be here');
  await composer.press('Enter');
  const reply = messages.getByRole('article').filter({ hasText: 'Glad to be here' });
  await expect(reply.getByRole('link', { name: 'Open original' })).toBeVisible();
  await expectAccessible(page);

  await welcome.hover();
  await welcome.getByRole('button', { name: 'More actions' }).click();
  await menu.getByRole('menuitem', { name: 'Forward…' }).click();
  const dialog = page.getByRole('dialog', { name: 'Forward message' });
  await expectAccessible(page);
  await dialog.getByRole('combobox', { name: 'To conversations' }).click();
  await dialog.getByRole('option', { name: /engineering/ }).click();
  await dialog.getByRole('button', { name: 'Forward' }).click();
  await expect(dialog).toBeHidden();
  await openConversation(page, /^engineering/);
  await expect(
    page
      .getByRole('feed', { name: 'Messages' })
      .getByRole('article')
      .filter({ hasText: 'Welcome to Aiyori' }),
  ).toBeVisible();
});

test('the composer formats as one writes and highlights code once sent', async ({ page }) => {
  await openGeneral(page);
  const composer = page.getByRole('textbox', { name: 'Message #general' });
  // The field formats as one writes: three backticks and a language start
  // a code block, as in Markdown.
  await composer.pressSequentially('```go ');
  await composer.pressSequentially('func main() {}');
  await expect(composer.locator('pre')).toHaveText('func main() {}');
  await formatting(page, composer);
  await expectAccessible(page);
  await send(page, composer);
  const block = page.getByRole('region', { name: 'Code in go' });
  await expect(block.locator('.hljs-keyword').first()).toHaveText('func');
  await expectAccessible(page);

  // Up in the empty composer edits one's last message: a key a phone has not.
  if (onPhone(page)) return;
  await composer.press('ArrowUp');
  await expect(page.getByRole('textbox', { name: 'Edit message' })).toBeFocused();
});

test('a permalink opens the message, and an unknown one says it is not there', async ({ page }) => {
  await openGeneral(page);
  // A reload would end the mock's session; the router follows the history instead.
  await page.evaluate(() => {
    window.history.pushState({}, '', '/messages/0193a5d0-0000-7000-9000-999999999999');
    window.dispatchEvent(new PopStateEvent('popstate'));
  });
  await expect(page.getByText('This message is not available')).toBeVisible();
  await expectAccessible(page);
});

test('an urgent message asks for acknowledgements, which a reader gives', async ({ page }) => {
  const messages = await openGeneral(page);
  await composerTool(page, page, 'Priority…');
  await page.getByRole('menuitemradio', { name: 'Urgent' }).click();
  await composerTool(page, page, 'Priority…');
  const ack = page.getByRole('menuitemcheckbox', { name: 'Request acknowledgement' });
  await ack.click();
  // A setting that is on or off: the menu stays open to show it take.
  await expect(ack).toHaveAttribute('aria-checked', 'true');
  await page.keyboard.press('Escape');
  // The "+" around the menu stays too; Escape closes it.
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog', { name: 'Add', exact: true })).toBeHidden();
  await expect(page.getByText('Urgent · Request acknowledgement')).toBeVisible();
  await expectAccessible(page);
  await page.getByLabel('Message #general').fill('Server room is closed today');
  await send(page, page.getByLabel('Message #general'));
  const posted = messages.getByRole('article').filter({ hasText: 'Server room is closed today' });
  await expect(posted.getByText('Urgent', { exact: true })).toBeVisible();
  await expect(posted.getByText('0 acknowledgements')).toBeVisible();
});
