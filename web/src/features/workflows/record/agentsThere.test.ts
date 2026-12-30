// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { stored } from '../testing';
import { askedAgents } from './AgentsThere';

test('the agents a workflow asks are found at any depth, once per channel', () => {
  const w = stored({
    trigger: { kind: 'member' },
    steps: [
      { id: 'a', kind: 'agent', agentId: 'one', instruction: 'x' },
      { id: 'b', kind: 'agent', agentId: 'one', place: 'elsewhere', instruction: 'x' },
      { id: 'c', kind: 'agent', agentId: 'one', place: '{{trigger.place}}', instruction: 'x' },
      {
        id: 'd',
        kind: 'condition',
        then: [
          { id: 'e', kind: 'agent', agentId: 'one', instruction: 'x' },
          { id: 'f', kind: 'agent', agentId: 'two', instruction: 'x' },
        ],
      },
    ],
  });
  expect(askedAgents(w)).toEqual([
    { agentId: 'one', channelId: w.channelId },
    { agentId: 'one', channelId: 'elsewhere' },
    { agentId: 'two', channelId: w.channelId },
  ]);
});
