// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { me, state, viewMessage } from './chatState';
import { answerForm, forms } from './formState';
import { http } from '../../../mocks/http';
import { mockAccounts } from '../../identity/mocks/identity';
import { emitMessageEvent } from './reactions';
import { problem } from '../../../mocks/problem';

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
    if (!answerForm(m.id, answer)) return response('default').json(problem(409), { status: 409 });
    emitMessageEvent('interaction.answered', m.id, me());
    return response(200).json(viewMessage(m));
  }),
  http.get('/messages/{messageId}/interaction/answers', ({ params, response }) => {
    const s = sentForm(params.messageId);
    if ('refused' in s) return response('default').json(problem(s.refused), { status: s.refused });
    return response(200).json({ items: s.f.answers });
  }),
  http.patch('/messages/{messageId}/interaction', async ({ params, request, response }) => {
    const s = sentForm(params.messageId);
    if ('refused' in s) return response('default').json(problem(s.refused), { status: s.refused });
    const body = await request.json();
    if (body.ui) s.f.ui = body.ui;
    if (body.closed === true) s.f.closedAt ??= new Date().toISOString();
    emitMessageEvent('interaction.updated', s.m.id, me());
    return response(200).json(viewMessage(s.m));
  }),
];
