// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Locator, type Page } from '@playwright/test';

import { expect, test } from './test';
import { finger, longPress } from './chat';
import { openConversation } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// A message by touch: a long press opens its action sheet, a swipe to the
// right replies, a tap shows nothing on it, a mention's chip alone opens
// its card, and every target is a finger's. In the phone and iphone
// projects (playwright.config.ts).

async function openNiceFind(page: Page) {
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  const message = page
    .getByRole('feed', { name: 'Messages' })
    .getByRole('article')
    .filter({ hasText: 'Nice find' });
  // The text shows as written until the Markdown renderer has loaded;
  // its mention chips say it has, and the message keeps its size.
  await expect(message.getByRole('button', { name: '@Devika Rao' })).toBeVisible();
  await message.scrollIntoViewIfNeeded();
  return message;
}

test('a long press on a message opens its actions, a reaction among them', async ({ page }) => {
  const message = await openNiceFind(page);
  await longPress(page, message.getByText(/could you review it/));
  const sheet = page.getByRole('dialog', { name: 'Message actions' });
  await expect(sheet.getByRole('menuitem', { name: 'Forward…' })).toBeVisible();
  await sheet.getByRole('button', { name: 'React with thumbs up' }).tap();
  await expect(sheet).toBeHidden();
  await expect(message.getByRole('button', { name: /reacted with thumbs up/ })).toBeVisible();
});

test("only a mention's chip opens the person's card; a long press on it opens the actions", async ({
  page,
}) => {
  const message = await openNiceFind(page);
  const chip = message.getByRole('button', { name: '@Devika Rao' });
  const card = page.getByRole('link', { name: 'View profile' });
  // The middle of the text is beside the chip, where WebKit would move the
  // tap to it: the message takes it, and nothing opens or shows.
  await message.getByText(/could you review it/).tap();
  await expect(page.getByRole('dialog', { name: 'Message actions' })).toBeHidden();
  await expect(card).toBeHidden();

  await chip.tap();
  await expect(card).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(card).toBeHidden();

  await longPress(page, chip);
  await expect(card).toBeHidden();
});

test('a tap shows nothing on a message; its hidden button is there for VoiceOver and a keyboard', async ({
  page,
  browserName,
}) => {
  const message = await openNiceFind(page);
  const button = message.getByRole('button', { name: 'Message actions' });
  // Whether the eye sees it: what is drawn at its middle is the button.
  const seen = () =>
    button.evaluate((b) => {
      const box = b.getBoundingClientRect();
      const top = document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2);
      return b.contains(top);
    });
  const height = (await message.boundingBox())?.height;
  await message.getByText(/could you review it/).tap();
  // Clipped away, yet in the accessibility tree; the message keeps
  // its height.
  expect(await seen()).toBe(false);
  expect((await message.boundingBox())?.height).toBe(height);
  await expect(page.getByRole('dialog', { name: 'Message actions' })).toBeHidden();

  // A keyboard (an iPad's) reaches it; focused, it shows over the corner.
  // Safari moves to a button with Option-Tab, or Tab with Full Keyboard
  // Access on.
  const tab = browserName === 'webkit' ? 'Alt+Tab' : 'Tab';
  await message.focus();
  for (let i = 0; i < 10 && !(await button.evaluate((b) => b === document.activeElement)); i++)
    await page.keyboard.press(tab);
  await expect(button).toBeFocused();
  expect(await seen()).toBe(true);
  await expectAccessible(page);
  await page.keyboard.press('Enter');
  await expect(page.getByRole('dialog', { name: 'Message actions' })).toBeVisible();
});

/** The size a finger can hit: the element's box, or the target its ::after
 * spreads around it when that is larger (styles.css). */
function hitArea(target: Locator) {
  return target.evaluate((el) => {
    const box = el.getBoundingClientRect();
    const around = getComputedStyle(el, '::after');
    const wide = around.content === 'none' ? 0 : parseFloat(around.width) || 0;
    const tall = around.content === 'none' ? 0 : parseFloat(around.height) || 0;
    return { width: Math.max(box.width, wide), height: Math.max(box.height, tall) };
  });
}

test('what a finger aims at in a conversation is 44 px at least', async ({ page }) => {
  const message = await openNiceFind(page);
  // The header, the message's reactions, the names, avatars and
  // mentions, and the profile card's buttons.
  await message.getByRole('button', { name: '@Devika Rao' }).tap();
  await expect(page.getByRole('link', { name: 'View profile' })).toBeVisible();
  const targets = page
    .locator('.chat-head')
    .getByRole('button')
    .or(page.getByRole('link', { name: /^Back to / }))
    .or(page.locator('.reactions').getByRole('button'))
    .or(page.locator('.profile-trigger'))
    .or(page.locator('.md a'))
    .or(page.getByRole('link', { name: 'View profile' }))
    .or(page.getByRole('button', { name: 'Add', exact: true }))
    .or(page.getByRole('button', { name: /^(Emoji and GIF|Insert an emoji)$/ }))
    .or(page.getByRole('button', { name: 'Dictate', exact: true }))
    .or(page.getByRole('button', { name: 'Send', exact: true }));
  for (const target of await targets.all()) {
    if (!(await target.isVisible())) continue;
    const area = await hitArea(target);
    const name = (await target.getAttribute('aria-label')) ?? (await target.textContent()) ?? '';
    expect(area.width, name).toBeGreaterThanOrEqual(44);
    expect(area.height, name).toBeGreaterThanOrEqual(44);
  }
});

test('the receipt of a forward is shown and announced', async ({ page }) => {
  const message = await openNiceFind(page);
  // Counted without a dialog, which holds a region of its own while open.
  const regions = page.locator('[role="status"][aria-live="polite"]');
  const before = await regions.count();
  await longPress(page, message.getByText(/could you review it/));
  await page.getByRole('menuitem', { name: 'Forward…' }).tap();
  const dialog = page.getByRole('dialog', { name: 'Forward message' });
  await dialog.getByRole('combobox', { name: 'To conversations' }).fill('gen');
  await page.getByRole('option', { name: /general/ }).tap();
  await dialog.getByRole('button', { name: 'Forward', exact: true }).tap();
  // The receipt comes into a live region that was there before it came.
  const region = page.getByRole('status').filter({ hasText: 'Message forwarded' });
  await expect(region).toBeInViewport();
  await expect(region).toHaveAttribute('aria-live', 'polite');
  await expect(regions).toHaveCount(before);
});

// On an iPhone a conversation could be dragged sideways and sprang back:
// something in it was wider than the screen.
test('a conversation and its thread never scroll sideways, whatever their messages hold', async ({
  page,
}) => {
  const wide = [
    `See https://example.org/${'a-long-path-without-a-break/'.repeat(6)}index.html`,
    '',
    '```',
    `const line = call(${'anArgument, '.repeat(12)}theLast);`,
    '```',
    '',
    `| ${'A column | '.repeat(8)}`,
    `| ${'--- | '.repeat(8)}`,
    `| ${'a long cell value | '.repeat(8)}`,
  ].join('\n');
  await join(page, 'Ada');
  await openConversation(page, /^engineering/);
  // Posted as a client would, a message and a reply to it.
  await page.evaluate(
    async ({ channel, markdown }) => {
      const post = async (body: object) => {
        const response = await fetch(`/api/v1/channels/${channel}/messages`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(body),
        });
        return ((await response.json()) as { id: string }).id;
      };
      await post({ markdown, threadRootId: await post({ markdown }) });
    },
    { channel: new URL(page.url()).pathname.split('/')[2] ?? '', markdown: wide },
  );
  const feed = page.getByRole('feed', { name: 'Messages' });
  const table = page.getByRole('table').filter({ hasText: 'A column' });
  await expect(feed.locator(table)).toBeVisible();
  expect(await sideways(page)).toEqual({ scrollers: [], page: 0 });
  await feed.getByRole('button', { name: '1 reply' }).last().tap();
  const replies = page.getByRole('feed', { name: 'Replies' });
  await expect(replies.locator(table)).toHaveCount(2);
  expect(await sideways(page)).toEqual({ scrollers: [], page: 0 });
  // Nor does the reply's composer, with a word longer than its line and
  // its "+" sheet open.
  const thread = page.getByRole('region', { name: 'Thread' });
  await thread.getByRole('textbox', { name: 'Message the thread' }).fill('unbroken'.repeat(20));
  expect(await sideways(page)).toEqual({ scrollers: [], page: 0 });
  await thread.getByRole('button', { name: 'Add', exact: true }).tap();
  await expect(page.getByRole('dialog', { name: 'Add', exact: true })).toBeVisible();
  expect(await sideways(page)).toEqual({ scrollers: [], page: 0 });
});

/** What scrolls sideways other than a code block, and how much wider the
 * page is than the screen. */
function sideways(page: Page) {
  return page.evaluate(() => ({
    scrollers: [...document.querySelectorAll('.phone-app *')]
      .filter((el) => /(auto|scroll)/.test(getComputedStyle(el).overflowX))
      .filter((el) => el.scrollWidth > el.clientWidth && el.tagName !== 'PRE')
      .map((el) => el.className),
    page: document.documentElement.scrollWidth - document.documentElement.clientWidth,
  }));
}

test('a swipe to the right replies in the thread, its field focused, in a channel and a direct conversation', async ({
  page,
}) => {
  const message = await openNiceFind(page);
  const text = message.getByText(/could you review it/);
  const swipe = await finger(page, text);
  await swipe.move(90, 4);
  // Held past the threshold: the arrow is filled, nothing widens the page.
  await expect(message.locator('.msg')).toHaveClass(/is-armed/);
  await expect(message.locator('.msg-swipe')).toBeVisible();
  expect(await sideways(page)).toEqual({ scrollers: [], page: 0 });
  await swipe.up();
  const thread = page.getByRole('region', { name: 'Thread' });
  await expect(thread.getByRole('textbox', { name: 'Message the thread' })).toBeFocused();
  await expect(thread.getByRole('feed', { name: 'Replies' })).toContainText('Nice find');
  await expect(page.getByRole('dialog', { name: 'Message actions' })).toBeHidden();

  await openConversation(page, /^Bob/);
  const ask = page
    .getByRole('feed', { name: 'Messages' })
    .getByRole('article')
    .filter({ hasText: 'The signing key expires today' });
  const direct = await finger(page, ask.getByText(/signing key/));
  await direct.move(90, 0);
  await direct.up();
  await expect(thread.getByRole('textbox', { name: 'Message the thread' })).toBeFocused();
  await expect(thread.getByRole('feed', { name: 'Replies' })).toContainText('signing key');
});

test('a vertical drag scrolls and a short swipe springs back; neither replies', async ({
  page,
}) => {
  const message = await openNiceFind(page);
  const text = message.getByText(/could you review it/);
  const row = message.locator('.msg');
  const scrolled = () =>
    message.evaluate((el) => {
      let s = el.parentElement;
      while (s && !/(auto|scroll)/.test(getComputedStyle(s).overflowY)) s = s.parentElement;
      return s?.scrollTop ?? 0;
    });
  const before = await scrolled();
  const drag = await finger(page, text);
  await drag.move(30, 160);
  await expect(row).not.toHaveClass(/is-swiping/);
  await drag.up();
  // Dispatched touches (WebKit) do not scroll; the real ones do.
  if (page.context().browser()?.browserType().name() === 'chromium')
    await expect.poll(scrolled).toBeLessThan(before);

  await message.scrollIntoViewIfNeeded();
  const left = (await text.boundingBox())?.x;
  const short = await finger(page, text);
  await short.move(40, 0);
  await expect(row).toHaveClass(/is-swiping/);
  await expect(row).not.toHaveClass(/is-armed/);
  await short.up();
  await expect(row).not.toHaveClass(/is-swiping|is-settling/);
  expect((await text.boundingBox())?.x).toBe(left);
  expect(new URL(page.url()).searchParams.get('thread')).toBeNull();
  expect(await sideways(page)).toEqual({ scrollers: [], page: 0 });
});

// On an iPhone the whole page sprang at its top and bottom, and once it
// had, a swipe in the feed moved the page instead of the messages; after
// "Jump to newest" the newest message drew a focus ring. The page is
// never taller than the screen and never scrolls, every scroller keeps
// its swipes, nothing lies over the feed, and a swipe scrolls it.
test('only the feed scrolls, never the page: after opening, jumping, selecting, a sheet and typing', async ({
  page,
}) => {
  const message = await openNiceFind(page);
  const feed = page.getByRole('feed', { name: 'Messages' });
  // The feed is its own scroller.
  const frame = feed;
  await expectStill(page, frame);

  await frame.evaluate((el) => {
    el.scrollTop = 0;
  });
  await page.getByRole('button', { name: 'Jump to newest' }).tap();
  const end = () => frame.evaluate((el) => el.scrollHeight - el.clientHeight - el.scrollTop);
  await expect.poll(end).toBeLessThan(2);
  // No message shows a focus ring after a tap.
  await expect(feed.locator('article:focus-visible')).toHaveCount(0);
  await expectStill(page, frame);
  await expectSwipeScrolls(page, frame, feed);

  await message.scrollIntoViewIfNeeded();
  await message.getByText(/could you review it/).tap();
  await message.focus();
  await expectStill(page, frame);
  await expectSwipeScrolls(page, frame, feed);

  await message.scrollIntoViewIfNeeded();
  await longPress(page, message.getByText(/could you review it/));
  const sheet = page.getByRole('dialog', { name: 'Message actions' });
  await expect(sheet).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(sheet).toBeHidden();
  await expectStill(page, frame);
  await expectSwipeScrolls(page, frame, feed);

  await page.getByRole('textbox', { name: 'Message #engineering' }).tap();
  await expectStill(page, frame);
});

/** A finger drawn down the feed scrolls it up, in Chromium, whose touches
 * are real; WebKit's dispatched ones do not scroll. */
async function expectSwipeScrolls(page: Page, frame: Locator, feed: Locator) {
  if (page.context().browser()?.browserType().name() !== 'chromium') return;
  await frame.evaluate((el) => {
    el.scrollTop = el.scrollHeight;
  });
  const top = await frame.evaluate((el) => el.scrollTop);
  const drag = await finger(page, feed.getByRole('article').last());
  await drag.move(0, 200);
  await drag.up();
  await expect.poll(() => frame.evaluate((el) => el.scrollTop)).toBeLessThan(top);
  await expectStill(page, frame);
}

/** The page is the screen's height and at its top; neither it nor its
 * body springs; no scroller that scrolls up and down hands its swipes on;
 * and what a finger at the feed's middle touches is the feed's. */
async function expectStill(page: Page, frame: Locator) {
  const state = await frame.evaluate((feed) => {
    const root = document.scrollingElement ?? document.documentElement;
    const box = feed.getBoundingClientRect();
    const hit = document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2);
    const vertical = (el: Element) =>
      !/(auto|scroll)/.test(getComputedStyle(el).overflowX) || el.scrollHeight > el.clientHeight;
    return {
      top: root.scrollTop,
      height: root.scrollHeight - window.innerHeight,
      springs: [document.documentElement, document.body].map(
        (el) => getComputedStyle(el).overscrollBehaviorY,
      ),
      chaining: [...document.querySelectorAll('body *')]
        .filter((el) => /(auto|scroll)/.test(getComputedStyle(el).overflowY))
        .filter((el) => vertical(el) && getComputedStyle(el).overscrollBehaviorY === 'auto')
        .map((el) => el.className),
      hit: hit !== null && feed.contains(hit) ? 'feed' : (hit?.className ?? 'nothing'),
    };
  });
  expect(state).toEqual({
    top: 0,
    height: 0,
    springs: ['none', 'none'],
    chaining: [],
    hit: 'feed',
  });
}
