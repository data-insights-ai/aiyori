// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { act, renderHook, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';

import { mockMessageFromBob } from '../mocks/fromBob';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockTypingFrom } from '../mocks/organizing';
import { api } from '../../../api/client';
import { server } from '../../../mocks/server';
import { scrollToEnds } from '../../../test/intersection';
import { addMessage, state } from '../mocks/chatState';
import { isolated } from '../place';
import { chooseMessageAction, general, offersMessageAction, renderChat } from '../testing';
import { typingEvent, typingShownFor, useTyping } from '../presence/typing';

// Pins, saves, statuses, presence and typing on the mocks, signed in as Ada
// (src/features/chat/mocks/organizing.ts).

const messages = () => screen.findByRole('feed', { name: 'Messages' });
const bob = () => {
  const person = mockAccounts()[1];
  if (!person) throw new Error('no mock account');
  return person;
};

test('someone typing shows under the composer until their message arrives', async () => {
  renderChat(`/channels/${general}`);
  const line = (await screen.findByRole('textbox', { name: 'Message #general' }))
    .closest('form')
    ?.querySelector('.typing');
  act(() => {
    mockTypingFrom(bob().id, general);
  });
  await waitFor(() => {
    expect(line).toHaveTextContent(`${isolated('Bob')} is typing…`);
  });
  expect(line).toHaveAttribute('aria-live', 'polite');
  act(() => {
    mockMessageFromBob(general, 'Here it is');
  });
  await waitFor(() => {
    expect(line?.textContent).toBe('');
  });
});

test('a typing signal that does not get through is no unhandled error', async () => {
  const unhandled = vi.fn();
  process.on('unhandledRejection', unhandled);
  const asked = vi.fn(() => HttpResponse.error());
  server.use(http.post('/api/v1/channels/:channelId/typing', asked));
  renderChat(`/channels/${general}`);
  await userEvent.type(await screen.findByRole('textbox', { name: 'Message #general' }), 'a');
  await waitFor(() => {
    expect(asked).toHaveBeenCalled();
  });
  // Another call and its answer: the failed one is through by then.
  await act(() => api.GET('/channels'));
  await new Promise((resolve) => setTimeout(resolve, 0));
  process.off('unhandledRejection', unhandled);
  expect(unhandled).not.toHaveBeenCalled();
});

test('typing ends by itself after a few seconds', () => {
  vi.useFakeTimers();
  try {
    const { result } = renderHook(() => useTyping('c1'));
    act(() => {
      typingEvent({ type: 'typing.started', channelId: 'c1', userId: 'u1' });
      typingEvent({ type: 'typing.started', channelId: 'c1', userId: 'u2', threadRootId: 't1' });
    });
    expect(result.current).toEqual(['u1']);
    act(() => {
      vi.advanceTimersByTime(typingShownFor);
    });
    expect(result.current).toEqual([]);
  } finally {
    vi.useRealTimers();
  }
});

test('saved messages go on past the first page', async () => {
  for (let i = 0; i < 60; i++) {
    const m = addMessage(general, bob().id, `Keep ${String(i)}`);
    await api.PUT('/saved-messages/{messageId}', { params: { path: { messageId: m.id } } });
  }
  renderChat('/saved');
  expect(await screen.findByText('Keep 59')).toBeInTheDocument();
  expect(screen.queryByText('Keep 0')).not.toBeInTheDocument();
  scrollToEnds();
  expect(await screen.findByText('Keep 0')).toBeInTheDocument();
});

test('a message is pinned to its channel and saved for later', async () => {
  const router = renderChat(`/channels/${general}`);
  const list = await messages();
  const item = (await within(list).findByText('Thanks, Carla. I put it in the calendar.')).closest(
    'article',
  );
  if (!item) throw new Error('no message');
  await chooseMessageAction(item, 'Pin to the channel');
  await userEvent.click(await screen.findByRole('button', { name: '1 pinned message' }));
  const pins = await screen.findByRole('dialog', { name: 'Pinned in #general' });
  expect(
    within(pins).getByText(`Pinned by ${isolated('Ada Admin')}`, { exact: false }),
  ).toBeInTheDocument();
  await userEvent.click(within(pins).getByRole('link', { name: 'Show in conversation' }));
  // The pin opens the message where it is, and the dialog closes.
  await waitFor(() => {
    expect(router.state.location.href).toMatch(/[?&]message=/);
  });
  expect(screen.queryByRole('dialog', { name: 'Pinned in #general' })).not.toBeInTheDocument();
  await userEvent.click(await screen.findByRole('button', { name: '1 pinned message' }));
  const again = await screen.findByRole('dialog', { name: 'Pinned in #general' });
  await userEvent.click(within(again).getByRole('button', { name: 'Unpin' }));
  expect(await within(again).findByText(/Nothing is pinned yet/)).toBeInTheDocument();
  await userEvent.click(within(again).getByRole('button', { name: 'Close' }));

  await chooseMessageAction(item, 'Save for later');
  await waitFor(async () => {
    expect(await offersMessageAction(item, 'Remove from saved')).toBe(true);
  });
  await act(() => router.navigate({ to: '/saved' }));
  expect(await screen.findByRole('heading', { name: 'Saved', level: 1 })).toBeInTheDocument();
  // The page names itself once: no card or bar repeats it.
  expect(screen.getAllByText(/^Saved( messages)?$/)).toHaveLength(1);
  const open = await screen.findByRole('link', { name: 'In #general' });
  // A saved message opens at itself, not only its channel.
  expect(open.getAttribute('href')).toMatch(/[?&]message=/);
});

test('a saved message of an encrypted channel shows not what the server lists as its text', async () => {
  const channel = state.channels.find((c) => c.id === general);
  const message = state.messages.find((m) => m.channelId === general && m.markdown !== '');
  if (!channel || !message) throw new Error('no message in #general');
  const text = message.markdown;
  state.saved.set(message.id, { id: message.id, savedAt: new Date().toISOString() });
  channel.encrypted = true;
  try {
    renderChat('/saved');
    expect(
      await screen.findByText('End-to-end encrypted: it opens in the conversation.'),
    ).toBeInTheDocument();
    expect(screen.queryByText(text)).not.toBeInTheDocument();
  } finally {
    channel.encrypted = false;
    state.saved.delete(message.id);
  }
});

test('statuses stand beside names and presence is said in words', async () => {
  renderChat(`/channels/${general}`);
  // Bob's status from the demo stands beside his messages.
  expect(
    (await within(await messages()).findAllByText(`Status: ${isolated('On holiday')}`))[0],
  ).toBeInTheDocument();
  await userEvent.click(await screen.findByRole('button', { name: '4 members' }));
  const dialog = await screen.findByRole('dialog', { name: 'Members of #general' });
  const row = within(dialog).getByText('Bob').closest('li');
  if (!row) throw new Error('no member row');
  expect(within(row).getByText('Online')).toBeInTheDocument();
  expect(within(row).getByText('On holiday')).toBeInTheDocument();
});
