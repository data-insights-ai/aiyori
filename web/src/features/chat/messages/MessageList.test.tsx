// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { mockMessageFromBob } from '../mocks/fromBob';
import { state } from '../mocks/chatState';
import { engineering, renderChat } from '../testing';
import { feedRowsOf, nextIndex, withPinned } from './feed/feedRows';
import { JumpToNewest } from './feed/JumpToNewest';
import { JumpToUnread } from './unread/NewMessagesLine';
import type { Message } from '../queries';

function renderChannel(search = '') {
  renderChat(`/channels/${engineering}${search}`);
  return screen.findByRole('feed', { name: 'Messages' });
}

test('a day heading travels with its first message', () => {
  const message = (id: string, createdAt: string) =>
    ({ id, createdAt, authorId: 'a', deleted: false }) as Message;
  const rows = feedRowsOf(
    [
      message('0', '2026-11-26T09:00:00Z'),
      message('1', '2026-11-26T09:01:00Z'),
      message('2', '2026-11-27T09:00:00Z'),
    ],
    'UTC',
  );
  expect(rows.map((r) => [r.key, r.day !== undefined, r.continued])).toEqual([
    ['0', true, false],
    ['1', false, true],
    ['2', true, false],
  ]);
});

test('the focused and the edited article stay rendered, and keys move within the feed', () => {
  expect(withPinned([4, 5, 6], [5])).toEqual([4, 5, 6]);
  expect(withPinned([4, 5, 6], [1])).toEqual([1, 4, 5, 6]);
  // Focused and edited: one row, so one React key.
  expect(withPinned([4, 5, 6], [1, 1, -1])).toEqual([1, 4, 5, 6]);
  expect(nextIndex('ArrowUp', 0, 5)).toBe(0);
  expect(nextIndex('PageDown', 3, 5)).toBe(4);
  expect(nextIndex('End', 0, 5)).toBe(4);
  expect(nextIndex('Home', 3, 5)).toBe(0);
  expect(nextIndex('a', 3, 5)).toBeUndefined();
});

test('the feed is one tab stop at the newest message; the keyboard moves through it', async () => {
  const feed = await renderChannel();
  const articles = await within(feed).findAllByRole('article');
  const newest = articles.at(-1);
  expect(articles.filter((a) => a.tabIndex === 0)).toEqual([newest]);
  expect(newest).toHaveAttribute('aria-posinset', String(articles.length));
  expect(newest).toHaveAttribute('aria-setsize', String(articles.length));
  expect(newest).toHaveAccessibleName(/^Carla Reyes at /);

  newest?.focus();
  await userEvent.keyboard('{ArrowUp}');
  expect(articles.at(-2)).toHaveFocus();
  expect(articles.at(-2)).toHaveAttribute('tabindex', '0');
  await userEvent.keyboard('{Home}');
  expect(articles[0]).toHaveFocus();
  await userEvent.keyboard('{End}');
  expect(newest).toHaveFocus();
});

test("someone else's new message is announced", async () => {
  const feed = await renderChannel();
  await within(feed).findAllByRole('article');
  mockMessageFromBob(engineering, 'Lunch?');
  expect(await within(feed).findByText('Lunch?')).toBeInTheDocument();
  await waitFor(() => {
    // The composer's mention list has a status of its own.
    expect(screen.getAllByRole('status').map((s) => s.textContent.trim())).toContain(
      'New message from Bob',
    );
  });
});

test('a link to a message focuses and highlights it', async () => {
  const first = state.messages.find((m) => m.channelId === engineering && !m.threadRootId);
  if (!first) throw new Error('no message in #engineering');
  const feed = await renderChannel(`?message=${first.id}`);
  const target = (await within(feed).findByText(/is cut/)).closest('article');
  await waitFor(() => {
    expect(target).toHaveFocus();
  });
  expect(target).toHaveClass('is-target');
});

test('focus inside a message makes it the feed’s tab stop', async () => {
  const feed = await renderChannel();
  const [first] = await within(feed).findAllByRole('article');
  if (!first) throw new Error('no message');
  act(() => {
    within(first).getAllByRole('button')[0]?.focus();
  });
  expect(first).toHaveAttribute('tabindex', '0');
  expect(
    within(feed)
      .getAllByRole('article')
      .filter((a) => a.tabIndex === 0),
  ).toEqual([first]);
});

test('the jump bar hands focus to the feed when it goes while focused', async () => {
  const bar = (seen: boolean) => (
    <>
      <JumpToUnread
        line={{ loaded: true, reach: () => Promise.resolve() }}
        seen={seen}
        onJump={() => undefined}
        onLeave={() => {
          screen.getByRole('article').focus();
        }}
      />
      <article tabIndex={0} aria-label="tab stop" />
    </>
  );
  const { rerender } = render(bar(false));
  await userEvent.click(screen.getByRole('button', { name: 'Jump to the first unread message' }));
  rerender(bar(true));
  expect(
    screen.queryByRole('button', { name: 'Jump to the first unread message' }),
  ).not.toBeInTheDocument();
  expect(document.activeElement).toBe(screen.getByRole('article'));
});

// On an iPhone a tap on "Jump to newest" focused the newest message,
// which drew its focus ring over it: a tap scrolls only, a key or a
// screen reader moves the focus too, and so does a click on the button
// while it holds the focus, which it would lose.
test('a tap on a jump button leaves the focus; a key or a focused click moves it', async () => {
  const jumps: boolean[] = [];
  const onJump = (focus: boolean) => {
    jumps.push(focus);
  };
  render(
    <>
      <JumpToNewest hidden={false} unseen={0} onJump={onJump} />
      <JumpToUnread
        line={{ loaded: true, reach: () => Promise.resolve() }}
        seen={false}
        onJump={onJump}
        onLeave={() => undefined}
      />
    </>,
  );
  for (const name of ['Jump to newest', 'Jump to the first unread message']) {
    const button = screen.getByRole('button', { name });
    // iOS fires a tap's click without focusing the button.
    fireEvent.click(button, { detail: 1 });
    await userEvent.click(button);
    button.focus();
    await userEvent.keyboard('{Enter}');
  }
  expect(jumps).toEqual([false, true, true, false, true, true]);
});
