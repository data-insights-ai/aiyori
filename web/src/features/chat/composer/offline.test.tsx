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
  // The text stays in the field until the message went out.
  expect(fieldText(composer)).toBe('sent from the train');
  act(() => {
    onlineManager.setOnline(true);
  });
  await waitFor(() => {
    expect(fieldText(composer)).toBe('');
  });
  expect(screen.queryByText(waitingText)).not.toBeInTheDocument();
});
