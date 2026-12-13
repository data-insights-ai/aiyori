// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { me, stamp, state } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { notifyWaiting } from './hooks';
import { gone } from '../../notify/mocks/notifyState';
import { mockHint, mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';

type Message = components['schemas']['Message'];
type Preview = components['schemas']['AssistantAnswerPreview'];

// Answers held for the caller, as the api holds an answer whose run read
// their own calendar, Drive or mail where others read: a mention with
// "[fake:read-drive]" reads the caller's Drive, keeps its text here and
// waits for their review; they post it or keep it.

/** In a mention, makes the mock assistant read the caller's Drive. */
export const mockPersonal = '[fake:read-drive]';

/** The held answer's text, naming the file it read. */
export const mockPreviewText =
  'The offer for Acme is **40 seats** at 12 EUR a month, valid until Friday.\n\n[Acme offer 2026](https://docs.google.com/document/d/acme/edit)';

const previews = new Map<string, { preview: Preview; notificationId: string }>();

/** Starts over without held answers. */
export function resetAnswerPreviewMock() {
  previews.clear();
}

/** The server's textHash: SHA-256 of the text, in hex. */
async function hashOf(text: string): Promise<string> {
  const sum = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(text));
  return [...new Uint8Array(sum)].map((b) => b.toString(16).padStart(2, '0')).join('');
}

/** Holds reply for the person who asked: it waits for their review, and
 * they are told. */
export function holdForReview(reply: Message) {
  const n = notifyWaiting(reply);
  void hashOf(mockPreviewText).then((textHash) => {
    previews.set(reply.id, {
      notificationId: n.id,
      preview: {
        answerId: reply.id,
        assistantId: reply.authorId,
        channelId: reply.channelId,
        text: mockPreviewText,
        textHash,
        createdAt: stamp(),
      },
    });
    updated(reply);
  });
}

function updated(m: Message) {
  mockRealtime.emit(
    `channel:${m.channelId}`,
    {
      type: 'answer.updated',
      channelId: m.channelId,
      messageId: m.id,
      ...(m.threadRootId ? { threadRootId: m.threadRootId } : {}),
    },
    mockHint('answer.updated', m),
  );
}

/** The held answer of the caller, 404 for any other. */
function heldFor(answerId: string) {
  const m = state.messages.find((x) => x.id === answerId);
  const held = previews.get(answerId);
  return m?.answer?.forId === me() && held ? { m, held } : undefined;
}

/** Posts the held text as the answer, or closes it kept. */
function decide(m: Message, text: string, post: boolean) {
  if (!m.answer) return;
  const answer = { ...m.answer, state: 'done' as const, closedAt: stamp() };
  delete answer.waitingFor;
  if (post) {
    m.markdown = text;
    state.versions.set(m.id, [{ version: 1, markdown: text, createdAt: m.createdAt }]);
  } else answer.problem = 'keptPrivate';
  m.answer = answer;
}

/** getAssistantAnswerPreview and decideAssistantAnswerPreview. */
export const answerPreviewHandlers = [
  http.get('/assistant-answers/{answerId}/preview', ({ params, response }) => {
    const found = heldFor(params.answerId);
    if (!found) return response('default').json(problem(404), { status: 404 });
    return response(200).json(found.held.preview);
  }),
  http.put(
    '/assistant-answers/{answerId}/preview/decision',
    async ({ params, request, response }) => {
      const found = heldFor(params.answerId);
      if (!found) return response('default').json(problem(404), { status: 404 });
      const body = await request.json();
      const { m, held } = found;
      if (held.preview.decision || body.textHash !== held.preview.textHash)
        return response('default').json(problem(409), { status: 409 });
      decide(m, held.preview.text, body.post);
      held.preview = {
        ...held.preview,
        decision: body.post ? 'posted' : 'private',
        decidedAt: stamp(),
      };
      gone(held.notificationId);
      updated(m);
      return response(200).json(held.preview);
    },
  ),
];
