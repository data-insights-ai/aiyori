// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { followThread, extraState } from './chatExtraState';
import { mockRealtime } from '../../../mocks/realtime';
import { addMessage, inChannel, me, state, viewMessage } from './chatState';
import { emitPosted } from './fromBob';
import { problem } from '../../../mocks/problem';

// Quoting and marking unread, as the server does them: a quote copies the
// words as a Markdown quote with every mention escaped, so it notifies
// nobody, and names the original; marking unread moves the read position
// back to the message before.

/** Whether the server refuses a text (422): more than 40000 characters, or
 * nothing but blanks. */
export const textRefused = (text: string) => Array.from(text).length > 40_000 || text.trim() === '';

/** Whether the server refuses a new message's text: one may be empty only
 * beside files or as ciphertext. */
export function postRefused(m: components['schemas']['NewMessage']): boolean {
  const beside = m.ciphertext !== undefined || (m.attachmentIds ?? []).length > 0;
  return !(beside && m.markdown === '') && textRefused(m.markdown);
}

/** The refusal of a reply: its root is no message of the channel's own, or
 * it has a priority, which a reply takes none of. */
export function replyRefusal(rootId: string, body: components['schemas']['NewMessage']) {
  const root = state.messages.find((m) => m.id === rootId);
  if (!root || root.threadRootId !== undefined) return 422;
  return body.priority ? 400 : undefined;
}

/** Whether a new text of a quote changes the words it quotes, which the
 * server refuses (422): they are its text up to the first blank line,
 * which a quote never holds; an empty text keeps the current one. */
export function changesQuote(m: { quote?: unknown; markdown: string }, text: string): boolean {
  if (!m.quote || text === '') return false;
  const words = m.markdown.split('\n\n', 1)[0] ?? '';
  return text !== words && !text.startsWith(`${words}\n\n`);
}

/** The words as a Markdown quote, each mention escaped. */
function quoted(markdown: string): string {
  return markdown
    .replace(/(?<!\\)<@/g, '\\<@')
    .split('\n')
    .map((line) => `> ${line}`.trimEnd())
    .join('\n');
}

export const messageActionHandlers = [
  http.post('/messages/{messageId}/quotes', async ({ params, request, response }) => {
    const original = state.messages.find((m) => m.id === params.messageId);
    const body = await request.json();
    const readable = original && state.channels.some((c) => c.id === original.channelId);
    if (!original || !readable) return response('default').json(problem(404), { status: 404 });
    if (original.deleted || original.markdown === '')
      return response('default').json(problem(400), { status: 400 });
    if (!state.members.get(body.channelId)?.has(me()))
      return response('default').json(problem(403), { status: 403 });
    if (body.markdown && textRefused(body.markdown))
      return response('default').json(problem(422), { status: 422 });
    const comment = body.markdown?.trim() ? `\n\n${body.markdown.trimEnd()}` : '';
    const m = addMessage(body.channelId, me(), quoted(original.markdown) + comment, {
      attachmentIds: body.attachmentIds ?? [],
      quote: { messageId: original.id, authorId: original.authorId, createdAt: original.createdAt },
      ...(body.threadRootId === undefined
        ? {}
        : { threadRootId: body.threadRootId, alsoInChannel: body.alsoInChannel ?? false }),
    });
    emitPosted(m);
    return response(201).json(viewMessage(m));
  }),
  http.post('/messages/{messageId}/unread', ({ params, response }) => {
    const m = state.messages.find((x) => x.id === params.messageId);
    if (!m) return response('default').json(problem(404), { status: 404 });
    const earlier = (x: { id: string }) => x.id < m.id;
    if (inChannel(m)) {
      const before = state.messages.filter(
        (x) => x.channelId === m.channelId && inChannel(x) && earlier(x),
      );
      state.reads.set(m.channelId, before.at(-1)?.id ?? '');
      mockRealtime.emit(`user:${me()}`, { type: 'channel.read', channelId: m.channelId });
    }
    if (m.threadRootId !== undefined) {
      const before = state.messages.filter((x) => x.threadRootId === m.threadRootId && earlier(x));
      extraState.threadReads.delete(m.threadRootId);
      followThread(m.threadRootId, before.at(-1)?.id ?? '');
      mockRealtime.emit(`user:${me()}`, { type: 'thread.read', threadRootId: m.threadRootId });
    }
    return response(204).empty();
  }),
];
