// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state as chat } from '../../chat/mocks/chatState';
import { chatPages, general, openAdd, renderChat, send } from '../../chat/testing';
import { mockConnectGoogle } from '../../connectors/mocks/connectors';
import { matchOnly } from '../../../test/media';

// The person's own mail on the mocks (./mocks/myMail.ts), signed in as
// Ada: read only once she connected a Google account with her mail.

const composer = () => screen.findByRole('textbox', { name: /^Message #/ });

function allowPersonalMail() {
  mockConnectGoogle(['personalMail']);
}

test('a person quotes the part of a mail they choose into a message, on a phone, and the "+" closes', async () => {
  matchOnly('(max-width: 720px)');
  allowPersonalMail();
  renderChat(`/channels/${general}`, chatPages);
  const box = await composer();
  await userEvent.click((await openAdd()).getByRole('button', { name: 'Email…' }));
  await screen.findByRole('dialog', { name: 'Share a mail' });
  await userEvent.type(await screen.findByRole('searchbox', { name: 'Search your mail' }), 'offer');
  await userEvent.click(
    await screen.findByRole('button', { name: /^Offer for 40 seats — Grace Hopper/ }),
  );
  const quote = await screen.findByRole('textbox', { name: 'Quote' });
  await waitFor(() => {
    expect((quote as HTMLTextAreaElement).value).toContain('Vienna office');
  });
  await userEvent.clear(quote);
  await userEvent.type(quote, 'Can we start in January with 40 seats?');
  await userEvent.click(screen.getByRole('button', { name: 'Add to message' }));
  expect(screen.queryByRole('dialog', { name: 'Choose what to quote' })).not.toBeInTheDocument();
  await waitFor(() => {
    expect(screen.queryByRole('dialog', { name: 'Add' })).not.toBeInTheDocument();
  });
  await send(box, '');
  await waitFor(() => {
    const sent = chat.messages.filter((m) => m.channelId === general).at(-1)?.markdown ?? '';
    expect(sent).toMatch(/^> \*\*Offer for 40 seats\*\*\n> Grace Hopper /);
    expect(sent).toContain('> Can we start in January with 40 seats?');
    expect(sent).not.toContain('Vienna');
  });
});

test('without personal mail the composer offers no Email', async () => {
  renderChat(`/channels/${general}`, chatPages);
  await composer();
  expect((await openAdd()).queryByRole('button', { name: 'Email…' })).not.toBeInTheDocument();
});
