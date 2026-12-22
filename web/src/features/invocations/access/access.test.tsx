// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { QueryClientProvider } from '@tanstack/react-query';
import { renderHook, screen, waitFor, within } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { createQueryClient } from '../../../app/queryClient';
import { addChannel, addDirect, state } from '../../chat/mocks/chatState';
import { channelDetailsPage, chatPages, engineering, renderChat } from '../../chat/testing';
import { mockAccounts, resetIdentityMock } from '../../identity/mocks/identity';
import type { Person } from '../../people/directory';
import { researchAgent } from '../mocks/agents';
import { mockMentionWithoutMembership } from '../mocks/invocations';
import { turnOverAndBack } from '../testing';
import { mentionAgents } from './mentionable';

const people = () => {
  const [ada, bob] = mockAccounts();
  if (!ada || !bob) throw new Error('no mock accounts');
  return { ada, bob };
};

const details = (channelId: string) =>
  renderChat(`/channels/${channelId}/details/agents`, [...chatPages, channelDetailsPage]);

/** Picks an agent in the tab's picker by the start of its name. */
async function pick(label: string, name: string) {
  await userEvent.type(await screen.findByRole('combobox', { name: label }), name.slice(0, 4));
  await userEvent.click(await screen.findByRole('option', { name: new RegExp(name) }));
}

test('the Agents tab shows in a direct conversation, never in an encrypted one', async () => {
  const { ada, bob } = people();
  const direct = addDirect([ada.id, bob.id]);
  details(direct.id);
  expect(await screen.findByRole('link', { name: 'Agents', current: 'page' })).toBeInTheDocument();
  expect(await screen.findByRole('heading', { name: 'Who said yes' })).toBeInTheDocument();
  // The AI tab is gone; the assistants' settings show only where
  // integrations may act.
  const nav = screen.getByRole('navigation', { name: 'Channel details' });
  expect(within(nav).queryByRole('link', { name: 'AI' })).not.toBeInTheDocument();
});

test('the Agents tab names the agents that are members, each by where it runs', async () => {
  const { ada } = people();
  const team = addChannel('agents-team', ada.id, [ada.id, researchAgent.id], { kind: 'private' });
  details(team.id);
  const members = await screen.findByRole('list', { name: 'Agents that are members' });
  expect(await within(members).findByText('Research agent')).toBeInTheDocument();
  expect(within(members).getByText('Outside')).toBeInTheDocument();
  expect(within(members).queryByText('Ada Admin')).not.toBeInTheDocument();
});

test('the AI tab’s old address opens the Agents tab, with the assistants’ settings where integrations may act', async () => {
  renderChat(`/channels/${engineering}/details/ai`, [...chatPages, channelDetailsPage]);
  expect(await screen.findByRole('link', { name: 'Agents', current: 'page' })).toBeInTheDocument();
  const nav = screen.getByRole('navigation', { name: 'Channel details' });
  expect(within(nav).queryByRole('link', { name: 'AI' })).not.toBeInTheDocument();
  const tab = screen.getByRole('region', { name: 'Agents' });
  expect(
    await within(tab).findByRole('heading', { name: 'Rules of #engineering' }),
  ).toBeInTheDocument();
});

test("a public channel's Agents tab says the grant limits the call, not the agent's own key", async () => {
  const { ada } = people();
  const open = addChannel('town-square', ada.id, [ada.id], { kind: 'public' });
  details(open.id);
  const note =
    'In a public channel the grant limits what a call reads. The agent’s own key may read the channel as before, as every account but a guest.';
  expect(await screen.findByText(note)).toBeInTheDocument();
  const { bob } = people();
  details(addDirect([ada.id, bob.id]).id);
  await screen.findAllByRole('heading', { name: 'Who said yes' });
  expect(screen.getAllByText(note)).toHaveLength(1);
});

test('an encrypted conversation has no Agents tab', async () => {
  const { ada } = people();
  const sealed = addChannel('vault', ada.id, [ada.id], { kind: 'private', encrypted: true });
  renderChat(`/channels/${sealed.id}/details`, [...chatPages, channelDetailsPage]);
  const nav = await screen.findByRole('navigation', { name: 'Channel details' });
  expect(within(nav).queryByRole('link', { name: 'Agents' })).not.toBeInTheDocument();
});

test('the conversation switch is off and fixed while the workspace is off', async () => {
  details(engineering);
  const toggle = await screen.findByRole('switch', {
    name: /Agents that are no member may be asked here/,
  });
  expect(toggle).toHaveAttribute('aria-checked', 'false');
  expect(toggle).toBeDisabled();
  expect(
    screen.getByText('Off for the whole workspace. An admin can turn it on.'),
  ).toBeInTheDocument();
});

test('an owner turns the conversation off and on again', async () => {
  mockMentionWithoutMembership(true);
  details(engineering);
  const toggle = await screen.findByRole('switch', {
    name: /Agents that are no member may be asked here/,
  });
  await waitFor(() => {
    expect(toggle).toBeEnabled();
  });
  expect(toggle).toHaveAttribute('aria-checked', 'true');
  await turnOverAndBack(toggle, true);
});

test("a channel's owner sets what an agent reads, which the banner names, and resets it", async () => {
  mockMentionWithoutMembership(true);
  details(engineering);
  await pick('Agent', researchAgent.displayName);
  await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Reads' }), 'The thread');
  await userEvent.click(screen.getByRole('button', { name: 'Set' }));
  const list = await screen.findByRole('list', { name: 'What agents read here' });
  expect(await within(list).findByText('The thread')).toBeInTheDocument();
  await userEvent.click(
    within(list).getByRole('button', { name: 'Reset what Research agent reads' }),
  );
  await waitFor(() => {
    expect(screen.queryByRole('list', { name: 'What agents read here' })).not.toBeInTheDocument();
  });
});

test('the banner names the agents that read more than the asking message', async () => {
  mockMentionWithoutMembership(true);
  const { ada } = people();
  const room = addChannel('research', ada.id, [ada.id]);
  details(room.id);
  await pick('Agent', researchAgent.displayName);
  await userEvent.selectOptions(
    screen.getByRole('combobox', { name: 'Reads' }),
    'The whole conversation',
  );
  await userEvent.click(screen.getByRole('button', { name: 'Set' }));
  await screen.findByRole('list', { name: 'What agents read here' });
  renderChat(`/channels/${room.id}`);
  expect(
    await screen.findByText('Research agent reads more here than the message that asks it.'),
  ).toBeInTheDocument();
  // The change left a line in the channel.
  expect(
    await screen.findByText(
      'Ada Admin let Research agent read the whole conversation when it is asked here.',
    ),
  ).toBeInTheDocument();
});

test('in a direct conversation each person says yes, sees who has not, and withdraws', async () => {
  mockMentionWithoutMembership(true);
  const { ada, bob } = people();
  const direct = addDirect([ada.id, bob.id]);
  details(direct.id);
  await pick('Say yes to an outside agent', researchAgent.displayName);
  await userEvent.click(screen.getByRole('button', { name: 'Say yes' }));
  const list = await screen.findByRole('list', { name: 'Who said yes' });
  expect(await within(list).findByText(/Yes: Ada Admin · Not yet: Bob/)).toBeInTheDocument();
  await userEvent.click(
    within(list).getByRole('button', { name: 'Withdraw your yes to Research agent' }),
  );
  await waitFor(() => {
    expect(screen.queryByRole('list', { name: 'Who said yes' })).not.toBeInTheDocument();
  });
});

test("the mention list offers a person's outside agent only to whom its owner lets ask it", async () => {
  mockMentionWithoutMembership(true);
  resetIdentityMock(true);
  const { ada, bob } = people();
  const client = createQueryClient();
  const room = state.channels.find((c) => c.id === engineering);
  const offers = renderHook(() => mentionAgents(room), {
    wrapper: (props) => <QueryClientProvider client={client} {...props} />,
  });
  const agent = (ownerId: string, askers?: 'owner' | 'members'): Person => ({
    id: crypto.randomUUID(),
    kind: 'agent',
    displayName: 'Outside',
    addable: false,
    directable: true,
    runtime: 'external',
    askable: true,
    ownerId,
    ...(askers ? { askers } : {}),
  });
  const both = new Set([ada.id, bob.id]);
  // Ada is signed in.
  await waitFor(() => {
    expect(offers.result.current(agent(ada.id, 'owner'), both)).toBe(true);
  });
  const offered = offers.result.current;
  expect(offered(agent(bob.id, 'owner'), both)).toBe(false);
  expect(offered(agent(bob.id), both)).toBe(false);
  expect(offered(agent(bob.id, 'members'), both)).toBe(true);
  // Its owner no member: offered to no one, whatever the owner chose.
  expect(offered(agent(bob.id, 'members'), new Set([ada.id]))).toBe(false);
  const organizations: Person = { ...agent(ada.id), askers: 'everyone' };
  delete organizations.ownerId;
  expect(offered(organizations, new Set([ada.id]))).toBe(true);
});
