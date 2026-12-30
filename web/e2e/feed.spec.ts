// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Locator, type Page } from '@playwright/test';

import { expect, test } from './test';
import { messageAction, scrollFeed } from './chat';
import { onPhone } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// #general of the chat mock (src/features/chat/mocks/chatSeed.ts); its first message is Bob's welcome.
const general = '0193a5d0-0000-7000-9000-000000000001';
const welcome = '0193a5d0-0000-7000-9000-000000000002';
// #engineering, and its first message: Bob's release, a tall one.
const engineering = '0193a5d0-0000-7000-9000-000000000006';
const release = '0193a5d0-0000-7000-9000-000000000007';

const feed = (page: Page) => page.getByRole('feed', { name: 'Messages' });

/** Writes count messages to #general through the mock API, every seventh
 * one taller, as the composer would. */
async function fill(page: Page, count: number) {
  await page.evaluate(
    async ({ channel, count }) => {
      for (let i = 1; i <= count; i++) {
        const markdown =
          i % 7 === 0 ? `Message ${String(i)}\n\nand a second paragraph` : `Message ${String(i)}`;
        await fetch(`/api/v1/channels/${channel}/messages`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ markdown }),
        });
      }
    },
    { channel: general, count },
  );
}

/** Navigates inside the app, without the reload that would reset the mocks. */
async function open(page: Page, url: string) {
  await page.evaluate((to) => {
    window.history.pushState({}, '', to);
    window.dispatchEvent(new PopStateEvent('popstate'));
  }, url);
}

/** The id of the newest message of #general, or of the thread under root. */
const newestId = (page: Page, root?: string) =>
  page.evaluate(
    async (path) => {
      const list = await fetch(`/api/v1/${path}`);
      return ((await list.json()) as { items: { id: string }[] }).items[0]?.id ?? '';
    },
    root === undefined ? `channels/${general}/messages` : `messages/${root}/replies`,
  );

const bob = (page: Page, markdown: string, threadRootId?: string) =>
  page.evaluate(
    ({ channel, markdown, threadRootId }) => {
      (
        window as unknown as {
          mockMessageFromBob: (c: string, m: string, o: { threadRootId?: string }) => void;
        }
      ).mockMessageFromBob(channel, markdown, threadRootId ? { threadRootId } : {});
    },
    { channel: general, markdown, threadRootId },
  );

test('a long channel renders what is in view and keeps the place when older messages load', async ({
  page,
}) => {
  await join(page, 'Ada');
  await fill(page, 300);
  await open(page, `/channels/${general}`);
  await expect(feed(page).getByText('Message 300', { exact: true })).toBeInViewport();
  expect(await feed(page).getByRole('article').count()).toBeLessThan(40);
  await expectAccessible(page);

  // Scrolling to the top loads the older page by itself; it lands above
  // the oldest message so far, which stays in view.
  await scrollFeed(page, feed(page), 'top');
  await expect(feed(page).getByText('Message 250', { exact: true })).toBeAttached();
  await expect(feed(page)).toHaveAttribute('aria-busy', 'false');
  await expect(feed(page).getByText('Message 251', { exact: true })).toBeInViewport();
});

test('new messages are followed at the bottom and counted above it', async ({ page }) => {
  await join(page, 'Ada');
  await fill(page, 120);
  await open(page, `/channels/${general}`);
  await expect(feed(page).getByText('Message 120', { exact: true })).toBeInViewport();

  await bob(page, 'Still there?');
  await expect(feed(page).getByText('Still there?')).toBeInViewport();
  // The composer's mention list has a status of its own.
  await expect(page.getByRole('status').filter({ hasText: 'New message from Bob' })).toBeAttached();

  // The reader scrolls up: the feed offers the way back before anything new arrives.
  await scrollFeed(page, feed(page), 'top');
  await expect(page.getByRole('button', { name: 'Jump to newest' })).toBeVisible();
  await expect(feed(page)).toHaveAttribute('aria-busy', 'false');
  await bob(page, 'Hello again');
  const jump = page.getByRole('button', { name: '1 new message' });
  await expect(jump).toBeVisible();
  await expectAccessible(page);
  // A pointer and a focus ring are a desk's.
  if (!onPhone(page)) await expectJumpOnTop(page, jump);
  await jump.click();
  await expect(feed(page).getByText('Hello again')).toBeInViewport();
  await expect(feed(page).getByRole('article').last()).toBeFocused();
  await expect(jump).toBeHidden();
});

test('a link to a message opens the pages around it, and the keyboard moves on from there', async ({
  page,
}) => {
  await join(page, 'Ada');
  await fill(page, 150);
  await open(page, `/channels/${general}?message=${welcome}`);
  const target = feed(page)
    .getByRole('article', { name: /^Bob at / })
    .first();
  await expect(target).toBeFocused();
  await expect(target).toBeInViewport();
  await expectAccessible(page);

  await page.keyboard.press('ArrowDown');
  await expect(feed(page).locator('article:focus')).toHaveAttribute('aria-posinset', '2');
  // The pages start around the welcome: End goes to the last one loaded,
  // "Jump to newest" to the newest message.
  await page.keyboard.press('End');
  await expect(feed(page).locator('article:focus')).not.toHaveText(/Message 150$/);
  await page.getByRole('button', { name: 'Jump to newest' }).click();
  await expect(feed(page).getByText('Message 150', { exact: true })).toBeInViewport();
  await expect(feed(page).locator('article:focus')).toContainText('Message 150');
});

test('a link to the first of a few tall messages ends with it in view', async ({ page }) => {
  // Rows measured taller than their estimate must not push it out: the
  // feed holds the linked message, not its end.
  await join(page, 'Ada');
  await page.waitForURL('/');
  await open(page, `/channels/${engineering}?message=${release}`);
  const target = feed(page).getByRole('article').filter({ hasText: 'Before we tag it' });
  await expect(target).toBeFocused();
  await expect(target).toBeInViewport();
});

test('a message opened from its notification does not hold back the ones after it', async ({
  page,
}) => {
  await join(page, 'Ada');
  await fill(page, 40);
  await bob(page, 'Are you there?');
  await open(page, `/channels/${general}?message=${await newestId(page)}`);
  await expect(feed(page).getByText('Are you there?')).toBeInViewport();
  for (let i = 1; i <= 15; i++) {
    await bob(page, `More ${String(i)}`);
    await expect(feed(page).getByText(`More ${String(i)}`, { exact: true })).toBeInViewport();
  }
});

test('a message opened from its notification where all is in view does not hold back the ones after it', async ({
  page,
}) => {
  await join(page, 'Ada');
  // The conversation is open at its end already.
  await fill(page, 40);
  await open(page, `/channels/${general}`);
  await bob(page, 'Are you there?');
  await expect(feed(page).getByText('Are you there?')).toBeInViewport();
  const id = await newestId(page);
  await open(page, `/channels/${general}?message=${id}`);
  await expect(feed(page).locator('article:focus')).toContainText('Are you there?');
  for (let i = 1; i <= 6; i++) {
    await bob(page, `More ${String(i)}`);
    await expect(feed(page).getByText(`More ${String(i)}`, { exact: true })).toBeInViewport();
  }

  // A thread shorter than its frame, which nothing scrolls.
  await bob(page, 'A reply', id);
  const reply = await newestId(page, id);
  await open(page, `/channels/${general}?thread=${id}&message=${reply}`);
  const replies = page.getByRole('feed', { name: 'Replies' });
  await expect(replies.getByRole('article').filter({ hasText: 'A reply' })).toBeFocused();
  for (let i = 1; i <= 20; i++) {
    await bob(page, `Reply ${String(i)}`, id);
    await expect(replies.getByText(`Reply ${String(i)}`, { exact: true })).toBeInViewport();
  }
});

test('from a message opened by link, "Jump to newest" goes there and stays', async ({ page }) => {
  await join(page, 'Ada');
  await fill(page, 30);
  const id = await newestId(page);
  await fill(page, 15);
  await open(page, `/channels/${general}?message=${id}`);
  await expect(feed(page).locator('article:focus')).toContainText('Message 30');
  await page.getByRole('button', { name: 'Jump to newest' }).click();
  await expect(feed(page).getByText('Message 15', { exact: true }).last()).toBeInViewport();
  await bob(page, 'And on');
  await expect(feed(page).getByText('And on')).toBeInViewport();
});

test('a short thread opened by link follows its end when the keyboard takes room', async ({
  page,
}) => {
  await join(page, 'Ada');
  await page.waitForURL('/');
  for (let i = 1; i <= 6; i++) await bob(page, `Reply ${String(i)}`, welcome);
  await open(
    page,
    `/channels/${general}?thread=${welcome}&message=${await newestId(page, welcome)}`,
  );
  const replies = page.getByRole('feed', { name: 'Replies' });
  await expect(replies.getByRole('article').filter({ hasText: 'Reply 6' })).toBeFocused();
  const size = page.viewportSize();
  if (size) await page.setViewportSize({ ...size, height: size.height - 300 });
  await bob(page, 'One more', welcome);
  await expect(replies.getByText('One more')).toBeInViewport();
});

test('a draft being edited stays, with its focus, while the reader scrolls away and back', async ({
  page,
}) => {
  await join(page, 'Ada');
  await fill(page, 120);
  await open(page, `/channels/${general}`);
  const last = feed(page).getByRole('article').filter({ hasText: 'Message 120' });
  await messageAction(page, last, 'Edit');
  const editor = page.getByLabel('Edit message');
  await editor.fill('Message 120, edited');
  await expect(editor).toBeFocused();

  // Each scroll to the top loads one older page, until none is left. The
  // oldest message is far above the edited one, whose row would have left
  // the DOM unpinned.
  await expect(async () => {
    await scrollFeed(page, feed(page), 'top');
    await expect(feed(page).getByText(/^This is the beginning of/)).toBeVisible({
      timeout: 500,
    });
    await expect(feed(page).locator('article[aria-posinset="1"]')).toBeInViewport({
      timeout: 500,
    });
  }).toPass();
  await expect(editor).not.toBeInViewport();
  await scrollFeed(page, feed(page), 'end');
  await expect(editor).toHaveText('Message 120, edited');
  await expect(editor).toBeFocused();
});

/** The article beneath the jump button, focused and hovered, stays below it. */
async function expectJumpOnTop(page: Page, jump: Locator) {
  const box = await jump.boundingBox();
  if (!box) throw new Error('the jump button has no box');
  const at = { x: box.x + box.width / 2, y: box.y + box.height / 2 };
  await page.evaluate(({ x, y }) => {
    const under = document.elementsFromPoint(x, y).find((el) => el.tagName === 'ARTICLE');
    if (!(under instanceof HTMLElement)) throw new Error('no article beneath the button');
    under.focus();
  }, at);
  await page.mouse.move(box.x - 40, at.y);
  const onTop = await page.evaluate(
    ([button, { x, y }]) => button.contains(document.elementFromPoint(x, y)),
    [await jump.elementHandle(), at] as const,
  );
  expect(onTop).toBe(true);
}

test('a permalink to a reply further back than a page opens the thread around it', async ({
  page,
}) => {
  await join(page, 'Ada');
  await page.waitForURL('/');
  // 120 replies in the release thread; the permalink names the 6th.
  const reply = await page.evaluate(
    async ({ channel, root }) => {
      const ids: string[] = [];
      for (let i = 0; i < 120; i++) {
        const res = await fetch(`/api/v1/channels/${channel}/messages`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ markdown: `Reply ${String(i)}`, threadRootId: root }),
        });
        ids.push(((await res.json()) as { id: string }).id);
      }
      return ids[5] ?? '';
    },
    { channel: engineering, root: release },
  );
  await open(page, `/messages/${reply}`);
  const replies = page.getByRole('feed', { name: 'Replies' });
  const target = replies
    .getByRole('article')
    .filter({ has: page.getByText('Reply 5', { exact: true }) });
  await expect(target).toBeFocused();
  await expect(target).toContainText('Reply 5');
  await expect(target).toBeInViewport();
  await expect(replies.getByText('Reply 119', { exact: true })).toHaveCount(0);
  await expectAccessible(page);
});
