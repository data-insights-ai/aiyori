// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from 'vitest';
import { api } from '../../../api/client';
import { mockRealtime } from '../../../mocks/realtime';
import { state } from './chatState';
import { answerForm } from './formState';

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

/** Posts an anonymous poll and returns its message id. */
async function postAnonymous() {
  const posted = await api.POST('/channels/{channelId}/messages', {
    params: { path: { channelId: engineering } },
    body: { markdown: 'Who leads?', poll: { options: ['Ada', 'Bob'], ballot: 'anonymous' } },
  });
  expect(posted.data?.interaction?.poll).toMatchObject({ ballot: 'anonymous', linkable: true });
  return posted.data?.id ?? '';
}

/** Other people vote for the first option. */
function othersVote(messageId: string, people: string[]) {
  for (const userId of people) {
    answerForm(messageId, {
      userId,
      action: 'vote',
      values: { choice: { selected: ['1'] } },
      answeredAt: '',
    });
  }
}

test('the mock keeps an anonymous poll as the server does: nothing shown until closing, then the counts of three voters', async () => {
  const messageId = await postAnonymous();
  const path = { params: { path: { messageId } } };
  const heard: string[] = [];
  const stop = mockRealtime.subscribe(`channel:${engineering}`, (e) => heard.push(e.type));
  const voted = await api.POST('/messages/{messageId}/interaction/answers', {
    ...path,
    body: choose(['2']),
  });
  expect(voted.data?.interaction).toMatchObject({
    canAnswer: false,
    answerCount: 0,
    poll: { voted: true, voters: 0, countsShown: false, canChange: true },
  });
  expect(voted.data?.interaction?.poll?.myChoice).toBeUndefined();
  expect(voted.data?.interaction?.myAnswer).toBeUndefined();
  othersVote(messageId, ['u-2', 'u-3']);
  stop();
  expect(heard).toEqual([]);
  const open = await api.GET('/messages/{messageId}', path);
  expect(open.data?.interaction?.poll).toMatchObject({ voters: 0, countsShown: false });
  const listed = await api.GET('/messages/{messageId}/interaction/answers', path);
  expect(listed.response.status).toBe(403);
  const closed = await api.PATCH('/messages/{messageId}/interaction', {
    ...path,
    body: { closed: true },
  });
  expect(closed.data?.interaction?.poll).toMatchObject({
    voters: 3,
    countsShown: true,
    linkable: false,
  });
  expect(closed.data?.interaction?.poll?.options.map((o) => o.votes)).toEqual([2, 1]);
});

test('the mock closes an anonymous poll of two voters with how many voted and no counts', async () => {
  const messageId = await postAnonymous();
  othersVote(messageId, ['u-2', 'u-3']);
  const closed = await api.PATCH('/messages/{messageId}/interaction', {
    params: { path: { messageId } },
    body: { closed: true },
  });
  expect(closed.data?.interaction?.poll).toMatchObject({ voters: 2, countsShown: false });
  expect(closed.data?.interaction?.poll?.options.map((o) => o.votes)).toEqual([0, 0]);
});
