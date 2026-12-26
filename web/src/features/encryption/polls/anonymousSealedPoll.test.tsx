// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// An anonymous poll in #general, made end-to-end encrypted, on the mock
// server: a vote waits before it goes, the closed poll is counted on the
// device, and a poll the server describes otherwise, or a box with more
// ballots than members who asked to vote, is said to be what it is. The
// attacks themselves are in crypto/anonymous/anonymousBallots.test.ts.
import { cleanup, screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state } from '../../chat/mocks/chatState';
import { closeSealedPoll, sealedPolls } from '../../chat/mocks/sealedPollState';
import { general, renderChat } from '../../chat/testing';
import { mockSignInAs } from '../../identity/mocks/identity';
import { prfOf } from '../crypto/testing';
import { engineOf } from '../engineClient';
import { post } from '../sealing';
import { ada, bob, bothIn, encrypts } from '../testing';

encrypts(general);

const carol = '0193a5d0-0000-7000-8000-000000000003';
const hour = 60 * 60_000;

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'] });
});
afterEach(() => {
  vi.useRealTimers();
});

const pass = (ms: number) => vi.setSystemTime(Date.now() + ms);

/** Ada's anonymous poll, with Ada, Bob and Carol in the group. */
async function lunchPoll() {
  state.members.get(general)?.add(carol);
  mockSignInAs(carol);
  await engineOf(carol).setUp(prfOf(), 'laptop');
  await bothIn(general);
  await engineOf(ada).invite(general, carol);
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

/** Each votes on their device, and an hour later the ballots are in. */
async function voteAll(id: string, votes: [string, string][]) {
  cleanup();
  for (const [who, choice] of votes) {
    mockSignInAs(who);
    // The device reads the poll before it votes.
    const m = state.messages.find((x) => x.id === id);
    await engineOf(who).read(general, [{ id, ciphertext: m?.ciphertext ?? '' }]);
    await engineOf(who).voteAnonymously(general, id, [choice]);
    await engineOf(who).sendAnonymousBallots();
  }
  pass(hour);
  for (const [who] of votes) await engineOf(who).sendAnonymousBallots();
}

test('a vote waits on the device, and the closed poll is counted there', async () => {
  const { id, box } = await lunchPoll();
  let poll = await pageOf(bob);
  await userEvent.click(await poll.findByRole('radio', { name: 'Sushi' }));
  await userEvent.click(poll.getByRole('button', { name: 'Vote' }));
  expect(
    await poll.findByText(/You voted for Sushi\..*goes to the server by itself/),
  ).toBeInTheDocument();
  expect(poll.getByRole('button', { name: 'Change vote' })).toBeInTheDocument();
  expect(poll.queryByRole('button', { name: 'Close poll' })).not.toBeInTheDocument();
  expect(box.requests).toHaveLength(1);
  expect(box.ballots).toHaveLength(0);

  cleanup();
  await engineOf(bob).sendAnonymousBallots();
  await voteAll(id, [
    [ada, '1'],
    [carol, '2'],
  ]);
  await engineOf(bob).sendAnonymousBallots();
  expect(box.ballots).toHaveLength(3);
  pass(hour);
  closeSealedPoll(id);
  poll = await pageOf(ada);
  expect(await poll.findByText(/3 people voted\. Check code (\d{5} ?){12}/)).toBeInTheDocument();
  expect(poll.getByText('2 of 3 votes, 67%')).toBeInTheDocument();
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

test('a box with more ballots than members who asked for one shows no result', async () => {
  const { id, box } = await lunchPoll();
  await voteAll(id, [
    [ada, '1'],
    [bob, '1'],
    [carol, '1'],
  ]);
  box.requests.pop();
  pass(hour);
  closeSealedPoll(id);
  const poll = await pageOf(ada);
  expect(await screen.findByText('The result cannot be trusted')).toBeInTheDocument();
  expect(poll.queryByText(/of 3 votes/)).not.toBeInTheDocument();
});
