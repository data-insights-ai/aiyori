// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { server } from '../../../mocks/server';
import { signal } from '../../../test/requests';
import { mockAccounts } from '../../identity/mocks/identity';
import { state } from '../mocks/chatState';
import { answerForm } from '../mocks/formState';
import { emitMessageEvent } from '../mocks/reactions';
import { engineering, general, renderChat } from '../testing';

// Polls on the mocks, signed in as Ada, who owns #general; Bob owns
// #engineering.

const question = 'Where do we meet?';
const people = () => mockAccounts().map((a) => a.id);

/** Posts a poll of Vienna, Graz and Linz as `author`, and returns its id. */
async function postPoll(
  channelId: string,
  poll: Partial<components['schemas']['NewPoll']> = {},
  author?: string,
) {
  const posted = await api.POST('/channels/{channelId}/messages', {
    params: { path: { channelId } },
    body: { markdown: question, poll: { options: ['Vienna', 'Graz', 'Linz'], ...poll } },
  });
  const m = state.messages.find((x) => x.id === posted.data?.id);
  if (!m) throw new Error('no poll');
  if (author) m.authorId = author;
  return m.id;
}

/** Someone else's vote, without its event. */
function voteAs(messageId: string, userId: string, selected: string[]) {
  answerForm(messageId, {
    userId,
    action: 'vote',
    values: { choice: { selected } },
    answeredAt: new Date().toISOString(),
  });
}

async function openPoll(channelId: string) {
  renderChat(`/channels/${channelId}`);
  const group = await screen.findByRole('group', { name: question });
  const poll = group.closest('.poll');
  if (!(poll instanceof HTMLElement)) throw new Error('no poll');
  return { group, poll: within(poll) };
}

test('an open poll shows each result beside its bar and who chose it, and a changeable vote changes', async () => {
  const [, bob, carla] = people();
  const id = await postPoll(general, {}, bob);
  voteAs(id, bob ?? '', ['1']);
  voteAs(id, carla ?? '', ['2']);
  const { group, poll } = await openPoll(general);
  expect(within(group).getAllByRole('radio')).toHaveLength(3);
  expect(group).toHaveTextContent('1 of 2 votes, 50%');
  expect(await poll.findByText('Chosen by Bob')).toBeInTheDocument();

  await userEvent.click(within(group).getByRole('radio', { name: 'Linz' }));
  await userEvent.click(poll.getByRole('button', { name: 'Vote' }));
  await waitFor(() => {
    expect(poll.getByRole('status')).toHaveTextContent('You voted for Linz. 3 people voted.');
  });
  expect(group).toHaveTextContent('1 of 3 votes, 33%');

  // A changeable vote: Change vote is offered once another option is picked.
  const change = poll.getByRole('button', { name: 'Change vote' });
  expect(change).toBeDisabled();
  await userEvent.click(within(group).getByRole('radio', { name: 'Vienna' }));
  await userEvent.click(change);
  await waitFor(() => {
    expect(poll.getByRole('status')).toHaveTextContent('You voted for Vienna.');
  });
  expect(group).toHaveTextContent('2 of 3 votes, 67%');
  // Ada owns #general: she closes Bob's poll.
  expect(poll.getByRole('button', { name: 'Close poll' })).toBeInTheDocument();
});

test('a final vote says it is final and takes no change', async () => {
  await postPoll(engineering, { votes: 'final', multiple: true }, people()[1]);
  const { group, poll } = await openPoll(engineering);
  expect(group).toHaveAccessibleDescription(/once cast, yours cannot be changed/);
  await userEvent.click(within(group).getByRole('checkbox', { name: 'Vienna' }));
  await userEvent.click(within(group).getByRole('checkbox', { name: 'Graz' }));
  await userEvent.click(poll.getByRole('button', { name: 'Vote' }));
  await waitFor(() => {
    expect(poll.getByRole('status')).toHaveTextContent(
      'You voted for Vienna, Graz. Your vote is final.',
    );
  });
  expect(group).toHaveTextContent('1 of 1 voters, 100%');
  expect(within(group).getByRole('checkbox', { name: 'Linz' })).toBeDisabled();
  expect(poll.queryByRole('button', { name: /vote/i })).not.toBeInTheDocument();
  // Neither its sender nor an owner of #engineering: Ada does not close it.
  expect(poll.queryByRole('button', { name: 'Close poll' })).not.toBeInTheDocument();
});

test('an anonymous poll shows no count while open, only that the caller voted and that it is linkable', async () => {
  const [, bob] = people();
  const id = await postPoll(engineering, { ballot: 'anonymous' }, bob);
  voteAs(id, bob ?? '', ['1']);
  const { group, poll } = await openPoll(engineering);
  expect(poll.getByText(/someone with the database and the server's key/)).toBeInTheDocument();
  expect(group).not.toHaveTextContent(/votes/);
  expect(poll.getByRole('status')).toHaveTextContent('Nobody sees a count until the poll closes.');
  await userEvent.click(within(group).getByRole('radio', { name: 'Graz' }));
  await userEvent.click(poll.getByRole('button', { name: 'Vote' }));
  await waitFor(() => {
    expect(poll.getByRole('status')).toHaveTextContent(/^You voted\. Nobody sees a count/);
  });
  // Nobody's choice comes back, the caller's neither.
  expect(within(group).getByRole('radio', { name: 'Graz' })).not.toBeChecked();
  expect(group).not.toHaveTextContent(/votes/);
  expect(poll.getByRole('button', { name: 'Change vote' })).toBeDisabled();
});

test('an anonymous poll closed with fewer than three voters shows how many voted and no counts', async () => {
  const [ada, bob] = people();
  const id = await postPoll(general, { ballot: 'anonymous' });
  voteAs(id, ada ?? '', ['1']);
  voteAs(id, bob ?? '', ['2']);
  const { group, poll } = await openPoll(general);
  await userEvent.click(poll.getByRole('button', { name: 'Close poll' }));
  const dialog = await screen.findByRole('dialog', { name: 'Close this poll?' });
  expect(dialog).toHaveTextContent('from three voters on, the results');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Close poll' }));
  await waitFor(() => {
    expect(poll.getByRole('status')).toHaveTextContent(
      '2 people voted. Fewer than three voted, so the counts stay hidden. The poll is closed.',
    );
  });
  expect(group).not.toHaveTextContent(/votes/);
  expect(poll.queryByText(/someone with the database/)).not.toBeInTheDocument();
  expect(poll.getByText('Closed')).toBeInTheDocument();
  expect(poll.queryByRole('button', { name: 'Close poll' })).not.toBeInTheDocument();
});

/** Closes the poll as another screen would, once this one listens to the
 * channel: every screen hears it. */
async function closeElsewhere(channel: string, messageId: string) {
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain(`channel:${channel}`);
  });
  await api.PATCH('/messages/{messageId}/interaction', {
    params: { path: { messageId } },
    body: { closed: true },
  });
}

test('an anonymous poll closed with three voters shows the results, and its closing is announced', async () => {
  const [ada, bob, carla] = people();
  const id = await postPoll(general, { ballot: 'anonymous' });
  voteAs(id, ada ?? '', ['1']);
  voteAs(id, bob ?? '', ['1']);
  voteAs(id, carla ?? '', ['3']);
  const { group, poll } = await openPoll(general);
  await closeElsewhere(general, id);
  await waitFor(() => {
    expect(poll.getByRole('status')).toHaveTextContent(
      'Vienna: 2 of 3 votes, 67%; Linz: 1 of 3 votes, 33%',
    );
  });
  expect(poll.getByRole('status')).toHaveTextContent('3 people voted.');
  expect(group).toHaveTextContent('0 of 3 votes, 0%');
});

test('a vote that comes in elsewhere refetches the results and is announced politely', async () => {
  const [, bob] = people();
  const id = await postPoll(engineering, {
    closesAt: new Date(Date.now() + 3_600_000).toISOString(),
  });
  const { group, poll } = await openPoll(engineering);
  expect(poll.getByText('Closes')).toBeInTheDocument();
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain(`channel:${engineering}`);
  });
  voteAs(id, bob ?? '', ['2']);
  emitMessageEvent('interaction.answered', id, bob ?? '');
  await waitFor(() => {
    expect(poll.getByRole('status')).toHaveTextContent('Graz: 1 of 1 votes, 100%');
  });
  expect(group).toHaveTextContent('1 of 1 votes, 100%');
  // Ada sent it: she closes it.
  expect(poll.getByRole('button', { name: 'Close poll' })).toBeInTheDocument();
});

/** The poll as a whole, which takes the focus when its controls go. */
const pollGroup = () => screen.getByRole('group', { name: /^Poll from / });

test('after a changeable vote, whose button waits for another choice, the focus stays in the poll', async () => {
  await postPoll(engineering, {}, people()[1]);
  const changeable = await openPoll(engineering);
  await userEvent.click(within(changeable.group).getByRole('radio', { name: 'Graz' }));
  changeable.poll.getByRole('button', { name: 'Vote' }).focus();
  await userEvent.keyboard('{Enter}');
  // Change vote waits for another choice: the poll keeps the focus.
  await waitFor(() => {
    expect(pollGroup()).toHaveFocus();
  });
  expect(changeable.poll.getByRole('button', { name: 'Change vote' })).toBeDisabled();
});

test('after a final vote, whose button goes, the focus stays in the poll', async () => {
  await postPoll(engineering, { votes: 'final' }, people()[1]);
  const { group, poll } = await openPoll(engineering);
  await userEvent.click(within(group).getByRole('radio', { name: 'Linz' }));
  poll.getByRole('button', { name: 'Vote' }).focus();
  await userEvent.keyboard('{Enter}');
  await waitFor(() => {
    expect(poll.queryByRole('button', { name: 'Vote' })).not.toBeInTheDocument();
  });
  expect(pollGroup()).toHaveFocus();
});

test('after closing, whose button goes, the focus stays in the poll', async () => {
  await postPoll(engineering);
  const { poll } = await openPoll(engineering);
  await userEvent.click(poll.getByRole('button', { name: 'Close poll' }));
  const dialog = await screen.findByRole('dialog', { name: 'Close this poll?' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Close poll' }));
  await waitFor(() => {
    expect(poll.getByRole('status')).toHaveTextContent('The poll is closed.');
  });
  expect(poll.queryByRole('button', { name: 'Close poll' })).not.toBeInTheDocument();
  // A frame after the dialog went (jsdom knows no inert: e2e/polls.spec.ts).
  await waitFor(() => {
    expect(pollGroup()).toHaveFocus();
  });
});

/** Holds back the answer to closing a poll until `answer` settles; the
 * mock carries the closing out meanwhile, and its event shows the closed
 * poll first. Settles once the mock carried it out. */
function holdCloseAnswer(answer: Promise<void>): Promise<void> {
  const carried = signal();
  server.use(
    http.patch('/messages/{messageId}/interaction', async ({ request }) => {
      if (request.headers.has('x-held')) return undefined;
      const headers = new Headers(request.headers);
      headers.set('x-held', '1');
      const done = await fetch(request.url, {
        method: 'PATCH',
        headers,
        body: JSON.stringify(await request.json()),
      });
      carried.done();
      await answer;
      return done;
    }),
  );
  return carried.when;
}

/** With the focus on the page, as a mouse reader's while they read
 * elsewhere, the poll closes elsewhere and leaves the focus there. */
async function closedElsewhereKeepsThePage(
  poll: Awaited<ReturnType<typeof openPoll>>['poll'],
  id: string,
) {
  (document.activeElement as HTMLElement | null)?.blur();
  await closeElsewhere(engineering, id);
  await waitFor(() => {
    expect(poll.getByRole('status')).toHaveTextContent('The poll is closed.');
  });
  await new Promise(requestAnimationFrame);
  expect(document.body).toHaveFocus();
}

/** Closes the poll through its dialog. */
async function closeHere(poll: Awaited<ReturnType<typeof openPoll>>['poll']) {
  await userEvent.click(poll.getByRole('button', { name: 'Close poll' }));
  const dialog = await screen.findByRole('dialog', { name: 'Close this poll?' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Close poll' }));
}

test('a poll whose closing shows before its request answers keeps the focus', async () => {
  await postPoll(engineering);
  const { poll } = await openPoll(engineering);
  const answer = signal();
  const carried = holdCloseAnswer(answer.when);
  await closeHere(poll);
  await carried;
  // The event has closed the poll, its button and the dialog with it.
  await waitFor(() => {
    expect(poll.getByRole('status')).toHaveTextContent('The poll is closed.');
  });
  await waitFor(() => {
    expect(pollGroup()).toHaveFocus();
  });
  answer.done();
});

test('a closing the server refuses does not take the focus when the poll closes later', async () => {
  const id = await postPoll(engineering);
  const { poll } = await openPoll(engineering);
  server.use(
    http.patch('/messages/{messageId}/interaction', () =>
      Response.json({ title: 'Conflict', status: 409 }, { status: 409 }),
    ),
  );
  await closeHere(poll);
  const dialog = await screen.findByRole('dialog', { name: 'Close this poll?' });
  expect(
    await within(dialog).findByText('The poll could not be closed. Please try again.'),
  ).toBeInTheDocument();
  await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
  server.resetHandlers();
  await closedElsewhereKeepsThePage(poll, id);
});

test('a poll closed elsewhere leaves the focus where it was', async () => {
  const id = await postPoll(engineering);
  const { poll } = await openPoll(engineering);
  await closedElsewhereKeepsThePage(poll, id);
});

test('an archived channel offers no closing: the server refuses it', async () => {
  await postPoll(general);
  const channel = state.channels.find((c) => c.id === general);
  if (channel) channel.archived = true;
  const { poll } = await openPoll(general);
  expect(poll.getByRole('status')).toHaveTextContent('people voted');
  expect(poll.queryByRole('button', { name: 'Close poll' })).not.toBeInTheDocument();
});
