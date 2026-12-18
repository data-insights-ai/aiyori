// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from 'vitest';
import { api } from '../../../api/client';
import { mockRealtime } from '../../../mocks/realtime';

async function sealedChannel() {
  const c = await api.POST('/channels', {
    body: { name: 'vault-polls', kind: 'private', encrypted: true },
  });
  return c.data?.id ?? '';
}

const post = (channelId: string, sealedPoll: object) =>
  api.POST('/channels/{channelId}/messages', {
    params: { path: { channelId } },
    body: {
      markdown: '',
      ciphertext: 'cXVlc3Rpb24=',
      epoch: 0,
      id: crypto.randomUUID(),
      sealedPoll,
    },
  });

test('the mock keeps a sealed poll as the server does: modes in clear, one ballot per member, closing', async () => {
  const channelId = await sealedChannel();
  const posted = await post(channelId, {});
  expect(posted.data?.sealedPoll).toEqual({
    votes: 'changeable',
    ballot: 'open',
    voters: 0,
    voted: false,
    canVote: true,
    canChange: false,
  });
  expect(posted.data?.interaction).toBeUndefined();
  const path = { params: { path: { messageId: posted.data?.id ?? '' } } };

  const heard: string[] = [];
  const stop = mockRealtime.subscribe(`channel:${channelId}`, (e) => heard.push(e.type));
  const cast = await api.POST('/messages/{messageId}/ballots', {
    ...path,
    body: { ciphertext: 'YmFsbG90', epoch: 0 },
  });
  expect(cast.data?.sealedPoll).toMatchObject({
    voters: 1,
    voted: true,
    canVote: false,
    canChange: true,
  });
  const twice = await api.POST('/messages/{messageId}/ballots', {
    ...path,
    body: { ciphertext: 'YmFsbG90', epoch: 0 },
  });
  expect(twice.response.status).toBe(409);
  await api.POST('/messages/{messageId}/ballots', {
    ...path,
    body: { ciphertext: 'YWdhaW4=', epoch: 0, replace: true },
  });
  const ballots = await api.GET('/messages/{messageId}/ballots', path);
  expect(ballots.data?.items.map((b) => b.ciphertext)).toEqual(['YWdhaW4=']);

  const closed = await api.POST('/messages/{messageId}/sealed-poll/close', path);
  stop();
  expect(closed.data?.sealedPoll).toMatchObject({
    closedAt: expect.any(String) as unknown,
    canChange: false,
  });
  expect(heard).toEqual(['interaction.answered', 'interaction.answered', 'poll.closed']);
  const late = await api.POST('/messages/{messageId}/ballots', {
    ...path,
    body: { ciphertext: 'bGF0ZQ==', epoch: 0, replace: true },
  });
  expect(late.response.status).toBe(409);
});

test('the mock refuses an anonymous sealed poll and one without ciphertext', async () => {
  const channelId = await sealedChannel();
  const anonymous = await post(channelId, { ballot: 'anonymous' });
  expect(anonymous.response.status).toBe(422);
  const plain = await api.POST('/channels/{channelId}/messages', {
    params: { path: { channelId } },
    body: { markdown: 'Lunch?', sealedPoll: {} },
  });
  expect(plain.response.status).not.toBe(201);
});
