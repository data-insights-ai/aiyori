// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { resetGifMock } from '../../gifs/mocks/gifs';
import { state } from '../mocks/chatState';
import { fieldText, general, renderChat } from '../testing';

// The smiley's picker, Emoji | GIF, on the mocks, signed in as Ada.

afterEach(() => {
  resetGifMock();
});

const composer = () => screen.findByRole('textbox', { name: 'Message #general' });

async function openPicker(name = 'Emoji and GIF') {
  await userEvent.click(await screen.findByRole('button', { name }));
  return within(await screen.findByRole('dialog', { name }));
}

test('the picker has the tabs Emoji and GIF, and an emoji goes into the text', async () => {
  resetGifMock({ enabled: true, keySet: true });
  renderChat(`/channels/${general}`);
  const field = await composer();
  await userEvent.type(field, 'ship it ');
  const picker = await openPicker();
  const tabs = picker.getByRole('tablist', { name: 'Emoji and GIF' });
  expect(within(tabs).getByRole('tab', { name: 'Emoji' })).toHaveAttribute('aria-selected', 'true');
  expect(within(tabs).getByRole('tab', { name: 'GIF' })).toBeInTheDocument();
  const search = picker.getByRole('searchbox', { name: 'Search emoji' });
  await waitFor(() => {
    expect(search).toHaveFocus();
  });
  await userEvent.type(search, 'rocket{Enter}');
  await waitFor(() => {
    expect(screen.queryByRole('dialog', { name: 'Emoji and GIF' })).not.toBeInTheDocument();
  });
  await waitFor(() => {
    expect(field).toHaveFocus();
  });
  expect(fieldText(field)).toBe('ship it 🚀');
});

test('a GIF goes into the draft, Send sends it, and the picker opens on the tab used last', async () => {
  resetGifMock({ enabled: true, keySet: true });
  renderChat(`/channels/${general}`);
  const field = await composer();
  let picker = await openPicker();
  await userEvent.click(picker.getByRole('tab', { name: 'GIF' }));
  await userEvent.type(picker.getByRole('searchbox', { name: 'Search GIFs' }), 'cat');
  const before = state.messages.length;
  await userEvent.click(await picker.findByRole('button', { name: 'Add the GIF “Dancing cat”' }));
  expect(screen.queryByRole('dialog', { name: 'Emoji and GIF' })).not.toBeInTheDocument();
  expect(await screen.findByRole('figure', { name: 'GIF for this message' })).toBeInTheDocument();
  expect(state.messages).toHaveLength(before);
  await userEvent.click(field);
  await userEvent.keyboard('{Enter}');
  await waitFor(() => {
    expect(state.messages.at(-1)?.markdown).toBe('![Dancing cat](/api/v1/gifs/cat1/image#200x200)');
  });
  // The composer clears once the post is answered and the messages read
  // back, which is after the server stored it.
  await waitFor(() => {
    expect(screen.queryByRole('figure', { name: 'GIF for this message' })).not.toBeInTheDocument();
  });
  picker = await openPicker();
  expect(picker.getByRole('tab', { name: 'GIF' })).toHaveAttribute('aria-selected', 'true');
  await waitFor(() => {
    expect(picker.getByRole('searchbox', { name: 'Search GIFs' })).toHaveFocus();
  });
});

test('while GIF search is off the smiley opens the emoji alone', async () => {
  renderChat(`/channels/${general}`);
  await composer();
  const picker = await openPicker('Insert an emoji');
  expect(picker.queryByRole('tablist')).not.toBeInTheDocument();
  expect(picker.getByRole('searchbox', { name: 'Search emoji' })).toBeInTheDocument();
});
