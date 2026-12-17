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
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { server } from '../../../mocks/server';
import { recordRequests } from '../../../test/requests';
import { mockLabelOn } from '../mocks/labels';
import { ChannelLabels } from './ChannelLabels';
import { LabelsPanel } from './LabelsPanel';

const owned = { id: general, kind: 'public', archived: false, encrypted: false };

test('only the label being taken off waits', async () => {
  mockLabelOn(general, 'customer');
  mockLabelOn(general, 'project');
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  server.use(
    http.delete('/channels/{channelId}/labels/{labelId}', async ({ response }) => {
      await held;
      return response(204).empty();
    }),
  );
  renderPage(() => <ChannelLabels channel={owned} manage />);
  const customer = await screen.findByRole('button', { name: 'Take customer off this channel' });
  await userEvent.click(customer);
  expect(customer).toHaveAttribute('aria-busy', 'true');
  expect(screen.getByRole('button', { name: 'Take project off this channel' })).not.toHaveAttribute(
    'aria-busy',
  );
  release();
});

test('an end-to-end encrypted channel says no workflow runs there', async () => {
  renderPage(() => <ChannelLabels channel={{ ...owned, encrypted: true }} manage />);
  expect(
    await screen.findByText(/Workflows never run in an end-to-end encrypted channel/),
  ).toBeInTheDocument();
  expect(
    screen.queryByText(/name one of these labels run in this channel/),
  ).not.toBeInTheDocument();
});

test('a direct conversation asks for no labels', async () => {
  let asked = 0;
  server.use(
    http.get('/channels/{channelId}/labels', ({ response }) => {
      asked += 1;
      return response(200).json({ items: [] });
    }),
  );
  renderPage(() => (
    <>
      <ChannelLabels channel={{ ...owned, id: engineering, kind: 'direct' }} manage />
      <ChannelLabels channel={owned} manage />
    </>
  ));
  expect(await screen.findByText('No labels')).toBeInTheDocument();
  expect(asked).toBe(1);
});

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

test('a label that could not be deleted stays, and its dialog says why', async () => {
  server.use(
    http.delete('/labels/{labelId}', ({ response }) =>
      response('default').json(problem(403), { status: 403 }),
    ),
  );
  renderPage(LabelsPanel);
  await userEvent.click(await screen.findByRole('button', { name: 'customer' }));
  const dialog = await screen.findByRole('dialog', { name: 'customer' });
  await userEvent.click(within(dialog).getByRole('button', { name: 'Delete customer' }));
  const confirm = await screen.findByRole('dialog', { name: 'Delete customer' });
  await userEvent.click(within(confirm).getByRole('button', { name: 'Delete label' }));
  expect(await within(dialog).findByText('You are not allowed to do this.')).toBeInTheDocument();
  expect(screen.queryByRole('dialog', { name: 'Delete customer' })).not.toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'customer' })).toBeInTheDocument();
});

/** Opens the label "project" in the admins' list and types `typed` after
 * its name; returns its dialog. */
async function typeAfterProject(typed: string) {
  renderPage(LabelsPanel);
  await userEvent.click(await screen.findByRole('button', { name: 'project' }));
  const dialog = await screen.findByRole('dialog', { name: 'project' });
  await userEvent.type(within(dialog).getByRole('textbox', { name: /Name/ }), typed);
  return dialog;
}

// The question is a form of its own: it must neither sit in the label's
// form (invalid HTML, which React logs) nor submit it (a rename).
test('confirming a deletion asks outside the label’s form and renames nothing', async () => {
  const errors = vi.spyOn(console, 'error');
  const renames = recordRequests(['PATCH', 'PUT']);
  try {
    const dialog = await typeAfterProject('s');
    await userEvent.click(within(dialog).getByRole('button', { name: 'Delete project' }));
    const confirm = await screen.findByRole('dialog', { name: 'Delete project' });
    expect(dialog).not.toContainElement(confirm);
    expect(errors).not.toHaveBeenCalled();
    await userEvent.click(within(confirm).getByRole('button', { name: 'Delete label' }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'project' })).not.toBeInTheDocument();
    });
    expect(screen.queryByRole('button', { name: 'projects' })).not.toBeInTheDocument();
    expect(renames.asked).toEqual([]);
  } finally {
    renames.stop();
    errors.mockRestore();
  }
});

test('Enter in the name field saves the rename and deletes nothing', async () => {
  const deletes = recordRequests(['DELETE']);
  try {
    await typeAfterProject('s{Enter}');
    expect(await screen.findByRole('button', { name: 'projects' })).toBeInTheDocument();
    expect(screen.queryByRole('dialog', { name: 'Delete project' })).not.toBeInTheDocument();
    expect(deletes.asked).toEqual([]);
  } finally {
    deletes.stop();
  }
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
