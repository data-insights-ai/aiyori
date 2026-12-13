// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { mockCommandAssistant } from './assistants';
import { me, state } from '../../chat/mocks/chatState';
import { streamCommandAnswer } from './commandAnswers';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';

// translateMessage as the server answers it: refused in an encrypted
// channel, the caller's assistant translates, and the text streams as a
// command answer marked as a machine translation. The mock has no model,
// so it marks each text with the language instead of translating it.
export const translationHandlers = [
  http.post('/messages/{messageId}/translations', async ({ params, request, response }) => {
    const { language, thread = false } = await request.json();
    const m = state.messages.find((x) => x.id === params.messageId);
    const channel = state.channels.find((c) => c.id === m?.channelId);
    if (!m || !channel) return response('default').json(problem(404), { status: 404 });
    if (channel.encrypted) return response('default').json(problem(409), { status: 409 });
    const assistant = mockCommandAssistant(me());
    if (!assistant) return response(200).json({ problem: 'noAssistant' });
    if (channel.assistantMode === 'off')
      return response(200).json({ assistantId: assistant.id, problem: 'off' });
    const rootId = m.threadRootId ?? m.id;
    const texts = thread
      ? state.messages.filter((x) => x.id === rootId || x.threadRootId === rootId)
      : [m];
    const markdown = texts.map((x) => `[${language}] ${x.markdown}`).join('\n\n');
    const answerId = streamCommandAnswer(assistant.id, markdown, {
      messageId: thread ? rootId : m.id,
      thread,
      language,
    });
    return response(200).json({ assistantId: assistant.id, answerId });
  }),
];
