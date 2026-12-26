// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { renderPage } from '../../chat/testing';
import { editOn, member, save, step } from '../testing';

// Where a step acts: this channel, one the trigger gave, or another.

const edit = editOn(renderPage);

test('a place is this channel, one the trigger gave or another; an assistant is chosen by name', async () => {
  const dialog = await edit({
    trigger: member,
    steps: [{ id: 'sum', kind: 'agent', agentId: '', instruction: 'Welcome them.' }],
  });
  const card = step(dialog, 1);
  const place = within(card).getByRole('combobox', { name: 'Channel' });
  expect(within(place).getByRole('option', { name: 'This channel' })).toBeInTheDocument();
  await userEvent.selectOptions(place, 'Trigger: channel');
  await userEvent.selectOptions(
    within(card).getByRole('combobox', { name: 'Agent' }),
    await within(card).findByRole('option', { name: 'Release Helper' }),
  );
  const def = await save(dialog);
  expect(def?.steps[0]).toMatchObject({ place: '{{trigger.place}}' });
  expect(def?.steps[0]?.agentId).toMatch(/^[0-9a-f-]{36}$/);
  await userEvent.selectOptions(place, 'Another channel');
  expect(within(card).getByRole('combobox', { name: 'Channel: channel' })).toBeInTheDocument();
});

test('another channel is needed once chosen, stays while it is changed, and is its step’s alone', async () => {
  const dialog = await edit({
    trigger: member,
    steps: [
      { id: 'here', kind: 'post', text: 'Here.' },
      { id: 'there', kind: 'post', text: 'There.' },
    ],
  });
  const channelOf = () =>
    within(step(dialog, 1)).findByRole('combobox', { name: 'Channel: channel' });
  await userEvent.selectOptions(
    within(step(dialog, 1)).getByRole('combobox', { name: 'Channel' }),
    'Another channel',
  );
  // Left empty it does not post here instead: the server refuses it.
  expect(await channelOf()).toHaveAccessibleDescription('Needed.');
  await userEvent.type(await channelOf(), '#engineering');
  await userEvent.click(await screen.findByRole('option', { name: '#engineering' }));
  expect(await channelOf()).not.toHaveAccessibleDescription('Needed.');

  // The next step posts here, whatever this one's form holds.
  const next = step(dialog, 2);
  expect(within(next).getByRole('combobox', { name: 'Channel' })).toHaveDisplayValue(
    'This channel',
  );
  expect(
    within(next).queryByRole('combobox', { name: 'Channel: channel' }),
  ).not.toBeInTheDocument();

  const def = await save(dialog);
  expect(def?.steps[0]?.place).toMatch(/^[0-9a-f-]{36}$/);
  expect(def?.steps[1]).not.toHaveProperty('place');

  // Opened again, its name can be typed over.
  expect(within(step(dialog, 1)).getByRole('combobox', { name: 'Channel: channel' })).toHaveValue(
    '#engineering',
  );
  await userEvent.type(await channelOf(), '{Backspace}');
  expect(await channelOf()).toHaveValue('#engineerin');
});
