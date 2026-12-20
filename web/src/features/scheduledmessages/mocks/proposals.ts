// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';
import { addMessage, me, state as chat } from '../../chat/mocks/chatState';
import { addProposalSource } from '../../notify/mocks/proposals';
import { emit, id, notFound, state } from './laterState';

type MessageProposal = components['schemas']['MessageProposal'];

/** A proposal of the person's service account accountId, waiting for
 * them, as a test or the demo adds it; the person's tabs hear it. */
export function addProposal(
  p: Omit<MessageProposal, 'id' | 'ownerId' | 'createdAt'> & { id?: string },
) {
  const proposal: MessageProposal = {
    id: p.id ?? id(),
    ownerId: me(),
    createdAt: new Date().toISOString(),
    ...p,
  };
  state.proposals.push(proposal);
  emit('proposals.changed', { proposalId: proposal.id, channelId: proposal.channelId });
  return proposal;
}

const mine = (id: string) => state.proposals.find((p) => p.id === id && p.ownerId === me());

function drop(p: MessageProposal) {
  state.proposals = state.proposals.filter((x) => x !== p);
  emit('proposals.changed', { proposalId: p.id, channelId: p.channelId });
}

/** Posts p as its account, with the owner's edit, as the api sends it. */
function send(p: MessageProposal, markdown: string | undefined) {
  // As the api: the account must still be a member who may post there.
  if (chat.members.get(p.channelId)?.has(p.accountId) !== true) return { status: 409 };
  drop(p);
  const posted = addMessage(p.channelId, p.accountId, (markdown ?? p.markdown).trimEnd(), {
    ...(p.threadRootId ? { threadRootId: p.threadRootId } : {}),
  });
  mockRealtime.emit(`channel:${p.channelId}`, {
    type: 'message.posted',
    channelId: p.channelId,
    messageId: posted.id,
    ...(p.threadRootId ? { threadRootId: p.threadRootId } : {}),
  });
  return { details: posted as unknown as Record<string, unknown> };
}

// What waits for the person among their proposals (kind message).
addProposalSource({
  kinds: ['message'],
  list: () =>
    state.proposals
      .filter((p) => p.ownerId === me())
      .map((p) => ({
        id: p.id,
        kind: 'message',
        proposedBy: p.accountId,
        channelId: p.channelId,
        ...(p.threadRootId ? { threadRootId: p.threadRootId } : {}),
        createdAt: p.createdAt,
        decidable: true,
        details: p,
      })),
  accept: (w, edits) => {
    const p = mine(w.id);
    if (!p) return { status: 404 };
    return send(p, typeof edits?.markdown === 'string' ? edits.markdown : undefined);
  },
  reject: (w) => {
    const p = mine(w.id);
    if (!p) return { status: 404 };
    drop(p);
    return undefined;
  },
});

// The signed-in person is never a service account here: proposing
// answers 403 as for a person; they read and discard their own.
export const proposalHandlers = [
  http.post('/message-proposals', ({ response }) =>
    response('default').json(problem(403), { status: 403 }),
  ),
  http.get('/message-proposals/{messageProposalId}', ({ params, response }) => {
    const p = mine(params.messageProposalId);
    return p ? response(200).json(p) : response('default').json(problem(404), notFound);
  }),
  http.delete('/message-proposals/{messageProposalId}', ({ params, response }) => {
    const p = mine(params.messageProposalId);
    if (!p) return response('default').json(problem(404), notFound);
    drop(p);
    return response(204).empty();
  }),
];
