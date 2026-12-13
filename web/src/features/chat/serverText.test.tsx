// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';

import { createQueryClient } from '../../app/queryClient';
import { chatKeys } from './queries';
import { ServerText } from './serverText';
import { general } from './testing';

// What the server lists as a message's text shows only once its
// conversation is known not to be end-to-end encrypted (ADR 0006).

function renderWith(encrypted: boolean | undefined) {
  const client = createQueryClient();
  if (encrypted !== undefined)
    client.setQueryData(chatKeys.channel(general), { id: general, encrypted });
  render(
    <QueryClientProvider client={client}>
      <ServerText channelId={encrypted === undefined ? crypto.randomUUID() : general}>
        <p>listed text</p>
      </ServerText>
    </QueryClientProvider>,
  );
}

test('outside an encrypted conversation the server’s text shows', () => {
  renderWith(false);
  expect(screen.getByText('listed text')).toBeInTheDocument();
});

test('in an encrypted conversation the server’s text does not show', () => {
  renderWith(true);
  expect(
    screen.getByText('End-to-end encrypted: it opens in the conversation.'),
  ).toBeInTheDocument();
  expect(screen.queryByText('listed text')).not.toBeInTheDocument();
});

test('while the conversation is not known, nothing shows', async () => {
  renderWith(undefined);
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(screen.queryByText('listed text')).not.toBeInTheDocument();
});
