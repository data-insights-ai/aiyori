// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Outlet } from '@tanstack/react-router';
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { mockMessageFromBob } from '../mocks/fromBob';
import { extraState } from '../mocks/chatExtraState';
import { me, state } from '../mocks/chatState';
import { mockRealtime } from '../../../mocks/realtime';
import { recordGets } from '../../../test/requests';
import { SignedInTopics } from '../../../realtime/useTopic';
import { chatPages, engineering, jumpToFirstUnread, releaseThread, renderChat } from '../testing';

// On the mocks Ada follows the release thread in #engineering (one new
// reply) and the Friday thread in #general (two); #engineering has three
// unread messages.

test('the threads page lists followed threads with their new replies', async () => {
  renderChat('/threads');
  const friday = await screen.findByRole('link', { name: /in #general/ });
  expect(friday.closest('li, article, div')).toHaveTextContent('2 new replies');
  const release = screen.getByRole('link', { name: /in #engineering/ });
  expect(release).toHaveAttribute('href', `/channels/${engineering}?thread=${releaseThread}`);
});

test('the threads page filters to the unread ones, and a thread is unfollowed from its menu', async () => {
  // The release thread read to its end: no new replies there.
  extraState.threadReads.set(releaseThread, lastReply(releaseThread) ?? '');
  renderChat('/threads');
  await screen.findByRole('link', { name: /in #engineering/ });
  const filter = screen.getByRole('button', { name: 'Show only threads with new replies' });
  expect(filter).toHaveAttribute('aria-pressed', 'false');
  await userEvent.click(filter);
  expect(filter).toHaveAttribute('aria-pressed', 'true');
  expect(await screen.findByText('Filtered by: new replies')).toHaveAttribute('role', 'status');
  await waitFor(() => {
    expect(screen.queryByRole('link', { name: /in #engineering/ })).toBeNull();
  });
  const general = screen.getByRole('link', { name: /in #general/ });
  // Two new replies there: the count says so to a screen reader.
  expect(general.closest('li')).toHaveTextContent('2 new replies');
  await userEvent.click(filter);
  await screen.findByRole('link', { name: /in #engineering/ });
  await userEvent.click(
    screen.getByRole('button', { name: /^Options for the thread: .+ in #engineering$/ }),
  );
  const menu = await screen.findByRole('menu');
  await userEvent.click(within(menu).getByRole('menuitem', { name: 'Unfollow thread' }));
  await waitFor(() => {
    expect(screen.queryByRole('link', { name: /in #engineering/ })).toBeNull();
  });
});

test('every followed thread is marked read at once, and the button goes', async () => {
  renderChat('/threads');
  await screen.findByRole('link', { name: /in #general/ });
  expect(document.body).toHaveTextContent(/new repl/);
  await userEvent.click(screen.getByRole('button', { name: 'Mark all as read' }));
  await waitFor(() => {
    expect(screen.queryByRole('button', { name: 'Mark all as read' })).toBeNull();
  });
  expect(screen.getByRole('link', { name: /in #general/ })).toBeInTheDocument();
  expect(document.body).not.toHaveTextContent(/new repl/);
});

test('the thread head follows and unfollows its thread', async () => {
  renderChat(`/channels/${engineering}?thread=${releaseThread}`);
  const thread = await screen.findByRole('region', { name: 'Thread' });
  const following = await within(thread).findByRole('button', { name: 'Following' });
  expect(following).toHaveAccessibleDescription(/^Unfollow/);
  await userEvent.click(following);
  const follow = await within(thread).findByRole('button', { name: 'Follow' });
  expect(follow).toHaveAccessibleDescription('Get notified of new replies in this thread');
  await userEvent.click(follow);
  expect(await within(thread).findByRole('button', { name: 'Following' })).toBeInTheDocument();
});

test('the thread panel marks its thread read, and a new reply makes it unread', async () => {
  renderChat(`/channels/${engineering}?thread=${releaseThread}`);
  const thread = await screen.findByRole('region', { name: 'Thread' });
  expect(await within(thread).findByText('Tagging it now, thanks both!')).toBeInTheDocument();
  await waitFor(() => {
    expect(followed(releaseThread)).toBe(lastReply(releaseThread));
  });
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain(`channel:${engineering}`);
  });
  mockMessageFromBob(engineering, 'One more fix', { threadRootId: releaseThread });
  expect(await within(thread).findByText('One more fix')).toBeInTheDocument();
  await waitFor(() => {
    expect(followed(releaseThread)).toBe(lastReply(releaseThread));
  });
});

test('the jump to the first unread message goes once that message is in view', async () => {
  // jsdom lays nothing out, so every message is in view: the reader sees
  // the unread ones at once, and only the line marks where they start.
  renderChat(`/channels/${engineering}`);
  const list = await screen.findByRole('feed', { name: 'Messages' });
  expect(await within(list).findByText('New messages')).toBeInTheDocument();
  await waitFor(() => {
    expect(
      screen.queryByRole('button', { name: 'Jump to the first unread message' }),
    ).not.toBeInTheDocument();
  });
  // Opening it read it; done before the mock starts over for the next test.
  const newest = state.messages
    .filter((m) => m.channelId === engineering && !m.threadRootId)
    .at(-1)?.id;
  await waitFor(() => {
    expect(state.reads.get(engineering)).toBe(newest);
  });
});

test('a channel shows a line at the read position and jumps to it', async () => {
  // A short frame, and more unread messages after the first: the channel
  // opens at its newest, and the first unread one is out of view above.
  shortFrame();
  for (let i = 1; i <= 12; i++) mockMessageFromBob(engineering, `Status update ${String(i)}`);
  renderChat(`/channels/${engineering}`);
  const list = await screen.findByRole('feed', { name: 'Messages' });
  await jumpToFirstUnread();
  // The first unread message takes the focus, with the line inside it; the
  // line stays where the reader left off, though reading moved on.
  await waitFor(() => {
    expect(document.activeElement).toHaveTextContent('The flaky test was a timeout');
  });
  expect(document.activeElement?.tagName).toBe('ARTICLE');
  expect(within(list).getByText('New messages').closest('article')).toBe(document.activeElement);
});

const followed = (rootId: string) => extraState.threadReads.get(rootId);
const lastReply = (rootId: string) =>
  state.messages.filter((m) => m.threadRootId === rootId).at(-1)?.id;

/** The feed's frame 200px tall, for this test only: with the virtualizer's
 * estimates, the newest seven messages are in view. */
function shortFrame() {
  for (const side of ['offsetHeight', 'clientHeight'] as const) {
    const height = Object.getOwnPropertyDescriptor(HTMLElement.prototype, side);
    Object.defineProperty(HTMLElement.prototype, side, {
      configurable: true,
      get(this: HTMLElement) {
        return this.classList.contains('msg-frame') ? 200 : 0;
      },
    });
    onTestFinished(() => {
      if (height) Object.defineProperty(HTMLElement.prototype, side, height);
    });
  }
}

test('the thread’s back arrow, a phone’s way out, returns to its channel', async () => {
  const router = renderChat(`/channels/${engineering}?thread=${releaseThread}`);
  await userEvent.click(await screen.findByRole('button', { name: 'Back to #engineering' }));
  await waitFor(() => {
    expect(router.state.location.search).not.toHaveProperty('thread');
  });
  expect(router.state.location.pathname).toBe(`/channels/${engineering}`);
});

test('closing the thread returns the focus to the replies it was opened from', async () => {
  renderChat(`/channels/${engineering}`);
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  const replies = await within(feed).findByRole('button', { name: /^\d+ replies$/ });
  await userEvent.click(replies);
  const thread = await screen.findByRole('region', { name: 'Thread' });
  await userEvent.click(within(thread).getByRole('button', { name: 'Close' }));
  await waitFor(() => {
    expect(within(feed).getByRole('button', { name: /^\d+ replies$/ })).toHaveFocus();
  });
});

// A reply in a followed thread refetches that thread alone, by its
// position (ADR 0032): one sync and the thread by its first message, not
// the followed threads or the inbox whole. The first sync has no cursor
// and loads the lists whole; the reply after it is measured.
test('a new reply refetches only its thread, by position', async () => {
  renderChat('/threads', chatPages, () => (
    <>
      <SignedInTopics me={me()} />
      <Outlet />
    </>
  ));
  const release = () =>
    screen.getByRole('link', { name: /in #engineering/ }).closest('li, article, div');
  const replied = async (count: string) => {
    await waitFor(() => {
      expect(release()).toHaveTextContent(count);
    });
  };
  await screen.findByRole('link', { name: /in #engineering/ });
  await replied('2 new replies');
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain(`user:${me()}`);
  });
  mockMessageFromBob(engineering, 'One more fix', { threadRootId: releaseThread });
  await replied('3 new replies');
  const { asked, stop } = recordGets();
  mockMessageFromBob(engineering, 'And another', { threadRootId: releaseThread });
  await replied('4 new replies');
  stop();
  expect(asked.filter((a) => a.startsWith('/sync'))).toHaveLength(1);
  expect(asked).toContain(`/threads?root=${releaseThread}`);
  expect(asked.filter((a) => a.startsWith('/threads') && !a.includes('root='))).toEqual([]);
  expect(asked).not.toContain('/inbox');
});
