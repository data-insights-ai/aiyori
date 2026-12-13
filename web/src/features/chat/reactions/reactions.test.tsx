// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state } from '../mocks/chatState';
import { mockRealtime } from '../../../mocks/realtime';
import { mockReactionFromBob } from '../mocks/reactions';
import { general, renderChat } from '../testing';
import { nextCell } from '../emojipicker/gridKeys';

// #general on the mocks (src/features/chat/mocks/chatSeedExtras.ts): Bob's welcome has
// 👋 from Carla, Devika and Ada, and 🎉 from Devika.

async function welcome() {
  renderChat(`/channels/${general}`);
  const list = await screen.findByRole('feed', { name: 'Messages' });
  const text = await within(list).findByText('Aiyori');
  const item = text.closest('article');
  if (!item) throw new Error('no message');
  return item;
}

test('reactions show their counts, who reacted, and toggle', async () => {
  const message = await welcome();
  const wave = within(message).getByRole('button', { name: '3 people reacted with waving hand' });
  expect(wave).toHaveAttribute('aria-pressed', 'true');
  expect(wave).toHaveAccessibleDescription('Carla Reyes, Devika Rao, and you');
  const party = within(message).getByRole('button', { name: '1 person reacted with party popper' });
  expect(party).toHaveAttribute('aria-pressed', 'false');

  await userEvent.click(wave);
  expect(
    await within(message).findByRole('button', { name: '2 people reacted with waving hand' }),
  ).toHaveAttribute('aria-pressed', 'false');
  await userEvent.click(party);
  expect(
    await within(message).findByRole('button', { name: '2 people reacted with party popper' }),
  ).toHaveAttribute('aria-pressed', 'true');
});

test('the picker finds an emoji by name and works with the keyboard', async () => {
  const message = await welcome();
  const add = within(message).getAllByRole('button', { name: 'Add a reaction' })[0];
  if (!add) throw new Error('no add button');
  await userEvent.click(add);
  const picker = await screen.findByRole('dialog', { name: 'Add a reaction' });
  const search = within(picker).getByRole('searchbox', { name: 'Search emoji' });
  await waitFor(() => {
    expect(search).toHaveFocus();
  });
  await userEvent.type(search, 'rak');
  expect(within(picker).getByRole('status')).toHaveTextContent('No emoji found.');
  await userEvent.clear(search);
  await userEvent.type(search, 'rock{ArrowDown}');
  expect(within(picker).getByRole('button', { name: 'rocket' })).toHaveFocus();
  await userEvent.keyboard('{Enter}');
  expect(
    await within(message).findByRole('button', { name: '1 person reacted with rocket' }),
  ).toHaveAttribute('aria-pressed', 'true');
  expect(screen.queryByRole('dialog', { name: 'Add a reaction' })).not.toBeInTheDocument();
  expect(add).toHaveFocus();

  // The emoji is now first among the recent ones.
  await userEvent.click(add);
  const again = await screen.findByRole('group', { name: 'Recent' });
  expect(within(again).getAllByRole('button')[0]).toHaveAccessibleName('rocket');
  await userEvent.keyboard('{Escape}');
});

test("someone else's reaction appears without reload", async () => {
  const message = await welcome();
  await waitFor(() => {
    expect(mockRealtime.topics()).toContain(`channel:${general}`);
  });
  const welcomeId = state.messages.find((m) => m.markdown.startsWith('Welcome'))?.id ?? '';
  mockReactionFromBob(welcomeId, '🔥');
  expect(
    await within(message).findByRole('button', { name: '1 person reacted with fire' }),
  ).toHaveAccessibleDescription(/^Bob/);
});

test('arrow keys move through the grid and stop at its ends', () => {
  expect(nextCell(0, 20, 'ArrowRight', 8)).toBe(1);
  expect(nextCell(0, 20, 'ArrowLeft', 8)).toBe(0);
  expect(nextCell(3, 20, 'ArrowDown', 8)).toBe(11);
  expect(nextCell(15, 20, 'ArrowDown', 8)).toBe(19);
  expect(nextCell(3, 20, 'ArrowUp', 8)).toBe(0);
  expect(nextCell(5, 20, 'End', 8)).toBe(19);
  expect(nextCell(5, 20, 'Home', 8)).toBe(0);
  expect(nextCell(5, 20, 'a', 8)).toBeUndefined();
});
