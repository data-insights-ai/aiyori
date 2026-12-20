// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { matchOnly } from '../../../test/media';

import { mockMessageFromBob } from '../mocks/fromBob';
import { http } from '../../../mocks/http';
import { mockAccounts } from '../../identity/mocks/identity';
import { server } from '../../../mocks/server';
import { resetWorkspaceMock } from '../../workspace/mocks/workspace';
import { mockRealtime } from '../../../mocks/realtime';
import {
  chooseMessageAction,
  fieldText,
  engineering,
  general,
  offersMessageAction,
  releaseThread,
  renderChat,
} from '../testing';

const messages = () => screen.findByRole('feed', { name: 'Messages' });

test('the browse page offers the public channels one is not in', async () => {
  renderChat('/channels');
  await userEvent.click(await screen.findByRole('button', { name: 'Join #random' }));
  expect(await screen.findByRole('heading', { name: '#random', level: 1 })).toBeInTheDocument();
});

test('a taken channel name is explained', async () => {
  renderChat('/channels');
  await userEvent.click(await screen.findByRole('button', { name: 'Create a channel' }));
  await userEvent.type(await screen.findByLabelText('Name'), 'general');
  await userEvent.click(screen.getByRole('button', { name: 'Create channel' }));
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'A channel with this name exists already.',
  );
});

test('a private channel may be made end-to-end encrypted only once an admin turned it on', async () => {
  renderChat('/channels');
  await userEvent.click(await screen.findByRole('button', { name: 'Create a channel' }));
  await userEvent.click(await screen.findByRole('radio', { name: /Private/ }));
  expect(screen.queryByRole('checkbox', { name: /End-to-end encrypted/ })).not.toBeInTheDocument();
  cleanup();
  resetWorkspaceMock({ encryptedChannels: true });
  try {
    renderChat('/channels');
    await userEvent.click(await screen.findByRole('button', { name: 'Create a channel' }));
    await userEvent.click(await screen.findByRole('radio', { name: /Private/ }));
    expect(
      await screen.findByRole('checkbox', { name: /End-to-end encrypted/ }),
    ).toBeInTheDocument();
  } finally {
    resetWorkspaceMock();
  }
});

test('the channel shows its header, Markdown and day separators', async () => {
  renderChat(`/channels/${general}`);
  expect(await screen.findByRole('heading', { name: '#general', level: 1 })).toBeInTheDocument();
  expect(screen.getByText('Announcements and questions for everyone')).toBeInTheDocument();
  const list = await messages();
  const bold = await within(list).findByText('Aiyori');
  expect(bold.tagName).toBe('STRONG');
  expect(within(list).getByRole('heading', { name: 'Yesterday' })).toBeInTheDocument();
  expect(within(list).getByRole('heading', { name: 'Today' })).toBeInTheDocument();
  expect(within(list).getByRole('link', { name: 'https://example.org/calendar' })).toHaveAttribute(
    'rel',
    'noopener noreferrer nofollow',
  );
  expect(await screen.findByRole('button', { name: '4 members' })).toBeInTheDocument();
});

test('Enter sends, Shift+Enter adds a line; a message is edited and deleted', async () => {
  renderChat(`/channels/${general}`);
  const list = await messages();
  const composer = await screen.findByLabelText('Message #general');
  await userEvent.type(composer, 'first{Shift>}{Enter}{/Shift}draft');
  expect(fieldText(composer)).toBe('first\ndraft');
  await userEvent.type(composer, '{Enter}');
  const last = () => within(list).getAllByRole('article').at(-1) ?? list;
  await waitFor(() => {
    expect(last()).toHaveTextContent('first draft');
  });
  expect(fieldText(composer)).toBe('');

  await chooseMessageAction(last(), 'Edit');
  const editor = screen.getByLabelText('Edit message');
  await userEvent.clear(editor);
  await userEvent.type(editor, 'final draft{Enter}');
  await waitFor(() => {
    expect(last()).toHaveTextContent('final draft(edited)');
  });

  await chooseMessageAction(last(), 'Delete');
  const confirm = await screen.findByRole('dialog', { name: 'Delete this message?' });
  await userEvent.click(within(confirm).getByRole('button', { name: 'Delete' }));
  expect(await within(list).findByText('This message was deleted.')).toBeInTheDocument();
});

test('a thread opens beside the channel and a reply can go to the channel too', async () => {
  const router = renderChat(`/channels/${engineering}`);
  const list = await messages();
  await userEvent.click(await within(list).findByRole('button', { name: '4 replies' }));
  expect(router.state.location.search).toEqual({ thread: expect.any(String) as string });
  const thread = await screen.findByRole('region', { name: 'Thread' });
  const replies = within(thread).getByRole('feed', { name: 'Replies' });
  expect(await within(replies).findByText('Integration tests pass on main.')).toBeInTheDocument();
  // The first message heads the replies in their one scroll, counted below it.
  const first = within(replies).getAllByRole('article')[0];
  expect(first).toHaveTextContent('check the migration on a copy');
  expect(first).toHaveTextContent('4 replies');

  await userEvent.type(within(thread).getByLabelText('Message the thread'), 'Shipped');
  const also = within(thread).getByRole('button', { name: 'Also send to #engineering' });
  await userEvent.click(also);
  expect(also).toHaveAttribute('aria-pressed', 'true');
  expect(within(thread).getByText('Also goes to #engineering')).toBeInTheDocument();
  await userEvent.click(within(thread).getByRole('button', { name: 'Send' }));
  expect(await within(replies).findByText('Shipped')).toBeInTheDocument();
  expect(await within(list).findByText('Shipped')).toBeInTheDocument();
  expect(await within(list).findByRole('button', { name: '5 replies' })).toBeInTheDocument();

  await userEvent.click(within(thread).getByRole('button', { name: 'Close' }));
  expect(screen.queryByRole('region', { name: 'Thread' })).not.toBeInTheDocument();
});

test('a direct message opens the conversation with the people picked', async () => {
  renderChat('/new');
  await userEvent.type(await screen.findByRole('combobox', { name: 'Write to' }), 'bo');
  await userEvent.click(await screen.findByRole('option', { name: /^Bob(?![’'])/ }));
  await userEvent.click(screen.getByRole('button', { name: 'Open conversation' }));
  expect(await screen.findByRole('heading', { name: 'Bob', level: 1 })).toBeInTheDocument();
});

test("someone else's message and reply appear without reload, and leaving stops following", async () => {
  renderChat(`/channels/${engineering}?thread=${releaseThread}`);
  const list = await messages();
  const thread = await screen.findByRole('region', { name: 'Thread' });
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain(`channel:${engineering}`);
  });
  mockMessageFromBob(engineering, 'Are you there?');
  expect(await within(list).findByText('Are you there?')).toBeInTheDocument();
  mockMessageFromBob(engineering, 'One more thing', { threadRootId: releaseThread });
  expect(await within(thread).findByText('One more thing')).toBeInTheDocument();
  expect(await within(list).findByRole('button', { name: '5 replies' })).toBeInTheDocument();
  cleanup();
  expect(mockRealtime.topics()).not.toContain(`channel:${engineering}`);
});

test('members see that only admins create channels when the workspace says so', async () => {
  resetWorkspaceMock({ channelCreation: 'admins' });
  renderChat('/channels');
  const bob = mockAccounts()[1];
  if (!bob) throw new Error('the mock has Bob');
  server.use(http.get('/me', ({ response }) => response(200).json(bob)));
  expect(await screen.findByText(/only admins create channels/)).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Create channel' })).not.toBeInTheDocument();
});

test('an old message has no edit once the edit window has passed', async () => {
  resetWorkspaceMock({ editWindowMinutes: 1, deleteWindowMinutes: 1 });
  renderChat(`/channels/${general}`);
  const list = await messages();
  const composer = await screen.findByLabelText('Message #general');
  await userEvent.type(composer, 'fresh{Enter}');
  const last = () => within(list).getAllByRole('article').at(-1) ?? list;
  await waitFor(() => {
    expect(last()).toHaveTextContent('fresh');
  });
  expect(await offersMessageAction(last(), 'Edit')).toBe(true);
  // Ada's message in the seed is hours old.
  const old = within(list).getByText('Thanks, Carla. I put it in the calendar.').closest('article');
  expect(old).not.toBeNull();
  expect(await offersMessageAction(old ?? list, 'Edit')).toBe(false);
});

test('an assistant’s message is marked, shows its initials and no presence', async () => {
  renderChat(`/channels/${engineering}`);
  const message = await within(await messages()).findByRole('article', {
    name: /^Release Helper, agent, at/,
  });
  expect(within(message).getByText('Agent')).toBeInTheDocument();
  expect(await within(message).findByText('RH')).toBeInTheDocument();
  // Presence has loaded once a person's dot is said; an assistant has none.
  await within(await messages()).findAllByText(/^(Online|Away|Offline)$/);
  expect(message.querySelector('.presence-dot')).toBeNull();
});

test('another person’s assistant shows by name but is not offered to write to', async () => {
  // Signed in as a member: Bob's assistant is in the directory, not addable.
  server.use(
    http.get('/directory', ({ response }) =>
      response(200).json({
        items: [
          { id: 'me', kind: 'person', displayName: 'Ada Admin', addable: true, directable: true },
          { id: 'bob', kind: 'person', displayName: 'Bob', addable: true, directable: true },
          {
            id: 'bobs-notes',
            kind: 'agent',
            runtime: 'hosted',
            displayName: 'Bob’s Notes',
            initials: 'BN',
            addable: false,
            directable: false,
          },
        ],
        removed: [],
      }),
    ),
  );
  renderChat('/new');
  await userEvent.type(await screen.findByRole('combobox', { name: 'Write to' }), 'bo');
  expect(await screen.findByRole('option', { name: /^Bob(?![’'])/ })).toBeInTheDocument();
  expect(screen.queryByRole('option', { name: /^Bob’s Notes/ })).not.toBeInTheDocument();
});

test('on a touch screen Enter adds a line and the button sends', async () => {
  matchOnly('(pointer: coarse), (max-width: 720px)');
  renderChat(`/channels/${general}`);
  const list = await messages();
  const composer = await screen.findByLabelText('Message #general');
  await userEvent.type(composer, 'first{Enter}line');
  expect(fieldText(composer)).toBe('first\nline');
  expect(screen.queryByText(/Shift\+Enter/)).not.toBeInTheDocument();
  // No toolbar: formatting waits for selected text, the tools behind "+".
  expect(screen.queryByRole('button', { name: 'Bold' })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Attach files' })).not.toBeInTheDocument();

  const send = screen.getByRole('button', { name: 'Send' });
  expect(send).toHaveAttribute('aria-keyshortcuts', 'Control+Enter Meta+Enter');
  expect(send).toHaveAttribute('title', 'Send (Ctrl+Enter, ⌘+Enter on a Mac)');
  await userEvent.click(send);
  await waitFor(() => {
    expect(within(list).getAllByRole('article').at(-1)).toHaveTextContent('first line');
  });
});
