// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { addMessage, me, state as chat } from '../../chat/mocks/chatState';
import { emitPosted } from '../../chat/mocks/fromBob';
import { wordsBetween } from '../comments/words';
import { changed, documentOf, type Kept, mayWrite } from './documents';
import { type KeptComment, moveComments } from './kept';

type Comment = components['schemas']['DocumentComment'];

/** The comment as the server answers it, with its words now. */
async function shown(k: Kept, c: KeptComment): Promise<Comment> {
  const { documentSchema } = await import('../schema');
  const doc = documentSchema.nodeFromJSON(k.content);
  const { messageId, by, createdAt, from, to } = c;
  const quote = from < to && to <= doc.content.size ? wordsBetween(doc, from, to) : '';
  return {
    messageId,
    by,
    createdAt,
    version: k.document.version,
    ...(quote !== '' && { range: { from, to }, quote }),
  };
}

export const commentHandlers = [
  http.get('/channel-documents/{documentId}/comments', async ({ params, response }) => {
    const k = documentOf(params.documentId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    const there = k.comments.filter((c) =>
      chat.messages.some((m) => m.id === c.messageId && !m.deleted),
    );
    const items = await Promise.all(there.map((c) => shown(k, c)));
    return response(200).json({ version: k.document.version, items });
  }),
  http.post('/channel-documents/{documentId}/comments', async ({ params, request, response }) => {
    const k = documentOf(params.documentId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    if (!mayWrite(k)) return response('default').json(problem(403), { status: 403 });
    const { markdown, version, range } = await request.json();
    const [{ documentSchema }, { readCommit }] = await Promise.all([
      import('../schema'),
      import('../steps'),
    ]);
    const c: KeptComment = { messageId: '', by: me(), createdAt: '', ...range };
    const since = k.commits.filter((x) => x.version > version);
    moveComments(
      { comments: [c] },
      since.flatMap((x) => readCommit(documentSchema, x).steps.map((step) => ({ step }))),
    );
    if ((await shown(k, c)).quote === undefined)
      return response('default').json(problem(422), { status: 422 });
    const m = addMessage(k.document.channelId, me(), markdown, {
      threadRootId: k.document.messageId,
    });
    emitPosted(m);
    c.messageId = m.id;
    c.createdAt = m.createdAt;
    k.comments.push(c);
    changed(k.document, 'comments');
    return response(201).json(await shown(k, c));
  }),
];
