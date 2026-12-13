// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../../app/queryClient';
import { state } from '../../mocks/chatState';
import { resetIdentityMock } from '../../../identity/mocks/identity';
import { general, renderChat } from '../../testing';
import { Markdown } from '../../markdown/Markdown';

// The groups mock (src/features/groups/mocks/groups.ts): Ada created @backend (Bob, Devika
// and herself) and @design (Carla and herself).
const backend = '0193a5d0-0000-7000-8000-0000000c0001';
const design = '0193a5d0-0000-7000-8000-0000000c0002';

test('typing @ offers the groups, and the one taken is sent as a group token', async () => {
  renderChat(`/channels/${general}`);
  const composer = await screen.findByLabelText('Message #general');
  await userEvent.type(composer, 'Deploy? @back');
  const list = await screen.findByRole('listbox', { name: 'People to mention' });
  expect(await within(list).findByRole('option', { name: /backend/ })).toHaveTextContent(
    'backendBackend, 3 people',
  );
  await userEvent.keyboard('{Enter}');
  expect(composer).toHaveTextContent('Deploy? @backend');
  await userEvent.type(composer, '{Enter}');
  await waitFor(() => {
    expect(state.messages.at(-1)?.markdown).toBe(`Deploy? <@group:${backend}>`);
  });
  const feed = await screen.findByRole('feed', { name: 'Messages' });
  // Ada is in @backend, so it addresses her too.
  expect(await within(feed).findByText('@backend')).toHaveClass('mention', 'is-me');
});

test('a group mention shows the handle; an unknown group keeps the token', async () => {
  resetIdentityMock(true);
  const gone = '0193a5d0-0000-7000-8000-0000000c00ff';
  const { container } = render(
    <QueryClientProvider client={createQueryClient()}>
      <Markdown id="m1" text={`<@group:${design}> and <@group:${gone}>`} />
    </QueryClientProvider>,
  );
  expect(await screen.findByText('@design')).toHaveAttribute('title', 'Design');
  expect(container.querySelector(`[data-mention="group:${gone}"]`)).toHaveTextContent(
    `<@group:${gone}>`,
  );
});

test('adding a group to a channel adds its members who are not in it', async () => {
  const channel = state.channels.find((c) => c.name === 'design');
  if (!channel) throw new Error('no #design');
  renderChat(`/channels/${channel.id}`);
  await userEvent.click(await screen.findByRole('button', { name: '2 members' }));
  await userEvent.click(
    within(await screen.findByRole('dialog', { name: 'Members of #design' })).getByRole('button', {
      name: 'Add people',
    }),
  );
  const dialog = await screen.findByRole('dialog', { name: 'Add people' });
  await userEvent.type(
    within(dialog).getByRole('combobox', { name: 'People or groups to add' }),
    'backend',
  );
  await userEvent.click(await within(dialog).findByRole('option', { name: /^@backend – Backend/ }));
  await userEvent.click(within(dialog).getByRole('button', { name: 'Add' }));
  expect(await within(dialog).findByRole('status')).toHaveTextContent('Added 2 people.');
  expect(state.members.get(channel.id)?.size).toBe(4);
});
