// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { me, state, viewMessage } from './chatState';
import { answerForm, closeForm, forms, isAnonymous } from './formState';
import { http } from '../../../mocks/http';
import { mockAccounts } from '../../identity/mocks/identity';
import { emitMessageEvent } from './reactions';
import { problem } from '../../../mocks/problem';
import { pageInOrder } from '../../../mocks/keyset';

// Messages with buttons and forms in the chat mock, as the server answers
// them; the events go out as the server's would.

const findMessage = (id: string) => state.messages.find((m) => m.id === id);
/** The message and its form when the caller sent it, or the status the
 * server refuses with: only the sender reads the answers or changes it. */
function sentForm(messageId: string) {
  const m = findMessage(messageId);
  const f = forms.get(messageId);
  if (!m || !f) return { refused: 404 as const };
  if (m.authorId !== me()) return { refused: 403 as const };
  return { m, f };
}

/** Someone else answers a form with its first button: the answer and its
 * realtime event, so every screen shows it. */
export function mockFormAnswerFromBob(messageId: string) {
  const bob = mockAccounts()[1];
  const action = forms.get(messageId)?.ui.components.find((c) => c.component === 'Button')?.action;
  if (!bob || !action) return;
  const answer = { userId: bob.id, action, values: {}, answeredAt: new Date().toISOString() };
  if (answerForm(messageId, answer)) emitMessageEvent('interaction.answered', messageId, bob.id);
}

export const formHandlers = [
  http.post('/messages/{messageId}/interaction/answers', async ({ params, request, response }) => {
    const m = findMessage(params.messageId);
    if (!m || m.deleted) return response('default').json(problem(404), { status: 404 });
    if (!state.members.get(m.channelId)?.has(me()))
      return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    const answer = {
      userId: me(),
      action: body.action,
      values: body.values ?? {},
      answeredAt: new Date().toISOString(),
    };
    if (!answerForm(m.id, answer, body.replace ?? false))
      return response('default').json(problem(409), { status: 409 });
    // An anonymous vote tells nobody anything until the poll closes.
    if (!isAnonymous(forms.get(m.id))) emitMessageEvent('interaction.answered', m.id, me());
    return response(200).json(viewMessage(m));
  }),
  http.get('/messages/{messageId}/interaction/answers', ({ params, query, response }) => {
    const f = forms.get(params.messageId);
    if (isAnonymous(f)) return response('default').json(problem(403), { status: 403 });
    const open = f?.poll?.ballot === 'open';
    const s = open ? readForm(params.messageId) : sentForm(params.messageId);
    if ('refused' in s) return response('default').json(problem(s.refused), { status: s.refused });
    return response(200).json(pageInOrder(s.f.answers, (answer) => answer.userId, query));
  }),
  http.patch('/messages/{messageId}/interaction', async ({ params, request, response }) => {
    const body = await request.json();
    const s = body.ui ? sentForm(params.messageId) : closingForm(params.messageId);
    if ('refused' in s) return response('default').json(problem(s.refused), { status: s.refused });
    if (body.ui && s.f.poll) return response('default').json(problem(422), { status: 422 });
    if (body.ui) s.f.ui = body.ui;
    const closing = body.closed === true && s.f.closedAt === undefined;
    if (body.closed === true) closeForm(s.f);
    emitMessageEvent('interaction.updated', s.m.id, me());
    if (closing && s.f.poll) emitMessageEvent('poll.closed', s.m.id, me());
    return response(200).json(viewMessage(s.m));
  }),
];

/** A poll with open ballots, whose votes every reader of its channel
 * lists. */
function readForm(messageId: string) {
  const m = findMessage(messageId);
  const f = forms.get(messageId);
  if (!m || !f || m.deleted) return { refused: 404 as const };
  return { m, f };
}

/** The form the caller may close: their own, or a poll in a channel
 * they own. */
function closingForm(messageId: string) {
  const s = sentForm(messageId);
  if (!('refused' in s) || s.refused !== 403) return s;
  const m = findMessage(messageId);
  const f = forms.get(messageId);
  const owner = m && state.channels.find((c) => c.id === m.channelId)?.createdBy === me();
  return m && f?.poll && owner ? { m, f } : s;
}
