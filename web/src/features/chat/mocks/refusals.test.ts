// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { api } from '../../../api/client';
import { state } from './chatState';

// The mock refuses what the server refuses (internal/chat), so a page that
// does not handle it shows here.

const general = () => state.channels.find((c) => c.name === 'general')?.id ?? '';

const status = async (call: Promise<{ response: Response }>) => (await call).response.status;

test.each([
  ['with a space', 422],
  ['café-büro', 422],
  ['-dash', 422],
  ['a'.repeat(81), 422],
  ['#Project-1', 201],
])('a channel named %s answers %i', async (name, answer) => {
  expect(
    await status(api.POST('/channels', { body: { name, kind: 'public', encrypted: false } })),
  ).toBe(answer);
});

test('a channel is not renamed to what is no name', async () => {
  const call = api.PATCH('/channels/{channelId}', {
    params: { path: { channelId: general() } },
    body: { name: 'with a space' },
  });
  expect(await status(call)).toBe(422);
});

test.each([
  ['nothing but blanks', ' \n', 422],
  ['40,001 characters', 'a'.repeat(40_001), 422],
  ['40,000 characters', '😀'.repeat(40_000), 201],
])('a message of %s answers', async (_, markdown, answer) => {
  const call = api.POST('/channels/{channelId}/messages', {
    params: { path: { channelId: general() } },
    body: { markdown },
  });
  expect(await status(call)).toBe(answer);
});

test('an edit is held to the same length', async () => {
  const { data } = await api.POST('/channels/{channelId}/messages', {
    params: { path: { channelId: general() } },
    body: { markdown: 'short' },
  });
  const call = api.PATCH('/messages/{messageId}', {
    params: { path: { messageId: data?.id ?? '' } },
    body: { markdown: 'a'.repeat(40_001) },
  });
  expect(await status(call)).toBe(422);
});
