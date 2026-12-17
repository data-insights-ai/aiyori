// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from 'vitest';
import { api } from '../../../api/client';
import { mockRealtime } from '../../../mocks/realtime';
import { state } from './chatState';

const engineering = state.channels.find((c) => c.name === 'engineering')?.id ?? '';

const choose = (selected: string[], replace = false) => ({
  action: 'vote',
  values: { choice: { selected } },
  replace,
});

test('the mock takes a poll as the server does: a form, votes, a replaced vote and its closing', async () => {
  const posted = await api.POST('/channels/{channelId}/messages', {
    params: { path: { channelId: engineering } },
    body: { markdown: 'Where do we meet?', poll: { options: ['Vienna', 'Graz', 'Linz'] } },
  });
  const poll = posted.data?.interaction?.poll;
  expect(poll).toMatchObject({
    votes: 'changeable',
    ballot: 'open',
    recordsDecision: true,
    voters: 0,
  });
  expect(poll?.options.map((o) => o.label)).toEqual(['Vienna', 'Graz', 'Linz']);
  const messageId = posted.data?.id ?? '';
  const path = { params: { path: { messageId } } };

  const voted = await api.POST('/messages/{messageId}/interaction/answers', {
    ...path,
    body: choose(['2']),
  });
  // A client that knows only forms offers no second vote.
  expect(voted.data?.interaction).toMatchObject({
    canAnswer: false,
    poll: { voters: 1, myChoice: ['2'], canChange: true },
  });
  const again = await api.POST('/messages/{messageId}/interaction/answers', {
    ...path,
    body: choose(['1']),
  });
  expect(again.response.status).toBe(409);
  const replaced = await api.POST('/messages/{messageId}/interaction/answers', {
    ...path,
    body: choose(['3'], true),
  });
  expect(replaced.data?.interaction?.poll?.options.map((o) => o.votes)).toEqual([0, 0, 1]);

  const heard: string[] = [];
  const stop = mockRealtime.subscribe(`channel:${engineering}`, (e) => heard.push(e.type));
  const closed = await api.PATCH('/messages/{messageId}/interaction', {
    ...path,
    body: { closed: true },
  });
  stop();
  expect(closed.data?.interaction).toMatchObject({
    closedAt: expect.any(String) as unknown,
    poll: { canChange: false },
  });
  expect(heard).toContain('poll.closed');
  const late = await api.POST('/messages/{messageId}/interaction/answers', {
    ...path,
    body: choose(['1'], true),
  });
  expect(late.response.status).toBe(409);
});
