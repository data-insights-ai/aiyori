// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, type Locator, type Page } from '@playwright/test';

import { onPhone, openConversation } from './navigation';

/** Opens #engineering and its release thread (src/features/chat/mocks/chatSeed.ts) and
 * returns the thread's region. */
export async function openReleaseThread(page: Page) {
  await openConversation(page, /^engineering/);
  await page.getByRole('button', { name: '4 replies' }).click();
  return page.getByRole('region', { name: 'Thread' });
}

/** Shows a message's actions at a desk by pointing at it; a phone shows
 * nothing on the message, a long press opens its sheet. */
export async function showActions(page: Page, message: Locator) {
  if (!onPhone(page)) await message.hover();
}

/** A finger resting on target until the action sheet opens, then lifted. */
export async function longPress(page: Page, target: Locator) {
  const box = await target.boundingBox();
  if (!box) throw new Error('the target has no box');
  const touches = [{ identifier: 0, clientX: box.x + 2, clientY: box.y + 2 }];
  await target.dispatchEvent('touchstart', { touches, changedTouches: touches });
  await expect(page.getByRole('dialog', { name: 'Message actions' })).toBeVisible();
  await target.dispatchEvent('touchend', { touches: [], changedTouches: touches });
}

/** Opens a message's actions that are not on its bar: at a desk its "…"
 * menu, on a phone the action sheet a long press on its text opens. */
async function openMore(page: Page, message: Locator) {
  if (onPhone(page)) {
    await longPress(page, message.getByRole('paragraph').first());
    return page.getByRole('dialog', { name: 'Message actions' });
  }
  await message.hover();
  await message.getByRole('button', { name: 'More actions' }).click();
  return page;
}

/** Presses a button of a message's actions: in its bar at a desk; on a
 * phone, in the action sheet, which holds them all. */
export async function messageButton(page: Page, message: Locator, name: string) {
  if (onPhone(page)) {
    await (await openMore(page, message)).getByRole('button', { name }).click();
    return;
  }
  await message.hover();
  await message.getByRole('button', { name }).click();
}

/** Chooses an action in a message's "…" menu, as a person does: at a desk
 * point at the message and open "More actions", on a phone press and hold
 * it; then pick the item. */
export async function messageAction(page: Page, message: Locator, action: string) {
  await (
    await openMore(page, message)
  )
    .getByRole('menu', { name: 'More actions' })
    .getByRole('menuitem', { name: action, exact: true })
    .click();
}

/** Chooses an item of a conversation's menu, which its name in the header
 * opens. */
async function channelAction(page: Page, title: string, action: string | RegExp) {
  await page.getByRole('heading', { level: 1 }).getByRole('button', { name: title }).click();
  await page.getByRole('menu').getByRole('menuitem', { name: action }).click();
}

/** Closes the open thread: its Close beside the channel, its back arrow
 * on a phone. */
export async function closeThread(page: Page) {
  const thread = page.getByRole('region', { name: 'Thread' });
  await thread.getByRole('button', { name: /^(Close|Back to )/ }).click();
  await expect(thread).toBeHidden();
}

/** Opens the open conversation's pinned messages and returns their
 * dialog: the header's button at a desk, the conversation's menu on a
 * phone, whose header has no room for it. */
export async function openPinned(page: Page, title: string) {
  const name = /pinned messages/i;
  if (onPhone(page)) await channelAction(page, title, name);
  else await page.getByRole('main').getByRole('button', { name }).click();
  const dialog = page.getByRole('dialog', { name: `Pinned in ${title}` });
  await expect(dialog).toBeVisible();
  return dialog;
}

/** Moves the focus in an open menu down to an item by the arrow keys, as
 * a keyboard user does, wherever the item sits. */
export async function arrowTo(page: Page, menu: Locator, name: string) {
  const item = menu.getByRole('menuitem', { name });
  const items = await menu.getByRole('menuitem').count();
  for (let i = 0; i < items && !(await item.evaluate((el) => el === document.activeElement)); i++)
    await page.keyboard.press('ArrowDown');
  await expect(item).toBeFocused();
}

/** Opens a tab of the open conversation's details from its header: at a
 * desk the details page with the tab, on a phone the tab as a screen of its
 * own, headed by its name. */
export async function openDetails(page: Page, tab: string) {
  await page.getByRole('main').getByRole('link', { name: 'Details', exact: true }).click();
  await page.getByRole('link', { name: tab, exact: true }).click();
  const heading = new RegExp(`^(Details of |${tab}$)`);
  await expect(page.getByRole('heading', { name: heading, level: 1 })).toBeVisible();
}

/** Sends what a composer holds: Enter at a desk; on a phone, where Enter
 * adds a line, a tap on its Send button. A tap, as a finger gives it:
 * a click presses and lifts the mouse in two steps, and the composer's
 * blur between them may let the keyboard go and move Send away before
 * the mouse lifts, so the click lands beside it and nothing is sent. */
export async function send(page: Page, composer: Locator) {
  if (onPhone(page)) await page.getByRole('button', { name: 'Send', exact: true }).tap();
  else await composer.press('Enter');
}

/** The tools of the composer in scope (a channel's or a thread's) that
 * add to a message: attaching, sending later, priority, draft help. Its
 * "+" opens them, at a desk in a panel beside it, on a phone in a sheet. */
async function composerTools(page: Page, scope: Page | Locator = page) {
  await scope.getByRole('button', { name: 'Add', exact: true }).click();
  const sheet = page.getByRole('dialog', { name: 'Add', exact: true });
  await expect(sheet).toBeVisible();
  return sheet;
}

/** Uses a tool of the composer in scope (composerTools). */
export async function composerTool(page: Page, scope: Page | Locator, name: string) {
  await (await composerTools(page, scope)).getByRole('button', { name, exact: true }).click();
}

/** Attaches file with the composer's tool and sends it with text, once
 * it is ready. */
export async function sendFile(
  page: Page,
  composer: Locator,
  file: { name: string; mimeType: string; buffer: Buffer },
  text: string,
) {
  const chooser = page.waitForEvent('filechooser');
  await composerTool(page, page, 'Attach files');
  await (await chooser).setFiles(file);
  await expect(
    page.getByRole('list', { name: 'Files for this message' }).getByText('ready'),
  ).toBeVisible();
  await composer.fill(text);
  await send(page, composer);
}

/** Opens the smiley's picker of the composer in scope and returns it:
 * the tabs Emoji and GIF while GIF search is on, else the emoji alone; at
 * a desk a panel beside it, on a phone a sheet. */
export async function openPicker(page: Page, scope: Page | Locator = page) {
  const name = /^(Emoji and GIF|Insert an emoji)$/;
  await scope.getByRole('button', { name }).click();
  const picker = page.getByRole('dialog', { name });
  await expect(picker).toBeVisible();
  return picker;
}

/** The format bar over a message field's text: it shows while text is
 * selected, so this selects the whole text of `field`. */
export async function formatting(page: Page, field: Locator) {
  await field.focus();
  await page.keyboard.press('ControlOrMeta+a');
  const bar = page.getByRole('toolbar', { name: 'Formatting' });
  await expect(bar).toBeVisible();
  return bar;
}

/** Scrolls a feed to its top or its end with the mouse wheel, as far as
 * it goes, as a reader flings it. */
export async function scrollFeed(page: Page, feed: Locator, to: 'top' | 'end') {
  const box = await feed.boundingBox();
  if (!box) throw new Error('the feed has no box');
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  const height = await feed.evaluate((el) => el.scrollHeight);
  await page.mouse.wheel(0, to === 'top' ? -height : height);
}

/** A finger put on `target`, 16 px inside its start and halfway down,
 * that moves and lifts. In Chromium real touches through the DevTools
 * protocol, so the browser scrolls and touch-action applies; WebKit has no
 * such way, and gets the touch events dispatched on the target. */
export async function finger(page: Page, target: Locator) {
  const box = await target.boundingBox();
  if (!box) throw new Error('the target has no box');
  let at = { x: box.x + 16, y: box.y + box.height / 2 };
  const chromium = page.context().browser()?.browserType().name() === 'chromium';
  const cdp = chromium ? await page.context().newCDPSession(page) : undefined;
  const touch = async (type: 'Start' | 'Move' | 'End') => {
    const points = type === 'End' ? [] : [at];
    if (cdp) {
      await cdp.send('Input.dispatchTouchEvent', { type: `touch${type}`, touchPoints: points });
      return;
    }
    const touches = points.map((p) => ({ identifier: 0, clientX: p.x, clientY: p.y }));
    const changed = [{ identifier: 0, clientX: at.x, clientY: at.y }];
    await target.dispatchEvent(`touch${type.toLowerCase()}`, { touches, changedTouches: changed });
  };
  await touch('Start');
  return {
    /** Moves it by dx, dy from where it is, in steps as a finger does. */
    move: async (dx: number, dy: number, steps = 8) => {
      const from = at;
      for (let i = 1; i <= steps; i++) {
        at = { x: from.x + (dx * i) / steps, y: from.y + (dy * i) / steps };
        await touch('Move');
      }
    },
    up: () => touch('End'),
  };
}

/** Starts a poll from the composer's "+" (its dialog, POLL-4) with the
 * question and options, and returns the poll's group in the feed. */
export async function startPoll(
  page: Page,
  question: string,
  options: string[],
  choose: (dialog: Locator) => Promise<void> = () => Promise.resolve(),
) {
  await composerTool(page, page, 'Poll…');
  const dialog = page.getByRole('dialog', { name: 'New poll' });
  await dialog.getByRole('textbox', { name: 'Question' }).fill(question);
  for (const [i, option] of options.entries()) {
    if (i >= 2) await dialog.getByRole('button', { name: 'Add option' }).click();
    await dialog.getByRole('textbox', { name: `Option ${String(i + 1)}` }).fill(option);
  }
  await choose(dialog);
  await dialog.getByRole('button', { name: 'Post poll' }).click();
  await expect(dialog).toBeHidden();
  const choices = page.getByRole('group', { name: question });
  await expect(choices).toBeVisible();
  return page.getByRole('group', { name: /^Poll from / }).filter({ has: choices });
}
