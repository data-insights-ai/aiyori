// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { screen } from '@testing-library/react';
import { userEvent } from '@testing-library/user-event';

import { api } from '../../../api/client';
import { addChannel, state } from '../../chat/mocks/chatState';
import { renderPage } from '../../chat/testing';
import { mockAccounts } from '../../identity/mocks/identity';
import type { Person } from '../../people/directory';
import { researchAgent } from '../mocks/agents';
import { mockMentionWithoutMembership } from '../mocks/invocations';
import type { ChannelAgentAccess } from '../queries';
import { AgentThere } from './AgentThere';
import { admitsOutside } from './conversation';

const ada = () => mockAccounts()[0]?.id ?? '';

/** Shows what keeps the research agent from answering in a new channel. */
function show(name: string, members: string[]) {
  const channel = addChannel(name, ada(), members, { kind: 'private' });
  renderPage(() => <AgentThere agentId={researchAgent.id} channelId={channel.id} asker={ada()} />);
  return channel;
}

test('an agent that is no member and may not be asked is added from its warning', async () => {
  const { id } = show('launch', [ada()]);
  expect(await screen.findByText(/^Research agent is not in #launch and cannot/)).toBeVisible();
  await userEvent.click(screen.getByRole('button', { name: 'Add Research agent to #launch' }));
  expect(await screen.findByText('Research agent is now in #launch.')).toBeVisible();
  expect(screen.getByRole('status')).toHaveFocus();
  expect(state.members.get(id)?.has(researchAgent.id)).toBe(true);
});

test('an outside agent that gets only the question may be let read the thread, and keeps its documents', async () => {
  mockMentionWithoutMembership(true);
  const { id } = show('plans', [ada()]);
  await api.PUT('/channels/{channelId}/agent-policies/{agentId}', {
    params: { path: { channelId: id, agentId: researchAgent.id } },
    body: { grant: 'message', documents: true },
  });
  await userEvent.click(
    await screen.findByRole('button', { name: 'Let Research agent read the thread' }),
  );
  expect(
    await screen.findByText('Research agent now reads the thread it is asked in.'),
  ).toBeVisible();
  const { data } = await api.GET('/channels/{channelId}/agent-access', {
    params: { path: { channelId: id } },
  });
  expect(data?.policies).toMatchObject([
    { agentId: researchAgent.id, grant: 'thread', documents: true },
  ]);
});

const open: ChannelAgentAccess = {
  mentionWithoutMembership: true,
  switchedOff: false,
  policies: [],
  consents: [],
};
const agent = (over: Partial<Person>): Person => ({
  ...researchAgent,
  addable: true,
  directable: true,
  askable: true,
  ...over,
});

test.each([
  ['the organization’s agent', agent({}), 'ada', true],
  ['one that cannot be asked at all', agent({ askable: false }), 'ada', false],
  ['a person’s, for them', agent({ ownerId: 'ada', askers: 'owner' }), 'ada', true],
  ['a person’s, for someone else', agent({ ownerId: 'ada', askers: 'owner' }), 'bob', false],
  ['a person’s, for a workspace workflow', agent({ ownerId: 'ada' }), undefined, false],
  ['a person’s that members may ask', agent({ ownerId: 'ada', askers: 'members' }), 'bob', true],
  ['one whose person is no member', agent({ ownerId: 'eve', askers: 'members' }), 'ada', false],
])('%s is asked without membership as the server admits it', (_, asked, asker, admitted) => {
  expect(admitsOutside(open, asked, new Set(['ada', 'bob']), asker)).toBe(admitted);
});
