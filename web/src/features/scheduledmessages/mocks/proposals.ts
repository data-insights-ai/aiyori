// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { keysetPage } from '../../../mocks/keyset';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';
import { addMessage, me, state as chat } from '../../chat/mocks/chatState';
import { emit, id, notFound, state } from './laterState';

type Proposal = components['schemas']['MessageProposal'];

/** A proposal of the person's service account accountId, waiting for
 * them, as a test or the demo adds it; the person's tabs hear it. */
export function addProposal(p: Omit<Proposal, 'id' | 'ownerId' | 'createdAt'> & { id?: string }) {
  const proposal: Proposal = {
    id: p.id ?? id(),
    ownerId: me(),
    createdAt: new Date().toISOString(),
    ...p,
  };
  state.proposals.push(proposal);
  emit('message-proposals.changed', {
    messageProposalId: proposal.id,
    channelId: proposal.channelId,
  });
  return proposal;
}

const mine = (id: string) => state.proposals.find((p) => p.id === id && p.ownerId === me());

function drop(p: Proposal) {
  state.proposals = state.proposals.filter((x) => x !== p);
  emit('message-proposals.changed', { messageProposalId: p.id, channelId: p.channelId });
}

// The signed-in person is never a service account here: they list,
// send and discard; proposing answers 403 as for a person.
export const proposalHandlers = [
  http.get('/message-proposals', ({ query, response }) => {
    const page = keysetPage(
      state.proposals.filter((p) => p.ownerId === me()),
      (p) => p.createdAt,
      query,
      { list: 'proposals' },
    );
    return page
      ? response(200).json(page)
      : response('default').json(problem(422), { status: 422 });
  }),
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
  http.post(
    '/message-proposals/{messageProposalId}/send',
    async ({ params, request, response }) => {
      const p = mine(params.messageProposalId);
      if (!p) return response('default').json(problem(404), notFound);
      // As the api: the account must still be a member who may post there.
      if (chat.members.get(p.channelId)?.has(p.accountId) !== true)
        return response('default').json(problem(409), { status: 409 });
      const body = (await request.json().catch(() => ({}))) as { markdown?: string };
      drop(p);
      const posted = addMessage(p.channelId, p.accountId, (body.markdown ?? p.markdown).trimEnd(), {
        ...(p.threadRootId ? { threadRootId: p.threadRootId } : {}),
      });
      mockRealtime.emit(`channel:${p.channelId}`, {
        type: 'message.posted',
        channelId: p.channelId,
        messageId: posted.id,
        ...(p.threadRootId ? { threadRootId: p.threadRootId } : {}),
      });
      return response(201).json(posted);
    },
  ),
];
