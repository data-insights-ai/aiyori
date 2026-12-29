// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// An anonymous poll in #general, made end-to-end encrypted, on the mock
// server: a vote waits before it goes, the closed poll is counted on the
// device, and a poll the server describes otherwise, or a box with more
// ballots than members who asked to vote, is said to be what it is. The
// attacks themselves are in the tests of crypto/anonymous/.
import { cleanup, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { recordRequests } from '../../../test/requests';
import { state } from '../../chat/mocks/chatState';
import { ballotKeys, closeSealedPoll, sealedPolls } from '../../chat/mocks/pollState';
import { general, renderChat, renderPage } from '../../chat/testing';
import { mockSignInAs } from '../../identity/mocks/identity';
import { prfOf } from '../crypto/testing';
import { engineOf } from '../engineClient';
import { post } from '../sealing';
import { markSealed } from '../sealedChannels';
import { ada, bob, bothIn, encrypts } from '../testing';
import { BallotSender } from './BallotSender';

encrypts(general);

const carol = '0193a5d0-0000-7000-8000-000000000003';
const dave = '0193a5d0-0000-7000-8000-000000000004';
const hour = 60 * 60_000;

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
});
afterEach(() => {
  vi.useRealTimers();
});

/** Ada's anonymous poll, with Ada, Bob, Carol and Dave in the group. */
async function lunchPoll() {
  for (const who of [carol, dave]) {
    state.members.get(general)?.add(who);
    mockSignInAs(who);
    await engineOf(who).setUp(prfOf(), 'laptop');
  }
  await bothIn(general);
  for (const who of [carol, dave]) await engineOf(ada).invite(general, who);
  const closesAt = new Date(Date.now() + 2 * hour).toISOString();
  const poll = { options: ['Pizza', 'Sushi'], ballot: 'anonymous', closesAt } as const;
  const { id } = await post(general, {
    markdown: 'Lunch?',
    poll: { ...poll, options: [...poll.options] },
  });
  const kept = sealedPolls.get(id);
  if (!kept?.box) throw new Error('no anonymous poll');
  return { id, kept, box: kept.box };
}

/** #general on the device of who. */
async function pageOf(who: string) {
  cleanup();
  renderChat(`/channels/${general}`);
  mockSignInAs(who);
  return within(await screen.findByRole('group', { name: 'Poll from Ada Admin' }));
}

/** Bob votes for Sushi on his page, which it returns. */
async function bobVotes() {
  const poll = await pageOf(bob);
  await userEvent.click(await poll.findByRole('radio', { name: 'Sushi' }));
  await userEvent.click(poll.getByRole('button', { name: 'Vote' }));
  return poll;
}

/** Their open pages send each ballot as its time comes. */
async function deliver(people: readonly string[]) {
  for (;;) {
    const due = await Promise.all(people.map((who) => engineOf(who).sendAnonymousBallots()));
    const next = Math.min(...due.map((at) => at ?? Number.POSITIVE_INFINITY));
    if (next === Number.POSITIVE_INFINITY) return;
    vi.setSystemTime(Math.max(Date.now(), next));
  }
}

/** Closes the poll at its time. */
function close(id: string) {
  vi.setSystemTime(Math.max(Date.now(), Date.parse(sealedPolls.get(id)?.closesAt ?? '')));
  closeSealedPoll(id);
}

/** Each votes on their device, and the ballots go in. */
async function voteAll(id: string, votes: [string, string][]) {
  cleanup();
  for (const [who, choice] of votes) {
    mockSignInAs(who);
    // The device reads the poll before it votes.
    const m = state.messages.find((x) => x.id === id);
    await engineOf(who).read(general, [{ id, ciphertext: m?.ciphertext ?? '' }]);
    await engineOf(who).voteAnonymously(general, id, [choice]);
  }
  await deliver(votes.map(([who]) => who));
}

test('a vote waits on the device, and the closed poll is counted there', async () => {
  const { id, box } = await lunchPoll();
  let poll = await bobVotes();
  expect(
    await poll.findByText(/You voted for Sushi\..*goes to the server by itself/),
  ).toBeInTheDocument();
  expect(poll.getByRole('button', { name: 'Change vote' })).toBeInTheDocument();
  // Beside the status line, which a screen reader reads at each change.
  expect(poll.getByText(/Poll code (\d{5} ?){12}/)).toBeInTheDocument();
  expect(poll.getByRole('status')).not.toHaveTextContent('Poll code');
  expect(poll.queryByRole('button', { name: 'Close poll' })).not.toBeInTheDocument();
  expect(box.requests).toHaveLength(1);
  expect(box.ballots).toHaveLength(0);

  await voteAll(id, [
    [ada, '1'],
    [carol, '2'],
  ]);
  await deliver([bob]);
  expect(box.ballots).toHaveLength(3);
  close(id);
  poll = await pageOf(ada);
  expect(await poll.findByText(/3 people voted\./)).toBeInTheDocument();
  expect(poll.getByText(/Check code (\d{5} ?){12}/)).toBeInTheDocument();
  expect(poll.getByRole('status')).not.toHaveTextContent('Check code');
  expect(poll.getByText('2 of 3 votes, 67%')).toBeInTheDocument();
});

test('a token that does not verify is said to be the server’s doing, and ends the vote', async () => {
  const { box } = await lunchPoll();
  vi.spyOn(box, 'issue').mockResolvedValue(btoa('\0'.repeat(384)));
  let poll = await bobVotes();
  expect(await poll.findByText(/something that does not fit this poll/)).toBeInTheDocument();
  poll = await pageOf(bob);
  const status = await poll.findByText(/something that does not fit this poll/);
  expect(status).not.toHaveTextContent('was not in the channel');
  expect(poll.queryByRole('button', { name: 'Vote' })).not.toBeInTheDocument();
});

test('a poll the server calls an open one takes no vote', async () => {
  const { kept } = await lunchPoll();
  kept.ballot = 'open';
  cleanup();
  renderChat(`/channels/${general}`);
  mockSignInAs(bob);
  expect(await screen.findByText('Voting is blocked on this device')).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Vote' })).not.toBeInTheDocument();
});

test('a poll from someone else than its listed author takes no vote', async () => {
  const { id } = await lunchPoll();
  const m = state.messages.find((x) => x.id === id);
  if (!m) throw new Error('no message');
  m.authorId = dave;
  cleanup();
  renderChat(`/channels/${general}`);
  mockSignInAs(bob);
  expect(
    await screen.findByText(/It is not verified that this poll comes from/),
  ).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Vote' })).not.toBeInTheDocument();
});

test('members who were shown different polls are told so in place of a result', async () => {
  const { id } = await lunchPoll();
  await voteAll(id, [
    [ada, '1'],
    [bob, '1'],
    [carol, '1'],
  ]);
  close(id);
  // How a device finds out is in crypto/anonymous/splitPoll.test.ts.
  const split = { state: 'split', others: 2, code: '12345 67890' } as const;
  vi.spyOn(engineOf(ada), 'countAnonymousBallots').mockResolvedValue(split);
  const poll = await pageOf(ada);
  expect(await screen.findByText('Members were shown different polls')).toBeInTheDocument();
  expect(screen.getByText(/^2 members' devices were shown another poll/)).toBeInTheDocument();
  expect(poll.getByText(/Check code 12345 67890/)).toBeInTheDocument();
  expect(poll.queryByText(/of 3 votes/)).not.toBeInTheDocument();
});

test('changing a vote asks the server for nothing', async () => {
  const { id } = await lunchPoll();
  await voteAll(id, [[bob, '1']]);
  const poll = await pageOf(bob);
  await userEvent.click(await poll.findByRole('button', { name: 'Change vote' }));
  const { asked, stop } = recordRequests(['GET', 'POST', 'PUT', 'PATCH', 'DELETE']);
  try {
    await userEvent.click(await poll.findByRole('radio', { name: 'Sushi' }));
    await userEvent.click(poll.getByRole('button', { name: 'Change vote' }));
    expect(
      await poll.findByText(/Your changed vote goes to the server.*your earlier vote counts/),
    ).toBeInTheDocument();
    expect(asked).toEqual([]);
  } finally {
    stop();
  }
});

test('a changed vote that came too late says that the earlier one counts', async () => {
  const { id } = await lunchPoll();
  await voteAll(id, [
    [ada, '1'],
    [bob, '1'],
    [carol, '1'],
  ]);
  await engineOf(bob).voteAnonymously(general, id, ['2']);
  close(id);
  const poll = await pageOf(bob);
  expect(await poll.findByText(/Your earlier vote counts\./)).toBeInTheDocument();
  expect(await poll.findByText('3 of 3 votes, 100%')).toBeInTheDocument();
  expect(poll.getByText(/You voted for Pizza\./)).toBeInTheDocument();
});

test('a key the server takes no more is replaced once', async () => {
  const refused = vi.spyOn(ballotKeys, 'has').mockReturnValueOnce(false);
  const { box } = await lunchPoll();
  expect(refused).toHaveBeenCalledTimes(2);
  expect(box.ballots).toHaveLength(0);
});

test('a ballot goes after its voter left their last encrypted channel', async () => {
  const { id, box } = await lunchPoll();
  cleanup();
  mockSignInAs(bob);
  const m = state.messages.find((x) => x.id === id);
  await engineOf(bob).read(general, [{ id, ciphertext: m?.ciphertext ?? '' }]);
  await markSealed(bob, general);
  await engineOf(bob).voteAnonymously(general, id, ['1']);
  vi.setSystemTime((await engineOf(bob).sendAnonymousBallots()) ?? 0);
  state.members.get(general)?.delete(bob);
  renderPage(BallotSender);
  mockSignInAs(bob);
  await waitFor(() => {
    expect(box.ballots).toHaveLength(1);
  });
});

test('a box with more ballots than members who asked for one shows no result', async () => {
  const { id, box } = await lunchPoll();
  await voteAll(id, [
    [ada, '1'],
    [bob, '1'],
    [carol, '1'],
  ]);
  box.requests.pop();
  close(id);
  const poll = await pageOf(ada);
  expect(await screen.findByText('The result cannot be trusted')).toBeInTheDocument();
  expect(poll.queryByText(/of 3 votes/)).not.toBeInTheDocument();
});

test('votes no member is proven to have asked for show under a warning', async () => {
  const { id, box } = await lunchPoll();
  await voteAll(id, [
    [ada, '1'],
    [bob, '1'],
    [carol, '1'],
    [dave, '1'],
  ]);
  box.requests.pop();
  box.erased = 1;
  close(id);
  const poll = await pageOf(ada);
  expect(await screen.findByText('Not every vote is proven')).toBeInTheDocument();
  expect(poll.getByText('4 of 4 votes, 100%')).toBeInTheDocument();
});

test('a poll of two votes says that there are too few', async () => {
  const { id } = await lunchPoll();
  await voteAll(id, [
    [ada, '1'],
    [bob, '1'],
  ]);
  close(id);
  const poll = await pageOf(ada);
  expect(await poll.findByText(/Fewer than three voted/)).toBeInTheDocument();
  expect(poll.getByText(/members were shown different polls/)).toBeInTheDocument();
  expect(poll.getByText(/Poll code (\d{5} ?){12}/)).toBeInTheDocument();
});
