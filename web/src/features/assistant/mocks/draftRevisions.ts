// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { mockAssistant, mockCommandAssistant } from './assistants';
import { me, state } from '../../chat/mocks/chatState';
import { streamCommandAnswer } from './commandAnswers';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';

/** What the mock's assistant writes for each preset: it has no model, so
 * it marks the draft with what it was asked. */
function revised(draft: string, preset?: string, language?: string, instruction?: string) {
  switch (preset) {
    case 'shorter':
      return draft.split(/(?<=[.!?])\s/)[0] ?? draft;
    case 'markdown':
      return draft
        .split(/(?<=[.!?])\s+/)
        .map((s) => `- ${s}`)
        .join('\n');
    case 'translate':
      return `[${language ?? ''}] ${draft}`;
    case 'reply':
      return 'I can take that over.';
    case undefined:
      return `${draft} (${instruction ?? ''})`.trim();
    default:
      return `${draft.charAt(0).toUpperCase()}${draft.slice(1).replace(/\bteh\b/g, 'the')}`;
  }
}

// reviseDraft as the server answers it: refused in an encrypted channel,
// the caller's assistant (or the one they chose) revises, and the text
// streams as a command answer only they read.
export const draftRevisionHandlers = [
  http.post('/channels/{channelId}/draft-revisions', async ({ params, request, response }) => {
    const body = await request.json();
    const channel = state.channels.find((c) => c.id === params.channelId);
    if (!channel) return response('default').json(problem(404), { status: 404 });
    if (channel.encrypted) return response('default').json(problem(409), { status: 409 });
    const assistant =
      body.agentId === undefined ? mockCommandAssistant(me()) : mockAssistant(body.agentId);
    if (!assistant) return response(200).json({ problem: 'noAgent' });
    if (channel.agentMode === 'off')
      return response(200).json({ agentId: assistant.id, problem: 'off' });
    const calendar = body.context?.includes('calendar') ?? false;
    const converses =
      body.preset === 'reply' ||
      (body.instruction !== undefined && body.context?.includes('conversation') === true);
    if (body.draft.trim() === '' && !calendar && !converses)
      return response('default').json(problem(422), { status: 422 });
    // Asked about the calendar, the mock answers from its fixed busy hours
    // (meetings' mock calendar), after the draft when there is one.
    const markdown = calendar
      ? `${body.draft} I am free from 11:00 to 14:00 and after 15:00.`.trim()
      : revised(body.draft, body.preset, body.language, body.instruction);
    return response(200).json({
      agentId: assistant.id,
      answerId: streamCommandAnswer(assistant.id, markdown),
    });
  }),
];
