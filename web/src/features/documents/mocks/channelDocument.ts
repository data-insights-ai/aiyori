// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The document a channel shows first.
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mayPost } from '../../chat/mocks/channelSettings';
import { me, state as chat } from '../../chat/mocks/chatState';
import { allKept, changed, channelOf, documentOf, type Kept, mockDocument } from './documents';

type Tree = Record<string, unknown>;

const section = (text: string, under: Tree) => [
  { type: 'heading', attrs: { level: 2 }, content: [{ type: 'text', text }] },
  under,
];
const entries = (params: Tree) => ({ type: 'liveBlock', attrs: { kind: 'entries', params } });

/** The server's default layout, in English. */
const layout = (channelId: string): Tree => ({
  type: 'doc',
  content: [
    ...section('Purpose', { type: 'paragraph' }),
    ...section('Decisions', entries({ channelId, kind: 'decision' })),
    ...section('Open questions', entries({ channelId, kind: 'question', open: true })),
    ...section('Action items', entries({ channelId, kind: 'actionItem', open: true })),
    ...section('Links and files', { type: 'paragraph' }),
  ],
});

const ofChannel = (channelId: string) =>
  allKept().find((d) => d.document.channelId === channelId && d.document.channelDocument);

/** Makes a document its channel's; the one before is an ordinary one. */
function setOfChannel(k: Kept) {
  const before = ofChannel(k.document.channelId);
  if (before) before.document = { ...before.document, channelDocument: false };
  k.document = { ...k.document, channelDocument: true };
  changed(k.document, 'channel');
  return k.document;
}

/** The channel's document, as if a person had opened it first. */
export function mockChannelDocument(channelId: string, by = me()) {
  const there = ofChannel(channelId);
  if (there) return there.document;
  const name = chat.channels.find((c) => c.id === channelId)?.name ?? '';
  const made = mockDocument(channelId, name, by, layout(channelId));
  const k = documentOf(made.id);
  return k ? setOfChannel(k) : made;
}

export const channelDocumentHandlers = [
  http.get('/channels/{channelId}/document', ({ params, response }) => {
    const k = channelOf(params.channelId) && ofChannel(params.channelId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    return response(200).json(k.document);
  }),
  http.post('/channels/{channelId}/document', ({ params, response }) => {
    const c = channelOf(params.channelId);
    if (!c) return response('default').json(problem(404), { status: 404 });
    const there = ofChannel(c.id);
    if (there) return response(200).json(there.document);
    if (!mayPost(c)) return response('default').json(problem(403), { status: 403 });
    if (c.encrypted || c.kind === 'direct')
      return response('default').json(problem(409), { status: 409 });
    return response(200).json(mockChannelDocument(c.id));
  }),
  http.put('/channels/{channelId}/document', async ({ params, request, response }) => {
    const c = channelOf(params.channelId);
    const { documentId } = await request.json();
    const k = documentOf(documentId);
    if (!c || k?.document.channelId !== c.id)
      return response('default').json(problem(404), { status: 404 });
    if (c.createdBy !== me()) return response('default').json(problem(403), { status: 403 });
    return response(200).json(k.document.channelDocument ? k.document : setOfChannel(k));
  }),
];
