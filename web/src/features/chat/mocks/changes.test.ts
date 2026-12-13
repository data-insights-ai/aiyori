// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { expect, test } from 'vitest';
import { api } from '../../../api/client';
import { mockRealtime } from '../../../mocks/realtime';
import { me, state } from './chatState';

test('the mock keeps a channel’s changes at their positions and resets a position it never had', async () => {
  const channelId = state.channels.at(0)?.id;
  if (!channelId) throw new Error('the seed has no channel');
  const heard: (number | undefined)[] = [];
  const stop = mockRealtime.subscribe(`channel:${channelId}`, (e) => heard.push(e.seq));
  mockRealtime.emit(`channel:${channelId}`, { type: 'message.posted', channelId, messageId: 'm1' });
  mockRealtime.emit(`channel:${channelId}`, { type: 'typing.started', channelId, userId: 'u1' });
  mockRealtime.emit(`channel:${channelId}`, {
    type: 'reaction.added',
    channelId,
    messageId: 'm2',
    threadRootId: 'm1',
  });
  // Another topic's copy and typing take no position.
  mockRealtime.emit('user:u1', { type: 'channels.changed', channelId });
  stop();
  expect(heard).toEqual([1, undefined, 2]);

  const params = { path: { channelId } };
  const all = await api.GET('/channels/{channelId}/changes', { params });
  expect(all.data).toEqual({
    items: [
      { seq: 1, kind: 'message.posted', messageId: 'm1' },
      { seq: 2, kind: 'reaction.added', messageId: 'm2', threadRootId: 'm1' },
    ],
    seq: 2,
    reset: false,
  });
  const rest = await api.GET('/channels/{channelId}/changes', {
    params: { ...params, query: { since: 1 } },
  });
  expect(rest.data?.items.map((c) => c.seq)).toEqual([2]);
  const past = await api.GET('/channels/{channelId}/changes', {
    params: { ...params, query: { since: 9 } },
  });
  expect(past.data).toEqual({ items: [], seq: 2, reset: true });
});

test('the mock syncs what changed since its cursor and resets a cursor it did not give', async () => {
  const channelId = state.channels.at(0)?.id;
  if (!channelId) throw new Error('the seed has no channel');
  const first = await api.GET('/sync');
  expect(first.data).toMatchObject({ reset: true, changes: [] });
  const cursor = first.data?.cursor ?? '';

  mockRealtime.emit(`channel:${channelId}`, { type: 'message.posted', channelId, messageId: 'm1' });
  mockRealtime.emit(`user:${me()}`, { type: 'mention.added', channelId, messageId: 'm1' });
  mockRealtime.emit('user:someone-else', { type: 'mention.added', channelId, messageId: 'm1' });
  const next = await api.GET('/sync', { params: { query: { cursor } } });
  expect(next.data?.reset).toBe(false);
  expect(next.data?.channels).toMatchObject([{ channelId, seq: 1, lastMsgSeq: 1, lastMetaSeq: 0 }]);
  expect(next.data?.changes).toEqual([{ kind: 'mention.added', channelId, messageId: 'm1' }]);

  const quiet = await api.GET('/sync', { params: { query: { cursor: next.data?.cursor ?? '' } } });
  expect(quiet.data).toMatchObject({ reset: false, channels: [], changes: [] });
  const foreign = await api.GET('/sync', { params: { query: { cursor: 'another' } } });
  expect(foreign.data?.reset).toBe(true);
});

test('the mock tells people on their own topic how a conversation stands and of news in a thread', () => {
  const channelId = state.channels.at(0)?.id;
  if (!channelId) throw new Error('the seed has no channel');
  const own: unknown[] = [];
  const stop = mockRealtime.subscribe(`user:${me()}`, (e) => own.push(e));
  const topic = `channel:${channelId}`;
  mockRealtime.emit(topic, { type: 'message.posted', channelId, messageId: 'm1' });
  mockRealtime.emit(topic, { type: 'reaction.added', channelId, messageId: 'm1' });
  mockRealtime.emit(topic, {
    type: 'message.posted',
    channelId,
    messageId: 'm2',
    threadRootId: 'm1',
  });
  mockRealtime.emit(topic, { type: 'channel.updated', channelId });
  mockRealtime.emit(topic, { type: 'typing.started', channelId, userId: 'u1' });
  // A reaction and typing change nothing a list shows.
  expect(own).toEqual([
    { type: 'channel.advanced', channelId, seq: 1, lastMsgSeq: 1 },
    { type: 'thread.advanced', channelId, threadRootId: 'm1' },
    { type: 'channel.advanced', channelId, seq: 4, lastMetaSeq: 4 },
  ]);

  // A reply shown in the channel too is news in both; an answer in a
  // thread is news there when it closes, and not while it is written; a
  // deleted reply that stayed in its thread changes no list.
  own.length = 0;
  const reply = { channelId, messageId: 'm3', threadRootId: 'm1' };
  mockRealtime.emit(topic, { type: 'message.posted', ...reply }, { alsoInChannel: true });
  mockRealtime.emit(topic, { type: 'answer.updated', ...reply });
  mockRealtime.emit(topic, { type: 'answer.updated', ...reply }, { closed: true });
  mockRealtime.emit(topic, { type: 'message.deleted', ...reply });
  mockRealtime.emit(topic, { type: 'message.deleted', ...reply }, { alsoInChannel: true });
  stop();
  expect(own).toEqual([
    { type: 'channel.advanced', channelId, seq: 5, lastMsgSeq: 5 },
    { type: 'thread.advanced', channelId, threadRootId: 'm1' },
    { type: 'thread.advanced', channelId, threadRootId: 'm1' },
    { type: 'channel.advanced', channelId, seq: 9, lastMetaSeq: 9 },
  ]);
});
