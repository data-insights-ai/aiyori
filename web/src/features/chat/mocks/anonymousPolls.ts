// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { http } from '../../../mocks/http';
import { pageInOrder } from '../../../mocks/keyset';
import { problem } from '../../../mocks/problem';
import { me } from './chatState';
import { ballotKeys, newBallotKey, sealedPolls, takesVotes } from './pollState';
import { pollMessage } from './sealedPolls';

// Anonymous sealed polls in the chat mock, as the server answers them: a
// key, a token per member, a ballot of nobody, and both lists only once
// the poll closed.

/** The box of an anonymous poll the caller reads, for its lists: 404 for
 * none, 409 while it is open. */
function closedBox(messageId: string) {
  const p = pollMessage(messageId) && sealedPolls.get(messageId);
  if (!p?.box) return 404;
  return takesVotes(p) ? 409 : p.box;
}

export const anonymousPollHandlers = [
  http.post('/ballot-keys', async ({ response }) => {
    const key = await newBallotKey();
    ballotKeys.set(key.id, key);
    return response(200).json({ id: key.id, publicKey: key.publicKey });
  }),
  http.post('/messages/{messageId}/ballot-tokens', async ({ params, request, response }) => {
    const p = pollMessage(params.messageId) && sealedPolls.get(params.messageId);
    if (!p?.box) return response('default').json(problem(404), { status: 404 });
    const { generation, epoch, digest, blinded, signature } = await request.json();
    if (digest !== p.digest) return response('default').json(problem(422), { status: 422 });
    const asks = { userId: me(), generation, epoch, digest, blinded, signature };
    const blindSignature = takesVotes(p) ? await p.box.issue(asks) : undefined;
    if (blindSignature === undefined)
      return response('default').json(problem(409), { status: 409 });
    // No event: it would tell the others when a member votes.
    return response(200).json({ blindSignature });
  }),
  http.post('/anonymous-ballots', async ({ request, response }) => {
    const { pollId, ballot } = await request.json();
    const p = sealedPolls.get(pollId);
    if (!p?.box) return response('default').json(problem(422), { status: 422 });
    if (!takesVotes(p) || !p.box.cast(ballot))
      return response('default').json(problem(409), { status: 409 });
    return response(204).empty();
  }),
  http.get('/messages/{messageId}/ballot-tokens', ({ params, query, response }) => {
    const box = closedBox(params.messageId);
    if (typeof box === 'number') return response('default').json(problem(box), { status: box });
    const requests = box.requests.toSorted((a, b) => a.userId.localeCompare(b.userId));
    return response(200).json({
      ...pageInOrder(requests, (r) => r.userId, query),
      erased: box.erased,
    });
  }),
  http.get('/messages/{messageId}/anonymous-ballots', ({ params, query, response }) => {
    const box = closedBox(params.messageId);
    if (typeof box === 'number') return response('default').json(problem(box), { status: box });
    if (box.ballots.length < 3) return response(200).json({ items: [], tooFew: true });
    const ballots = box.ballots.toSorted((a, b) => (a.key < b.key ? -1 : 1));
    return response(200).json({ ...pageInOrder(ballots, (b) => b.key, query), tooFew: false });
  }),
];
