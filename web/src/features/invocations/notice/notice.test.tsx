// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { addChannel, state as chat } from '../../chat/mocks/chatState';
import { renderChat, send } from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import { researchAgent } from '../mocks/agents';
import { mockMentionWithoutMembership } from '../mocks/invocations';

const ada = () => {
  const [first] = mockAccounts();
  if (!first) throw new Error('no mock accounts');
  return first;
};

/** A public channel of Ada's alone, without the agent. */
function room(extra = {}) {
  return addChannel('research', ada().id, [ada().id], extra);
}

test('the mention list offers an outside agent that is no member, marked as one', async () => {
  mockMentionWithoutMembership(true);
  const c = room();
  renderChat(`/channels/${c.id}`);
  await userEvent.type(await screen.findByLabelText('Message #research'), '@Rese');
  const list = await screen.findByRole('listbox', { name: 'People to mention' });
  expect(await within(list).findByRole('option', { name: /Research agent/ })).toHaveTextContent(
    'outside agent, answers here without joining',
  );
});

test('a private channel offers no agent that is no member while the workspace is off', async () => {
  // A private channel offers no outsider else, so the list stays empty.
  const c = room({ kind: 'private' });
  renderChat(`/channels/${c.id}`);
  await userEvent.type(await screen.findByLabelText('Message #research'), '@Rese');
  await waitFor(() => {
    expect(screen.queryByRole('listbox', { name: 'People to mention' })).not.toBeInTheDocument();
  });
  expect(screen.queryByRole('option', { name: /Research agent/ })).not.toBeInTheDocument();
});

test('a private channel offers the outside agent once the workspace allows it', async () => {
  mockMentionWithoutMembership(true);
  const c = room({ kind: 'private' });
  renderChat(`/channels/${c.id}`);
  await userEvent.type(await screen.findByLabelText('Message #research'), '@Rese');
  expect(await screen.findByRole('option', { name: /Research agent/ })).toBeInTheDocument();
});

test('the first message to an outside agent waits until the asker read where it sends', async () => {
  mockMentionWithoutMembership(true);
  const c = room();
  renderChat(`/channels/${c.id}`);
  const composer = await screen.findByLabelText('Message #research');
  await send(composer, `<@${researchAgent.id}> summarize this`);
  const notice = await screen.findByText('Research agent sends what it reads to agent.example.');
  expect(notice).toBeInTheDocument();
  const sent = () => chat.messages.filter((m) => m.channelId === c.id && m.authorId === ada().id);
  expect(sent()).toHaveLength(0);
  await userEvent.click(
    screen.getByRole('button', { name: 'Understood: Research agent sends to another host' }),
  );
  await waitFor(() => {
    expect(
      screen.queryByText('Research agent sends what it reads to agent.example.'),
    ).not.toBeInTheDocument();
  });
  await userEvent.type(composer, '{Enter}');
  await waitFor(() => {
    expect(sent()).toHaveLength(1);
  });
});
