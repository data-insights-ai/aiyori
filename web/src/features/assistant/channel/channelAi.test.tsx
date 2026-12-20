// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { openNew, openRecord } from '../../../test/dialogs';
import { channelDetailsPage, chatPages, general, renderChat, renderPage } from '../../chat/testing';
import { MyAiHooksPage } from '../aihooks/HooksPage';

// A channel's Agents tab is the one place of its AI settings; the
// settings link there. Signed in as Ada, an admin who owns #general.

test('an owner keeps a channel’s keys on its Agents tab, beside its mode, skills and rules', async () => {
  renderChat(`/channels/${general}/details/agents`, [...chatPages, channelDetailsPage]);
  expect(
    await screen.findByRole('region', { name: 'What assistants do here' }),
  ).toBeInTheDocument();
  expect(await screen.findByRole('heading', { name: 'Skills of #general' })).toBeInTheDocument();
  expect(screen.getByRole('heading', { name: 'Rules of #general' })).toBeInTheDocument();
  const keys = await screen.findByRole('heading', { name: 'AI providers of #general' });
  expect(keys).toBeInTheDocument();
  const form = await openNew('Add AI provider');
  // The channel is the tab's: no channel to pick.
  expect(form.queryByRole('combobox', { name: 'Channel' })).not.toBeInTheDocument();
  await userEvent.type(form.getByLabelText('API key'), 'sk-ant-channel-7777');
  await userEvent.click(form.getByRole('button', { name: 'Add AI provider' }));
  expect(await openRecord('anthropic, key ending in 7777')).toBeTruthy();
});

test('the settings’ AI pages name no channel scope and link to the Agents tab of each channel one owns', async () => {
  renderPage(MyAiHooksPage);
  const tabs = await screen.findByRole('tablist', { name: 'Whose' });
  expect(within(tabs).queryByRole('tab', { name: /Channels/ })).not.toBeInTheDocument();
  expect(await screen.findByRole('link', { name: 'AI settings of #general' })).toHaveAttribute(
    'href',
    `/channels/${general}/details/agents`,
  );
});
