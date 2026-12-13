// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state as chat } from '../../chat/mocks/chatState';
import { chatPages, general, openAdd, renderChat, send } from '../../chat/testing';
import { mockConnectGoogle } from '../../connectors/mocks/connectors';

// Google Drive on the mocks (../mocks/drive.ts), signed in as Ada:
// Google is set up, and Ada reads no Drive until she connects an account
// with it (Settings → Connectors).

function renderAt(path: string) {
  renderChat(path, chatPages);
}

const composer = () => screen.findByRole('textbox', { name: /^Message #/ });

test('a person links a Drive file from the composer, and it shows as its card', async () => {
  mockConnectGoogle(['drive']);
  renderAt(`/channels/${general}`);
  const box = await composer();
  await userEvent.click((await openAdd()).getByRole('button', { name: 'Google Drive…' }));
  const dialog = await screen.findByRole('dialog', { name: 'Link a file from Google Drive' });
  await userEvent.type(await screen.findByRole('searchbox', { name: 'Search your Drive' }), 'ACME');
  await userEvent.click(
    await screen.findByRole('button', { name: 'Offer ACME 2027, by Bob Builder' }),
  );
  expect(dialog).not.toBeInTheDocument();
  expect(screen.queryByRole('dialog', { name: 'Add' })).not.toBeInTheDocument();
  expect(box).toHaveTextContent('Offer ACME 2027');
  await send(box, '');
  await waitFor(() => {
    expect(chat.messages.filter((m) => m.channelId === general).at(-1)?.markdown).toContain(
      'https://docs.google.com/document/d/mock-offer/edit',
    );
  });
  expect(await screen.findByRole('link', { name: 'Offer ACME 2027' })).toHaveAttribute(
    'href',
    'https://docs.google.com/document/d/mock-offer/edit',
  );
  // The card follows the message; the composer's own link to the file
  // can be found before it, until the composer clears.
  expect(await screen.findByText(/^Bob Builder · changed/)).toBeInTheDocument();
});

test('without Drive the composer offers none and a Drive link stays plain', async () => {
  renderAt(`/channels/${general}`);
  await send(await composer(), 'see https://docs.google.com/document/d/mock-offer/edit');
  await waitFor(() => {
    expect(chat.messages.filter((m) => m.channelId === general).at(-1)?.markdown).toMatch(
      /^see https/,
    );
  });
  expect(
    (await openAdd()).queryByRole('button', { name: 'Google Drive…' }),
  ).not.toBeInTheDocument();
  expect(screen.queryByRole('list', { name: 'Google Drive files' })).not.toBeInTheDocument();
});
