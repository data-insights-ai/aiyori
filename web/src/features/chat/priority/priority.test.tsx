// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { state } from '../mocks/chatState';
import { engineering, general, openAdd, renderChat } from '../testing';

// Message priority and acknowledgements (WEB-6) on the mocks, signed in as
// Ada. Bob's release message in #engineering is urgent and asks to be
// acknowledged; Carla did, Ada has not.

async function messages() {
  return screen.findByRole('feed', { name: 'Messages' });
}

test('an urgent message is labelled and Ada acknowledges it, then takes it back', async () => {
  renderChat(`/channels/${engineering}`);
  const list = await messages();
  const item = (await within(list).findByText(/is cut\. Before we tag it/)).closest('article');
  if (!item) throw new Error('no message');
  const message = within(item);
  expect(message.getByText('Urgent')).toBeInTheDocument();
  expect(message.getByText(/^1 acknowledgement/)).toBeInTheDocument();
  const toggle = message.getByRole('button', { name: 'Acknowledge' });
  expect(toggle).toHaveAttribute('aria-pressed', 'false');
  await userEvent.click(toggle);
  expect(await message.findByText(/^2 acknowledgements/)).toBeInTheDocument();
  const pressed = message.getByRole('button', { name: 'Acknowledge' });
  expect(pressed).toHaveAttribute('aria-pressed', 'true');
  await userEvent.click(pressed);
  expect(await message.findByText(/^1 acknowledgement/)).toBeInTheDocument();
});

test('the composer posts an important message that asks for acknowledgements', async () => {
  renderChat(`/channels/${general}`);
  const field = await screen.findByLabelText('Message #general');
  await userEvent.click((await openAdd()).getByRole('button', { name: 'Priority…' }));
  await userEvent.click(
    await screen.findByRole('menuitemradio', { name: 'Important', hidden: true }),
  );
  await userEvent.click((await openAdd()).getByRole('button', { name: 'Priority…' }));
  await userEvent.click(
    await screen.findByRole('menuitemcheckbox', { name: 'Request acknowledgement' }),
  );
  expect(screen.getByText('Important · Request acknowledgement')).toBeInTheDocument();
  // The menu stays open to show the setting take; Escape closes it, then the "+".
  await userEvent.keyboard('{Escape}{Escape}');
  expect(screen.queryByRole('dialog', { name: 'Add' })).not.toBeInTheDocument();
  await userEvent.type(field, 'Fire drill at noon{Enter}');
  await waitFor(() => {
    const posted = state.messages.find((m) => m.markdown === 'Fire drill at noon');
    expect(posted?.priority).toEqual({ level: 'important', requestAck: true });
  });
  expect(screen.queryByText('Important · Request acknowledgement')).toBeNull();
});
