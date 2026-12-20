// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me } from '../../chat/mocks/chatState';
import { mockRealtime } from '../../../mocks/realtime';
import { addProposalSource } from '../../notify/mocks/proposals';

type Proposal = components['schemas']['Proposal'];

// A workflow's questions that wait for the signed-in person, among their
// proposals: answered on their message, never accepted.
const asks: Proposal[] = [];

/** A workflow's account asks the person in a channel, as a test adds it. */
export function addAsk(a: { accountId: string; channelId: string; messageId: string }) {
  asks.push({
    id: a.messageId,
    kind: 'ask',
    proposedBy: a.accountId,
    channelId: a.channelId,
    messageId: a.messageId,
    createdAt: new Date().toISOString(),
    decidable: false,
    details: {},
  });
  mockRealtime.emit(`user:${me()}`, { type: 'proposals.changed', proposalId: a.messageId });
}

export function resetAsksMock() {
  asks.length = 0;
}

addProposalSource({
  kinds: ['ask'],
  list: () => asks,
  accept: () => ({ status: 409 }),
  reject: () => ({ status: 409 }),
});
