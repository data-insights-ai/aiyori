// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Toasts } from '@data-insights-ai/ui';
import { render, screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state as chat } from '../../chat/mocks/chatState';
import { chatPages, general, renderChat, send } from '../../chat/testing';
import { mockConnectGoogle, mockPendingSignIns } from '../../connectors/mocks/connectors';
import { ConnectPage } from './ConnectionPages';
import { connectSearch } from './connectSearch';

// Video calls on the mocks (./mocks/calls.ts), signed in as Ada: Google
// Meet is set up, and Ada has not connected a Google account yet
// (Settings → Connectors, the connectors mock).

function renderAt(path: string) {
  window.history.replaceState({}, '', path);
  renderChat(path, [
    ...chatPages,
    { path: '/meetings/connect', component: ConnectPage, validateSearch: connectSearch },
  ]);
}

const composer = () => screen.findByRole('textbox', { name: /^Message #/ });

const newestCard = () => chat.messages.filter((m) => m.channelId === general).at(-1)?.cards?.[0];

test('/meet without a Google account answers privately with a button that connects first', async () => {
  renderAt(`/channels/${general}`);
  const before = chat.messages.length;
  await send(await composer(), '/meet Weekly');
  expect(
    await screen.findByText('Connect your Google Meet account to start the call'),
  ).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'Connect Google Meet' }));
  // Google sends the browser back to the page that starts this call.
  await waitFor(() => {
    expect(mockPendingSignIns()[0]).toMatchObject({
      side: 'person',
      accesses: [],
      returnTo: `/meetings/connect?tool=google&channel=${general}&title=Weekly`,
    });
  });
  expect(chat.messages).toHaveLength(before);
});

test('/meet with a Google account posts the call as a card', async () => {
  mockConnectGoogle([]);
  renderAt(`/channels/${general}`);
  await send(await composer(), '/meet Weekly');
  await waitFor(() => {
    expect(newestCard()?.title).toBe('Weekly');
  });
  expect(newestCard()?.titleLink).toMatch(/^https:\/\/meet\.google\.com\//);
});

test('the command link connects on a press of its button, not on opening it', async () => {
  renderAt(`/meetings/connect?tool=google&channel=${general}&title=Weekly`);
  expect(
    await screen.findByText(
      'Connect a Google account; back here, you start the call with one button.',
    ),
  ).toBeInTheDocument();
  // Anyone can build the link: the page says where and with what title.
  expect(await screen.findByText(/^The call “Weekly” is posted in .*general/)).toBeInTheDocument();
  expect(mockPendingSignIns()).toHaveLength(0);
});

test('back from Google, the person starts the call with a press and lands in its conversation', async () => {
  mockConnectGoogle([]);
  render(<Toasts dismissLabel="Dismiss" />);
  renderAt(`/meetings/connect?tool=google&channel=${general}&title=Weekly`);
  const before = chat.messages.length;
  await userEvent.click(await screen.findByRole('button', { name: 'Start the call' }));
  expect(
    await screen.findByText('The call has started, and its link is in the conversation.'),
  ).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Join the call in Google Meet' })).toBeInTheDocument();
  expect(await composer()).toBeInTheDocument();
  expect(chat.messages).toHaveLength(before + 1);
  expect(newestCard()?.title).toBe('Weekly');
});
