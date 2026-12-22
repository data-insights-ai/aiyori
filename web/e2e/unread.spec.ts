// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Page } from '@playwright/test';

import { expect, test } from './test';
import { scrollFeed } from './chat';
import { openConversation } from './navigation';
import { expectAccessible } from './accessibility';
import { join } from './passkeys';

// #engineering of the chat mock (src/features/chat/mocks/chatSeed.ts): three unread messages.
const engineering = '0193a5d0-0000-7000-9000-000000000006';
const jump = { name: 'Jump to the first unread message' };

/** #engineering after twenty more from Bob: the channel opens at the
 * newest, the first unread message far above it. */
async function openWithTwentyMore(page: Page) {
  await join(page, 'Ada');
  await page.evaluate((channel) => {
    const mock = window as unknown as { mockMessageFromBob: (c: string, m: string) => void };
    for (let i = 1; i <= 20; i++) mock.mockMessageFromBob(channel, `Status update ${String(i)}`);
  }, engineering);
  await openConversation(page, /^engineering/);
  return page.getByRole('feed', { name: 'Messages' });
}

test('the jump to the first unread message goes once that message has been seen', async ({
  page,
}) => {
  await join(page, 'Ada');
  // At a desk the three unread messages of #engineering are in view at once:
  // the line marks where they start, and there is nothing to jump to.
  await openConversation(page, /^engineering/);
  const feed = page.getByRole('feed', { name: 'Messages' });
  await feed.getByText('New messages').scrollIntoViewIfNeeded();
  await expect(page.getByRole('button', jump)).toHaveCount(0);
  await expectAccessible(page);
});

test('with more unread than fits, the jump brings the first one into view, then goes', async ({
  page,
}) => {
  const feed = await openWithTwentyMore(page);
  await expect(feed.getByText('Status update 20', { exact: true })).toBeInViewport();
  const bar = page.getByRole('button', jump);
  await expect(bar).toBeVisible();
  await expectAccessible(page);

  await bar.click();
  await expect(feed.getByText('New messages')).toBeInViewport();
  await expect(
    feed.getByRole('article').filter({ hasText: 'The flaky test was a timeout' }),
  ).toBeFocused();
  await expect(bar).toHaveCount(0);
});

test('scrolling up to the first unread hides the bar, and new messages at the bottom leave no jump', async ({
  page,
}) => {
  const feed = await openWithTwentyMore(page);
  await expect(page.getByRole('button', jump)).toBeVisible();
  // The reader scrolls, not the jump: the bar goes when the line shows.
  await scrollFeed(page, feed, 'top');
  await feed.getByText('New messages').scrollIntoViewIfNeeded();
  await expect(page.getByRole('button', jump)).toHaveCount(0);
  // Back at the bottom, a message that arrives stays in view, and no jump
  // to the newest shows.
  await page.getByRole('button', { name: /^Jump to newest|new message/ }).click();
  await page.evaluate((channel) => {
    const mock = window as unknown as { mockMessageFromBob: (c: string, m: string) => void };
    mock.mockMessageFromBob(channel, 'One more thing');
  }, engineering);
  await expect(feed.getByText('One more thing', { exact: true })).toBeInViewport();
  await expect(page.getByRole('button', { name: /^Jump to newest|new message/ })).toHaveCount(0);
});
