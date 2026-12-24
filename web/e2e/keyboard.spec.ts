// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Locator, type Page } from '@playwright/test';

import { expect, test } from './test';
import { messageAction, openReleaseThread, send } from './chat';
import { openConversation, openStatus } from './navigation';
import { join } from './passkeys';

// iOS lays its keyboard over the page: the layout viewport keeps its
// height, and the visual viewport gets shorter and moves down the page to
// show the focused field. WebKit has no on-screen keyboard here, so the
// page's visualViewport plays one as iOS reports it: as short as what is
// left above the keyboard, and moved down as far as the focused field
// needs to clear it, at most the keyboard's height. It runs in the iphone
// project only (playwright.config.ts). What the screen shows is checked on
// the device itself; this checks that the app follows what iOS reports.

/** The keyboard and the bar above it on an iPhone 13. */
const keyboard = 336;

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    // The whole window until the keyboard comes in.
    let keyboard = 0;
    let moved = 0;
    // A Home Screen app's window reports itself shorter by the keyboard
    // too, a Safari tab's does not.
    let homeScreen = false;
    const own = Object.getOwnPropertyDescriptor(window, 'innerHeight');
    const screenHeight = () => (own?.get?.call(window) as number | undefined) ?? 0;
    Object.defineProperty(window, 'innerHeight', {
      get: () => screenHeight() - (homeScreen ? keyboard : 0),
    });
    // Accessors, which Object.assign would read once.
    const viewport = Object.defineProperties(new EventTarget(), {
      offsetLeft: { value: 0 },
      pageLeft: { value: 0 },
      pageTop: { value: 0 },
      scale: { value: 1 },
      offsetTop: { get: () => moved },
      width: { get: () => window.innerWidth },
      height: { get: () => screenHeight() - keyboard },
    });
    Object.defineProperty(window, 'visualViewport', { value: viewport });
    Object.assign(window, {
      asHomeScreenApp: () => {
        homeScreen = true;
        // How iOS tells the page that it runs as one.
        Object.defineProperty(navigator, 'standalone', { value: true });
      },
      typeOn: (height: number) => {
        keyboard = height;
        const field = document.activeElement?.getBoundingClientRect().bottom ?? 0;
        moved = Math.min(height, Math.max(0, field - (screenHeight() - height)));
        viewport.dispatchEvent(new Event('resize'));
        viewport.dispatchEvent(new Event('scroll'));
      },
    });
  });
});

/** An iPhone's Home Screen app: the status bar above it, the home
 * indicator below, and a window that reports itself shorter by the
 * keyboard. WebKit here has no insets, so they are set where the app
 * reads them. */
async function homeScreenApp(page: Page) {
  await page.evaluate(() => {
    (window as unknown as { asHomeScreenApp: () => void }).asHomeScreenApp();
    document.documentElement.style.setProperty('--aiyori-safe-top', '47px');
    document.documentElement.style.setProperty('--di-safe-bottom', '34px');
  });
}

/** Brings the keyboard in, moving the visual viewport as iOS does. */
async function openKeyboard(page: Page) {
  await page.evaluate((height) => {
    (window as unknown as { typeOn: (h: number) => void }).typeOn(height);
  }, keyboard);
}

/** Ada in #engineering, typing in its composer with the keyboard in. */
async function typeInEngineering(page: Page) {
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  const composer = page.getByRole('textbox', { name: 'Message #engineering' });
  await composer.tap();
  await openKeyboard(page);
  return composer;
}

/** What shows above the keyboard, in the page's coordinates. */
function visibleArea(page: Page) {
  return page.evaluate(() => {
    const top = window.visualViewport?.offsetTop ?? 0;
    return { top, bottom: top + (window.visualViewport?.height ?? 0) };
  });
}

/** Sends text in #engineering as Ada and starts editing it. */
async function editInEngineering(page: Page, text: string) {
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  const feed = page.getByRole('feed', { name: 'Messages' });
  const composer = page.getByRole('textbox', { name: 'Message #engineering' });
  await composer.fill(text);
  await send(page, composer);
  await messageAction(
    page,
    feed.getByRole('article').filter({ hasText: text.slice(0, 10) }),
    'Edit',
  );
  return feed;
}

/** The field and the messages above it are inside what is visible above
 * the keyboard, the messages still scroll, and the page has no empty room
 * below to scroll into. */
async function expectAboveKeyboard(page: Page, field: Locator, feed: Locator) {
  const visible = await visibleArea(page);
  await expect(field).toBeFocused();
  await expect
    .poll(async () => {
      const box = await field.boundingBox();
      return box !== null && box.y >= visible.top && box.y + box.height <= visible.bottom;
    })
    .toBe(true);
  const frame = await feed.boundingBox();
  expect(frame && frame.y >= visible.top && frame.height > 0).toBe(true);
  expect(await feed.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(true);
  expect(
    await page.evaluate(
      () => document.documentElement.scrollHeight <= document.documentElement.clientHeight,
    ),
  ).toBe(true);
}

test('editing a reply in a thread keeps the field and the replies above the keyboard', async ({
  page,
}) => {
  await join(page, 'Ada');
  const thread = await openReleaseThread(page);
  const composer = thread.getByLabel('Message the thread');
  await composer.fill('On it');
  await send(page, composer);
  const replies = thread.getByRole('feed', { name: 'Replies' });
  await messageAction(page, replies.getByRole('article').filter({ hasText: 'On it' }), 'Edit');
  await openKeyboard(page);
  await expectAboveKeyboard(page, page.getByLabel('Edit message'), replies);
});

test('editing a message in a channel keeps the field and the messages above the keyboard', async ({
  page,
}) => {
  const feed = await editInEngineering(page, 'Ship it');
  await openKeyboard(page);
  await expectAboveKeyboard(page, page.getByLabel('Edit message'), feed);
});

/** A message longer than the edit field shows. */
const words = 'and then the release notes, the changelog and the screenshots ';
const longText = `First line of a long one, ${words.repeat(24)}last words`;

/** The long message being edited shows from its first line below the
 * header, its editor at its start, Save and Cancel above the keyboard, and
 * the caret at its end, where typing goes on and the editor follows. */
async function expectLongEditShown(page: Page, feed: Locator) {
  const field = page.getByLabel('Edit message');
  const visible = await visibleArea(page);
  await expect(field).toBeFocused();
  const message = feed.getByRole('article').filter({ has: field });
  const save = page.getByRole('button', { name: 'Save', exact: true });
  const cancel = page.getByRole('button', { name: 'Cancel', exact: true });
  // Read together and polled: the virtualizer can still move the feed
  // after its first measure, and a later correction must not slip past.
  await expect
    .poll(async () => {
      const [frame, box, ...buttons] = await Promise.all([
        feed.boundingBox(),
        message.boundingBox(),
        save.boundingBox(),
        cancel.boundingBox(),
      ]);
      return (
        frame !== null &&
        box !== null &&
        box.y >= frame.y - 1 &&
        box.y >= visible.top &&
        buttons.every((b) => b !== null && b.y + b.height <= visible.bottom)
      );
    })
    .toBe(true);
  // Only the feed scrolled to it, not the page, which iOS keeps over the
  // keyboard: the design system scrolls the form into view first.
  expect(await page.evaluate(() => document.scrollingElement?.scrollTop ?? 0)).toBe(0);
  expect(await field.evaluate((el) => el.scrollHeight > el.clientHeight)).toBe(true);
  expect(await field.evaluate((el) => el.scrollTop)).toBe(0);
  expect(
    await page.evaluate(() => {
      const caret = window.getSelection();
      const text = caret?.focusNode?.textContent ?? '';
      return (
        caret?.isCollapsed === true &&
        text.endsWith('last words') &&
        caret.focusOffset === text.length
      );
    }),
  ).toBe(true);
  await page.keyboard.type('!');
  await expect.poll(() => field.evaluate((el) => el.scrollTop)).toBeGreaterThan(0);
}

// The view followed the caret at the end, so a long message's first lines
// were hidden; then the virtualizer moved it back down after the edit
// form had scrolled it, and Save and Cancel went under the keyboard.
test('editing a long message shows it from its first line, the caret at its end', async ({
  page,
}) => {
  const feed = await editInEngineering(page, longText);
  await openKeyboard(page);
  await expectLongEditShown(page, feed);
});

// An edit started while typing in the composer: as on an iPhone, the action
// sheet takes the keyboard away and the editor brings it back, so the edit
// starts from a keyboard that comes in again, not one that stayed in.
test('an edit started while typing in the composer shows the long message from its first line', async ({
  page,
}) => {
  const composer = await typeInEngineering(page);
  const feed = page.getByRole('feed', { name: 'Messages' });
  await composer.fill(longText);
  await send(page, composer);
  await messageAction(
    page,
    feed.getByRole('article').filter({ hasText: longText.slice(0, 10) }),
    'Edit',
  );
  await expectLongEditShown(page, feed);
});

// iOS 26 can leave the visual viewport short after the keyboard went
// (WebKit bug 297779). Turned then, the phone has no keyboard to count
// until a field brings one; the window's full height must not count the
// short viewport as one.
test('a viewport left short and turned counts no keyboard', async ({ page }) => {
  const composer = await typeInEngineering(page);
  const root = page.locator('html');
  await expect(root).toHaveAttribute('data-keyboard', '');
  // The keyboard goes, the viewport stays short.
  await composer.evaluate((el) => {
    el.blur();
  });
  await expect(root).not.toHaveAttribute('data-keyboard');
  const size = page.viewportSize();
  if (!size) throw new Error('no viewport');
  await page.setViewportSize({ width: size.height, height: size.width });
  await page.evaluate(() => window.visualViewport?.dispatchEvent(new Event('resize')));
  // Focused, but no keyboard came in yet.
  await composer.focus();
  await page.evaluate(
    () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
  );
  await expect(root).not.toHaveAttribute('data-keyboard');
});

test('the composer and the messages stay above the keyboard', async ({ page }) => {
  const composer = await typeInEngineering(page);
  await expectAboveKeyboard(page, composer, page.getByRole('feed', { name: 'Messages' }));
});

// The composer stood on the screen's height and insets, which on an
// iPhone are not where the keyboard starts: it ended under the keyboard.
for (const where of ['channel', 'thread'] as const)
  test(`in a Home Screen app the ${where}'s composer and its action button stand on the keyboard`, async ({
    page,
  }) => {
    await join(page, 'Ada');
    await homeScreenApp(page);
    const pane: Page | Locator = where === 'thread' ? await openReleaseThread(page) : page;
    if (where === 'channel') await openConversation(page, /^engineering/);
    const composer = pane.getByRole('textbox', {
      name: where === 'thread' ? 'Message the thread' : 'Message #engineering',
    });
    await composer.tap();
    await openKeyboard(page);
    const feed = pane.getByRole('feed', { name: where === 'thread' ? 'Replies' : 'Messages' });
    await expectAboveKeyboard(page, composer, feed);
    // The empty draft's action button: Dictate where the browser recognises
    // speech, else Send, greyed; where Send comes.
    const send = await pane.getByRole('button', { name: /^(Dictate|Send)$/ }).boundingBox();
    const bottom = await page.evaluate(
      () => (window.visualViewport?.offsetTop ?? 0) + (window.visualViewport?.height ?? 0),
    );
    expect(send && send.y + send.height <= bottom).toBe(true);
    const more = await pane.getByRole('button', { name: 'Add', exact: true }).boundingBox();
    expect(more && more.y + more.height <= bottom).toBe(true);
    const form = await composer.evaluate((el) => el.closest('form')?.getBoundingClientRect());
    expect(form && Math.abs(form.bottom - bottom) <= 1).toBe(true);
  });

test('with the keyboard open a thread shows its newest reply, not its first message', async ({
  page,
}) => {
  await join(page, 'Ada');
  const thread = await openReleaseThread(page);
  const composer = thread.getByLabel('Message the thread');
  await composer.tap();
  await openKeyboard(page);
  const replies = thread.getByRole('feed', { name: 'Replies' });
  await expectAboveKeyboard(page, composer, replies);
  await expect(replies.getByRole('article').last()).toBeInViewport();
});

test("a dialog's field stays in view above the keyboard and above the dialog's actions", async ({
  page,
}) => {
  await join(page, 'Ada');
  const dialog = await openStatus(page, 'Ada');
  const field = dialog.getByLabel('What are you up to?');
  await field.tap();
  await openKeyboard(page);
  const save = dialog.getByRole('button', { name: 'Save status' });
  await expect
    .poll(async () => {
      const [box, actions] = await Promise.all([field.boundingBox(), save.boundingBox()]);
      return box !== null && actions !== null && box.y + box.height <= actions.y;
    })
    .toBe(true);
  await expect(field).toBeInViewport();
});
