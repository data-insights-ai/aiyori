// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me } from '../../chat/mocks/chatState';
import { mockRealtime } from '../../../mocks/realtime';
import { addProposalSource } from '../../notify/mocks/proposals';

type Proposal = components['schemas']['Proposal'];

// What of the workflows waits for the signed-in person, among their
// proposals: a workflow's questions, answered on their message, and the
// versions whose calls wait for the person to confirm them in the
// browser. Neither is accepted there.
const asks: Proposal[] = [];
const confirms: Proposal[] = [];

const changed = (id: string) => {
  mockRealtime.emit(`user:${me()}`, { type: 'proposals.changed', proposalId: id });
};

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
  changed(a.messageId);
}

/** A workflow's version whose calls wait for the person to confirm them;
 * a workspace workflow's and a person's own have no channel. */
export function addCallConfirm(c: {
  accountId: string;
  workflowId: string;
  name: string;
  version: number;
  channelId?: string;
  scope?: 'channel' | 'workspace' | 'person';
}) {
  const id = `confirm-${c.workflowId}`;
  confirms.push({
    id,
    kind: 'callConfirm',
    proposedBy: c.accountId,
    ...(c.channelId ? { channelId: c.channelId } : {}),
    createdAt: new Date().toISOString(),
    decidable: false,
    details: {
      workflowId: c.workflowId,
      scope: c.scope ?? (c.channelId ? 'channel' : 'workspace'),
      name: c.name,
      version: c.version,
    },
  });
  changed(id);
}

/** Confirming a workflow's calls ends what waited for it. */
export function confirmedCallsMock(workflowId: string) {
  const i = confirms.findIndex((p) => p.details.workflowId === workflowId);
  if (i < 0) return;
  const [gone] = confirms.splice(i, 1);
  if (gone) changed(gone.id);
}

export function resetAsksMock() {
  asks.length = 0;
  confirms.length = 0;
}

for (const [kind, list] of [
  ['ask', asks],
  ['callConfirm', confirms],
] as const) {
  addProposalSource({
    kinds: [kind],
    list: () => list,
    accept: () => ({ status: 409 }),
    reject: () => ({ status: 409 }),
  });
}
