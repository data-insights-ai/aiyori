// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { onlineManager } from '@tanstack/react-query';
import { act, screen, waitFor } from '@testing-library/react';

import { fieldText, general, renderChat, send } from '../testing';

const waitingText = 'Waiting for the connection. Your message is sent once you are back online.';

test('a message sent offline says it waits, and goes out when the connection returns', async () => {
  renderChat(`/channels/${general}`);
  const composer = await screen.findByRole('textbox', { name: 'Message #general' });
  act(() => {
    onlineManager.setOnline(false);
  });
  await send(composer, 'sent from the train');
  expect(await screen.findByText(waitingText)).toBeVisible();
  // The field is free for the next message, which waits behind it.
  expect(fieldText(composer)).toBe('');
  await send(composer, 'and from the tunnel');
  act(() => {
    onlineManager.setOnline(true);
  });
  expect(await screen.findByText('and from the tunnel')).toBeVisible();
  const both = screen.getAllByText(/^(sent from the train|and from the tunnel)$/);
  expect(both.map((m) => m.textContent)).toEqual(['sent from the train', 'and from the tunnel']);
  await waitFor(() => {
    expect(screen.queryByText(waitingText)).not.toBeInTheDocument();
  });
});
