// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { mockMeAs } from '../../identity/mocks/identity';
import {
  channelDetailsPage,
  chatPages,
  engineering,
  general,
  renderChat,
  renderPage,
} from '../testing';
import { LabelsPanel } from './LabelsPanel';

// Channel labels (ADR 0037) on the mocks, signed in as Ada, an admin who
// owns #general; the workspace has the labels customer and project.

test('admins create, rename and delete the labels', async () => {
  renderPage(LabelsPanel);
  expect(await screen.findByRole('button', { name: 'customer' })).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'New label' }));
  let dialog = await screen.findByRole('dialog', { name: 'New label' });
  await userEvent.type(within(dialog).getByRole('textbox', { name: /Name/ }), 'Customer');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Create' }));
  expect(
    await within(dialog).findByText('Another label already has this name.'),
  ).toBeInTheDocument();
  await userEvent.clear(within(dialog).getByRole('textbox', { name: /Name/ }));
  await userEvent.type(within(dialog).getByRole('textbox', { name: /Name/ }), 'partner');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Create' }));
  expect(await screen.findByRole('button', { name: 'partner' })).toBeInTheDocument();

  await userEvent.click(screen.getByRole('button', { name: 'project' }));
  dialog = await screen.findByRole('dialog', { name: 'project' });
  const name = within(dialog).getByRole('textbox', { name: /Name/ });
  await userEvent.clear(name);
  await userEvent.type(name, 'engagement');
  await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }));
  expect(await screen.findByRole('button', { name: 'engagement' })).toBeInTheDocument();

  await userEvent.click(screen.getByRole('button', { name: 'partner' }));
  dialog = await screen.findByRole('dialog', { name: 'partner' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Delete partner' }));
  const confirm = await screen.findByRole('dialog', { name: 'Delete partner' });
  await userEvent.click(within(confirm).getByRole('button', { name: 'Delete label' }));
  await waitFor(() => {
    expect(screen.queryByRole('button', { name: 'partner' })).not.toBeInTheDocument();
  });
});

test('a channel owner puts a label on the channel and takes it off', async () => {
  renderChat(`/channels/${general}/details`, [...chatPages, channelDetailsPage]);
  const labels = within(await screen.findByRole('region', { name: 'Labels' }));
  expect(await labels.findByText('No labels')).toBeInTheDocument();
  await userEvent.click(labels.getByRole('button', { name: 'Add label' }));
  const dialog = await screen.findByRole('dialog', { name: 'Add label' });
  await userEvent.selectOptions(
    within(dialog).getByRole('combobox', { name: 'Label' }),
    await within(dialog).findByRole('option', { name: 'project' }),
  );
  await userEvent.click(within(dialog).getByRole('button', { name: 'Add' }));
  await waitFor(() => {
    expect(dialog).not.toBeInTheDocument();
  });
  expect(await labels.findByText('project')).toBeInTheDocument();
  await userEvent.click(labels.getByRole('button', { name: 'Take project off this channel' }));
  expect(await labels.findByText('No labels')).toBeInTheDocument();
});

test('a member who owns no channel reads its labels and changes none', async () => {
  renderChat(`/channels/${engineering}/details`, [...chatPages, channelDetailsPage]);
  mockMeAs('member');
  const labels = within(await screen.findByRole('region', { name: 'Labels' }));
  expect(await labels.findByText('No labels')).toBeInTheDocument();
  expect(labels.queryByRole('button', { name: 'Add label' })).not.toBeInTheDocument();
});
