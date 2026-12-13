// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { chatPages, renderChat } from '../chat/testing';
import { GroupsPage } from './GroupsPage';

// The groups mock (src/features/groups/mocks/groups.ts): Ada created @backend and @design;
// Okta manages @sales.
const pages = [...chatPages, { path: '/settings/groups', component: GroupsPage }];

/** Opens a group from its row. */
async function openGroup(handle: string) {
  await userEvent.click(await screen.findByRole('button', { name: new RegExp(`^${handle}`) }));
  return within(await screen.findByRole('dialog', { name: handle }));
}

test('an admin creates, renames and deletes a group; a taken handle is refused', async () => {
  renderChat('/settings/groups', pages);
  expect(await screen.findByRole('heading', { name: '@backend' })).toBeInTheDocument();
  await userEvent.click(screen.getByRole('button', { name: 'New group' }));
  const form = within(await screen.findByRole('dialog', { name: 'New group' }));
  await userEvent.type(form.getByRole('textbox', { name: 'Handle' }), 'Design');
  await userEvent.type(form.getByRole('textbox', { name: 'Name' }), 'Designers');
  await userEvent.click(form.getByRole('button', { name: 'Create group' }));
  expect(await form.findByText('Another group has this handle.')).toBeInTheDocument();
  await userEvent.clear(form.getByRole('textbox', { name: 'Handle' }));
  await userEvent.type(form.getByRole('textbox', { name: 'Handle' }), '@QA');
  await userEvent.click(form.getByRole('button', { name: 'Create group' }));
  expect(await screen.findByRole('heading', { name: '@qa' })).toBeInTheDocument();

  const group = await openGroup('@qa');
  await userEvent.click(group.getByRole('button', { name: 'Rename @qa' }));
  await userEvent.clear(group.getByRole('textbox', { name: 'Name' }));
  await userEvent.type(group.getByRole('textbox', { name: 'Name' }), 'Quality');
  await userEvent.click(group.getByRole('button', { name: 'Save' }));
  expect(await group.findByText('Quality', { selector: 'dd' })).toBeInTheDocument();
  await userEvent.click(group.getByRole('button', { name: 'Delete @qa' }));
  await waitFor(() => {
    expect(screen.queryByRole('heading', { name: '@qa' })).not.toBeInTheDocument();
  });
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

test('the creator takes someone out of a group', async () => {
  renderChat('/settings/groups', pages);
  const group = await openGroup('@design');
  const members = group.getByRole('list', { name: 'Members of @design' });
  await userEvent.click(
    await within(members).findByRole('button', { name: 'Remove Carla Reyes from @design' }),
  );
  await waitFor(() => {
    expect(within(members).queryByText('Carla Reyes')).not.toBeInTheDocument();
  });
});

test('a group the identity provider manages is marked and has nothing to change', async () => {
  renderChat('/settings/groups', pages);
  const group = await openGroup('@sales');
  expect(group.getByText('Managed by Okta')).toBeInTheDocument();
  expect(group.queryByRole('button', { name: 'Rename @sales' })).not.toBeInTheDocument();
  expect(group.queryByRole('button', { name: 'Delete @sales' })).not.toBeInTheDocument();
});
