// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// A sealed poll in #general, made end-to-end encrypted, on the mock
// server: Ada's and Bob's devices each seal a ballot, and both tally the
// same; a ballot the server lists under Bob that Ada's device sealed is
// not counted; the poll stops taking votes at closesAt by the browser's
// clock.
import { act, cleanup, screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state } from '../../chat/mocks/chatState';
import { sealedPolls } from '../../chat/mocks/sealedPollState';
import { general, renderChat } from '../../chat/testing';
import { mockSignInAs } from '../../identity/mocks/identity';
import { prfOf } from '../crypto/testing';
import { engineOf, forgetEngines } from '../engineClient';
import { post } from '../sealing';

const ada = '0193a5d0-0000-7000-8000-000000000001';
const bob = '0193a5d0-0000-7000-8000-000000000002';

const channel = () => {
  const c = state.channels.find((x) => x.id === general);
  if (!c) throw new Error('no #general');
  return c;
};

let kept: typeof state.messages = [];

beforeEach(() => {
  kept = state.messages;
  state.messages = kept.filter((m) => m.channelId !== general);
  channel().encrypted = true;
});

afterEach(() => {
  forgetEngines();
  state.messages = kept;
  channel().encrypted = false;
});

/** Ada and Bob with keys, both in #general's group, and Ada's poll. */
async function lunchPoll(closesAt?: string) {
  for (const who of [bob, ada]) {
    mockSignInAs(who);
    await engineOf(who).setUp(prfOf(), 'laptop');
  }
  await engineOf(ada).send(general, { text: 'hello', files: [] }, {});
  await engineOf(ada).invite(general, bob);
  return post(general, {
    markdown: 'Lunch?',
    poll: { options: ['Pizza', 'Sushi', 'Pasta'], ...(closesAt ? { closesAt } : {}) },
  });
}

/** #general on the device of who, and its poll. */
async function pollOn(who: string) {
  cleanup();
  renderChat(`/channels/${general}`);
  // After the render, before its first request answers: the page is who's.
  mockSignInAs(who);
  return within(await screen.findByRole('group', { name: 'Poll from Ada Admin' }));
}

async function vote(who: string, option: string) {
  const poll = await pollOn(who);
  await userEvent.click(await poll.findByRole('radio', { name: option }));
  await userEvent.click(poll.getByRole('button', { name: 'Vote' }));
  expect(await poll.findByText(new RegExp(`You voted for ${option}\\.`))).toBeInTheDocument();
}

async function results(who: string) {
  const poll = await pollOn(who);
  await poll.findByText(/2 people voted\./);
  return ['Pizza', 'Sushi', 'Pasta'].map((o) =>
    descriptionOf(poll.getByRole('radio', { name: o })),
  );
}

const descriptionOf = (el: HTMLElement) =>
  (el.getAttribute('aria-describedby') ?? '')
    .split(' ')
    .map((id) => document.getElementById(id)?.textContent ?? '')
    .join(' ')
    .trim();

test('two devices vote on a sealed poll, and both tally the same', async () => {
  const sent = await lunchPoll();
  expect(sealedPolls.get(sent.id)).toMatchObject({ votes: 'changeable', ballot: 'open' });
  // The server keeps no question and no option.
  expect(JSON.stringify(state.messages.find((m) => m.id === sent.id))).not.toMatch(/Pizza|Lunch/);

  await vote(ada, 'Pizza');
  await vote(bob, 'Sushi');
  const onBob = await results(bob);
  const onAda = await results(ada);
  expect(onAda).toEqual([
    expect.stringContaining('1 of 2 votes'),
    expect.stringContaining('1 of 2 votes'),
    expect.stringContaining('0 of 2 votes'),
  ]);
  expect(onBob).toEqual(onAda);
  const poll = await pollOn(ada);
  expect(await poll.findByText(/Chosen by Bob/)).toBeInTheDocument();
});

test('a ballot listed under one voter that another’s device sealed is dropped and said so', async () => {
  const sent = await lunchPoll();
  await vote(ada, 'Pizza');
  // The server lists Ada's ciphertext once more, as Bob's.
  const listed = sealedPolls.get(sent.id)?.ballots ?? [];
  const hers = listed[0];
  if (!hers) throw new Error('no ballot');
  listed.push({ ...hers, userId: bob });
  const poll = await pollOn(bob);
  expect(await poll.findByText(/1 ballot was not counted/)).toBeInTheDocument();
  expect(poll.getByText(/1 person voted\./)).toBeInTheDocument();
});

test('a sealed poll stops taking votes at its closing time by this browser’s clock', async () => {
  await lunchPoll(new Date(Date.now() + 60_000).toISOString());
  vi.useFakeTimers({ shouldAdvanceTime: true, now: Date.now() });
  try {
    const poll = await pollOn(bob);
    expect(await poll.findByRole('button', { name: 'Vote' })).toBeInTheDocument();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(61_000);
    });
    expect(poll.queryByRole('button', { name: 'Vote' })).not.toBeInTheDocument();
    expect(poll.getByText(/The poll is closed\./)).toBeInTheDocument();
  } finally {
    vi.useRealTimers();
  }
});
