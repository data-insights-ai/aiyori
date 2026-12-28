// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { addChannel, addMessage } from '../../chat/mocks/chatState';
import { mockReactionFromBob } from '../../chat/mocks/reactions';
import { chatPages, engineering, renderChat } from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { notifyState } from '../mocks/notifyState';
import { inboxFrame, inboxPages } from '../testing';

const renderAt = (path: string) => renderChat(path, [...chatPages, ...inboxPages], inboxFrame());

test('a reaction to my message shows in Activity once per message, and no badge counts it', async () => {
  const ada = mockAccounts()[0]?.id ?? '';
  const mine = addMessage(engineering, ada, 'Shipped the release.');
  mockReactionFromBob(mine.id, '👍');
  mockReactionFromBob(mine.id, '🎉');
  renderAt('/');
  await userEvent.click(await screen.findByRole('tab', { name: /^Reactions 1$/ }));
  const list = screen.getByRole('list', { name: 'What needs you' });
  expect(
    await within(list).findByRole('link', { name: /Bob reacted 👍 🎉 to your message/ }),
  ).toBeInTheDocument();
  const all = screen.getByRole('tab', { name: /^All \d+$/ });
  const count = Number(/\d+$/.exec(all.textContent)?.[0]);
  expect(screen.getByText(`Activity badge: ${String(count - 1)}`)).toBeInTheDocument();
});

test.each(['channel', 'thread'] as const)(
  'opening a reaction shows its message highlighted in the %s, and the entry is done',
  async (where) => {
    const ada = mockAccounts()[0]?.id ?? '';
    const root = addMessage(channelOf('quiet'), ada, 'Shipped the release.');
    const mine =
      where === 'channel'
        ? root
        : addMessage(root.channelId, ada, 'With notes.', { threadRootId: root.id });
    mockReactionFromBob(mine.id, '👍');
    renderAt('/');
    const list = await screen.findByRole('list', { name: 'What needs you' });
    await userEvent.click(await within(list).findByRole('link', { name: reacted }));
    await waitFor(() => {
      expect(document.querySelector('.msg-article.is-target')).toHaveTextContent(
        where === 'channel' ? 'Shipped the release.' : 'With notes.',
      );
    });
    await waitFor(() => {
      expect(notifyState.notifications.find((n) => n.source === 'reaction')?.readAt).toBeDefined();
    });
  },
);

test('reactions are chosen under Settings → Notifications → Reactions', async () => {
  renderAt('/settings/notifications');
  const section = (await screen.findByRole('heading', { name: 'Reactions' })).closest('section');
  if (!section) throw new Error('no Reactions section');
  expect(within(section).getByText('Activity only')).toBeInTheDocument();
  await userEvent.click(within(section).getByRole('button', { name: /Edit/ }));
  await userEvent.click(within(section).getByRole('radio', { name: /Activity and push/ }));
  await userEvent.click(within(section).getByRole('button', { name: /Save/ }));
  await waitFor(() => {
    expect(notifyState.settings.reactions).toBe('push');
  });
});

/** A new reaction to Ada's message, given while her list still shows the
 * entry it replaces: notify stores it under a new id, unread. */
function replacedMeanwhile(messageId: string) {
  const entry = notifyState.notifications.find(
    (n) => n.source === 'reaction' && n.messageId === messageId,
  );
  if (!entry) throw new Error('no entry about reactions');
  entry.id = crypto.randomUUID();
}

const reacted = /Bob reacted 👍 to your message/;

/** Where Ada's message is: in #engineering, which Activity also lists as
 * unread, or in a channel of its own with nothing unread. */
function channelOf(where: 'unread' | 'quiet'): string {
  if (where === 'unread') return engineering;
  const [ada, bob] = mockAccounts().map((a) => a.id);
  if (!ada || !bob) throw new Error('no mock accounts');
  return addChannel('launch', ada, [ada, bob]).id;
}

/** Activity with Bob's reaction to a message of Ada's, whose entry a new
 * reaction replaced since it was listed. */
async function showReplaced(where: 'unread' | 'quiet' = 'quiet') {
  const ada = mockAccounts()[0]?.id ?? '';
  const mine = addMessage(channelOf(where), ada, 'Shipped the release.');
  mockReactionFromBob(mine.id, '👍');
  renderAt('/');
  const list = await screen.findByRole('list', { name: 'What needs you' });
  const listed = await within(list).findByRole('link', { name: reacted });
  replacedMeanwhile(mine.id);
  return listed;
}

/** The new entry, once marking done is over. Until the refetch the list
 * still shows the old entry under the same title, so the check waits for
 * the row of the new id; the mutation ends after its refetch, and only
 * then would an error show. */
async function newEntryAfterMarking(listed: HTMLElement) {
  await waitFor(() => {
    expect(screen.getByRole('link', { name: reacted })).not.toBe(listed);
  });
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'Mark all done' })).not.toHaveAttribute('aria-busy');
  });
  return screen.getByRole('link', { name: reacted });
}

// Marking the conversation done, in the same click, leaves the new
// reaction: a reaction is marked by its id alone.
test.each(['quiet', 'unread'] as const)(
  'Mark all done marks the rest when an entry was replaced meanwhile, and the new one stays (%s channel)',
  async (where) => {
    const listed = await showReplaced(where);
    await userEvent.click(screen.getByRole('button', { name: 'Mark all done' }));
    expect(await newEntryAfterMarking(listed)).toBeInTheDocument();
    expect(notifyState.notifications.filter((n) => n.source !== 'reaction' && !n.readAt)).toEqual(
      [],
    );
    expect(notifyState.notifications.find((n) => n.source === 'reaction')?.readAt).toBeUndefined();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  },
);

test('Mark done on an entry replaced meanwhile shows no error, and the new one stays', async () => {
  const listed = await showReplaced();
  const row = listed.closest('li');
  if (!row) throw new Error('no row');
  await userEvent.click(within(row).getByRole('button', { name: /^Mark done: Bob reacted/ }));
  expect(await newEntryAfterMarking(listed)).toBeInTheDocument();
  expect(notifyState.notifications.find((n) => n.source === 'reaction')?.readAt).toBeUndefined();
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});
