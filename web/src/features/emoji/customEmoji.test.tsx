// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { Outlet } from '@tanstack/react-router';

import { me } from '../chat/mocks/chatState';
import { mockEmojiFromBob } from './mocks/emoji';
import { mockMeAs } from '../identity/mocks/identity';
import { mockRealtime } from '../../mocks/realtime';
import { resetWorkspaceMock } from '../workspace/mocks/workspace';
import { SignedInTopics } from '../../realtime/useTopic';
import { CustomEmojiPage } from './CustomEmojiPage';
import { chatPages, general, renderChat, send } from '../chat/testing';

// The emoji mock (src/features/chat/mocks/emoji.ts) starts with :shipit:, added by Bob;
// Ada, signed in, is an admin.

function renderAt(path: string) {
  renderChat(path, [...chatPages, { path: '/settings/emoji', component: CustomEmojiPage }], () => (
    <>
      <SignedInTopics me={me()} />
      <Outlet />
    </>
  ));
}

const png = () =>
  new File(
    [Uint8Array.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13])],
    'party.png',
    {
      type: 'image/png',
    },
  );

test('a custom emoji shows in a message by its name, and as itself once unknown', async () => {
  renderAt(`/channels/${general}`);
  const composer = await screen.findByLabelText('Message #general');
  await send(composer, 'Ready :shipit: but not :nope: or `:shipit:`');
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  const image = await within(feed).findByRole('img', { name: ':shipit:' });
  expect(image).toHaveAttribute(
    'src',
    expect.stringMatching(/^\/api\/v1\/emoji\/shipit\/image\?v=/),
  );
  expect(within(feed).getByText(':nope:', { exact: false })).toBeInTheDocument();
  expect(within(feed).getAllByRole('img', { name: ':shipit:' })).toHaveLength(1);
});

test('the reaction picker offers the custom emoji and reacts with it', async () => {
  renderAt(`/channels/${general}`);
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  const message = (await within(feed).findByText('Aiyori')).closest('article');
  if (!message) throw new Error('no message');
  const add = within(message).getAllByRole('button', { name: 'Add a reaction' })[0];
  if (!add) throw new Error('no add button');
  await userEvent.click(add);
  const custom = await screen.findByRole('group', { name: 'Custom' });
  await userEvent.click(within(custom).getByRole('button', { name: ':shipit:' }));
  const chip = await within(message).findByRole('button', {
    name: '1 person reacted with :shipit:',
  });
  expect(chip).toHaveAttribute('aria-pressed', 'true');
});

test('a member adds an emoji, and an emoji someone else adds appears without reload', async () => {
  renderAt('/settings/emoji');
  await userEvent.click(await screen.findByRole('button', { name: 'Add an emoji' }));
  await userEvent.type(screen.getByLabelText('Name'), 'party');
  const input = document.querySelector<HTMLInputElement>('input[type=file]');
  if (!input) throw new Error('no file input');
  await userEvent.upload(input, png());
  await userEvent.click(screen.getByRole('button', { name: 'Add emoji' }));
  expect(await screen.findByRole('button', { name: 'Delete :party:' })).toBeInTheDocument();

  await waitFor(() => {
    expect(mockRealtime.topics()).toContain('public-channels');
  });
  mockEmojiFromBob('tada-cat');
  expect(await screen.findByText(':tada-cat:')).toBeInTheDocument();
});

test('an admin deletes an emoji someone else added', async () => {
  renderAt('/settings/emoji');
  await userEvent.click(await screen.findByRole('button', { name: 'Delete :shipit:' }));
  expect(await screen.findByText('No custom emoji yet')).toBeInTheDocument();
});

test('a member cannot add where only admins add custom emoji', async () => {
  resetWorkspaceMock({ emojiCreation: 'admins' });
  renderAt('/settings/emoji');
  mockMeAs('member');
  expect(
    await screen.findByText('In this workspace only admins add custom emoji.'),
  ).toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Add an emoji' })).not.toBeInTheDocument();
  expect(screen.queryByRole('button', { name: 'Delete :shipit:' })).not.toBeInTheDocument();
});
