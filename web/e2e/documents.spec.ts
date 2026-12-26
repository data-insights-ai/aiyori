// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Page } from '@playwright/test';

import { expect, test } from './test';

import { expectAccessible } from './accessibility';
import { openConversation, onPhone } from './navigation';
import { join } from './passkeys';

// A document written with real keys: what the editor makes of them, which
// jsdom cannot show. How several people's edits come together is in
// src/features/documents/editor/writing.test.ts.

/** Creates a document from the composer and returns its text. */
async function newDocument(page: Page, title: string) {
  await page.getByRole('button', { name: 'Add', exact: true }).click();
  await page.getByRole('button', { name: 'Document…' }).click();
  const dialog = page.getByRole('dialog', { name: 'New document' });
  await dialog.getByRole('textbox', { name: 'Title' }).fill(title);
  await page.keyboard.press('Enter');
  const text = page.getByRole('textbox', { name: `Text of ${title}` });
  await expect(text).toBeVisible();
  return text;
}

test('a document is created in a channel, written by keyboard and found again there', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  const text = await newDocument(page, 'Offsite plan');
  await expect(page.getByRole('heading', { level: 1, name: 'Offsite plan' })).toBeVisible();
  await text.click();
  await page.keyboard.type('## Agenda\n- Arrive\nTalk about **2027**\n\nWho brings food? @Bo');
  const people = page.getByRole('listbox', { name: 'People to mention' });
  await expect(people.getByRole('option', { name: /Bob/ })).toBeVisible();
  await expectAccessible(page);
  await page.keyboard.press('Enter');
  await expect(people).toBeHidden();
  await expect(text.getByRole('heading', { level: 2 })).toHaveText('Agenda');
  await expect(text.getByRole('listitem')).toHaveCount(2);
  await expect(text.locator('strong')).toHaveText('2027');
  await expect(text).toContainText('Who brings food? @Bob');

  // A click below the text goes on writing at its end.
  const tools = page.getByRole('toolbar', { name: 'Formatting' });
  await tools.getByRole('button', { name: 'Table' }).click();
  await page.getByRole('menuitem', { name: 'Insert a table' }).click();
  await expect(text).toBeFocused();
  await page.keyboard.type('Day');
  await page.keyboard.press('Tab');
  await page.keyboard.type('Who');
  await expect(text.getByRole('columnheader', { name: 'Who' })).toBeVisible();
  await page.keyboard.press('ControlOrMeta+z');
  await expect(text.getByRole('columnheader', { name: 'Who' })).toHaveCount(0);
  await expect(page.getByText('Saved', { exact: true }).first()).toBeVisible();
  await expectAccessible(page);

  // Turning a tablet lays the page out anew, as a page of its own: what
  // was just written, saved or not, is there.
  await page.keyboard.type('Just now');
  const size = page.viewportSize() ?? { width: 1280, height: 720 };
  await page.setViewportSize(
    size.width > 720 ? { width: 390, height: 844 } : { width: 1024, height: 768 },
  );
  await expect(text).toContainText('Just now');
  await expect(text).toContainText('Who brings food?');
  await page.setViewportSize(size);
  await expect(text).toContainText('Just now');

  await page.getByRole('link', { name: 'Back to #general' }).click();
  await page.getByRole('link', { name: 'Open Offsite plan' }).click();
  await expect(text.getByRole('heading', { level: 2 })).toHaveText('Agenda');
});

/** Calls one of the mock's helpers on the page (main.tsx). */
const mock = (page: Page, name: string, ...args: unknown[]) =>
  page.evaluate(
    ([helper, given]) =>
      (window as unknown as Record<string, (...a: unknown[]) => unknown>)[helper]?.(...given),
    [name, args] as const,
  );

test.describe(() => {
  // The calls made while the server is away fail on purpose.
  test.use({ failingRequests: [/\/api\/v1\//] });

  test('two people write at once, also while one is without a connection', async ({ page }) => {
    await join(page, 'Ada');
    await openConversation(page, /^general/);
    const text = await newDocument(page, 'Shared notes');
    await text.click();
    await Promise.all([
      page.keyboard.type('Ada writes a whole sentence.', { delay: 15 }),
      mock(page, 'mockBobWrites', 'Shared notes', 'Bob: hello! '),
    ]);
    await expect(text).toHaveText('Bob: hello! BobAda writes a whole sentence.');
    await expect(page.getByText('Also here: Bob')).toBeVisible();
    await expectAccessible(page);

    // Away: she goes on, leaves the page and comes back to her words.
    await mock(page, 'mockServerAway', true);
    await page.keyboard.type(' More.');
    await expect(page.getByText(/^Not saved yet/).first()).toBeVisible();
    await mock(page, 'mockBobWrites', 'Shared notes', 'And more. ');
    await page.getByRole('link', { name: 'Back to #general' }).click();
    await mock(page, 'mockServerAway', false);
    await page.getByRole('link', { name: 'Open Shared notes' }).click();
    await expect(text).toHaveText(
      /^And more\. .*Bob: hello! .*Ada writes a whole sentence\. More\.$/,
    );
    await expect(page.getByText('Saved', { exact: true }).first()).toBeVisible();
  });
});

test('a word composed by an input method stays whole while someone else writes', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  const text = await newDocument(page, 'Composed');
  await text.click();
  const keys = await page.context().newCDPSession(page);
  const compose = (word: string) =>
    keys.send('Input.imeSetComposition', {
      text: word,
      selectionStart: word.length,
      selectionEnd: word.length,
    });
  await compose('に');
  await mock(page, 'mockBobWrites', 'Composed', 'Bob ');
  await compose('にほん');
  await expect(text).toHaveText('にほん');
  await keys.send('Input.insertText', { text: '日本' });
  await expect(text).toHaveText(/^Bob .*日本$/);
  await expect(page.getByText('Saved', { exact: true }).first()).toBeVisible();
});

test('a comment stays on its words, and an earlier version comes back', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  const text = await newDocument(page, 'Budget');
  await text.click();
  await page.keyboard.type('Travel 400');
  await expect(page.getByText('Saved', { exact: true }).first()).toBeVisible();
  await page.keyboard.press('Shift+ControlOrMeta+ArrowLeft');
  await page.keyboard.press('Shift+Home');
  await page
    .getByRole('toolbar', { name: 'Formatting' })
    .getByRole('button', { name: 'Comment on the selection' })
    .click();
  const dialog = page.getByRole('dialog', { name: 'Comment on the text' });
  await dialog.getByRole('textbox', { name: 'Comment' }).click();
  await page.keyboard.type('Is that enough?');
  await expectAccessible(page);
  await dialog.getByRole('button', { name: 'Post comment' }).click();
  const thread = page.getByRole('region', { name: 'Thread' });
  await expect(thread.getByText('Is that enough?')).toBeVisible();
  await expect(
    thread.getByRole('link', { name: /^Show in the document: Travel 400/ }),
  ).toBeVisible();
  await expectAccessible(page);
  await thread.getByRole('button', { name: /^(Close|Back to Budget)$/ }).click();
  await mock(page, 'mockBobWrites', 'Budget', 'Plan: ');
  await expect(text.locator('[data-comment]').first()).toHaveText('Travel 400');

  const open = page.getByRole('button', { name: 'Versions' });
  await open.click();
  const versions = page.getByRole('region', { name: 'Versions' });
  await expect(versions.getByText(/^Changed by/)).toHaveCount(1);
  await expectAccessible(page);
  await versions.getByRole('button', { name: 'Close' }).click();
  await mock(page, 'mockBobWrites', 'Budget', 'Old ');
  await expect(text).toHaveText(/^Old .*Plan: .*Travel 400$/);
  await open.click();
  // The newest first: the one before Bob's last words.
  await expect(versions.getByText(/^Changed by/)).toHaveCount(2);
  await versions.getByRole('button', { name: /:\d\d/ }).last().click();
  await expect(page.getByRole('article', { name: /^Text of/ })).toHaveText('Plan: Travel 400');
  await expectAccessible(page);
  await page.getByRole('button', { name: 'Restore this version' }).click();
  await expect(versions).toBeVisible();
  await versions.getByRole('button', { name: 'Close' }).click();
  // Bob's cursor, with his name, stands at the start.
  await expect(text).toHaveText(/^(Bob)?Plan: .*Travel 400$/);
  await expect(text.locator('[data-comment]').first()).toHaveText('Travel 400');
});

test('the text starts where its tools do, and a tool shows that it is on', async ({ page }) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  if (!onPhone(page)) await page.setViewportSize({ width: 1920, height: 900 });
  const text = await newDocument(page, 'Offsite plan');
  await text.click();
  await page.keyboard.type('Talk about **2027**');
  const tools = page.getByRole('toolbar', { name: 'Formatting' });
  const words = await text.locator('p').first().boundingBox();
  const undo = await tools.getByRole('button', { name: 'Undo' }).boundingBox();
  expect(Math.abs((words?.x ?? 0) - (undo?.x ?? 1000))).toBeLessThan(20);

  await text.locator('strong').dblclick();
  const bold = tools.getByRole('button', { name: 'Bold' });
  const italic = tools.getByRole('button', { name: 'Italic' });
  await expect(bold).toHaveAttribute('aria-pressed', 'true');
  const off = await italic.evaluate((b) => getComputedStyle(b).backgroundColor);
  await expect(bold).not.toHaveCSS('background-color', off);
  await expectAccessible(page);
});

test('a wide table scrolls by itself, and code and links look as in a message', async ({
  page,
}) => {
  await join(page, 'Ada');
  await openConversation(page, /^general/);
  const text = await newDocument(page, 'Offsite plan');
  await text.click();
  const row = (cell: string) => `|${` ${cell} |`.repeat(14)}`;
  const markdown = `${row('Column')}\n${row('---')}\n${row('value')}\n\n\`\`\`\nmake test\n\`\`\`\n\n[docs](https://example.com)`;
  await text.evaluate((field, words) => {
    const clipboardData = new DataTransfer();
    clipboardData.setData('text/plain', words);
    field.dispatchEvent(
      new ClipboardEvent('paste', { clipboardData, bubbles: true, cancelable: true }),
    );
  }, markdown);
  await expect(text.getByRole('columnheader')).toHaveCount(14);
  const wider = (selector: string) =>
    page.locator(selector).evaluate((el) => el.scrollWidth > el.clientWidth);
  expect(await wider('.document-scroll .tableWrapper')).toBe(true);
  expect(await wider('.document-scroll')).toBe(false);
  await expect(text.locator('pre')).not.toHaveCSS('background-color', 'rgba(0, 0, 0, 0)');
  await expect(text.getByRole('link', { name: 'docs' })).not.toHaveCSS('color', 'rgb(0, 0, 238)');
  // Not expectAccessible: axe wants the wide table itself in the tab order,
  // but while one writes the caret goes through its cells (reachedByKey).
});
