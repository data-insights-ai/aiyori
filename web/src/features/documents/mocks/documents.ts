// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { problemType } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem, versionStale } from '../../../mocks/problem';
import { mockRealtime } from '../../../mocks/realtime';
import { mayPost } from '../../chat/mocks/channelSettings';
import { addMessage, me, reads, state as chat } from '../../chat/mocks/chatState';
import { mockAccounts, mockMe } from '../../identity/mocks/identity';
import { emitMessage, emitPosted } from '../../chat/mocks/fromBob';
import { schemaNumber } from '../schemaNumber';
import { type KeptComment, type KeptEdit, type KeptVersion, movePlaces } from './kept';

type Document = components['schemas']['Document'];
type Commit = components['schemas']['DocumentCommit'];
type NewCommit = components['schemas']['NewDocumentCommit'];
type Policy = components['schemas']['DocumentPolicy'];
type Tree = Record<string, unknown>;

/** The schema the mock's server reads and writes. */
export const schema = schemaNumber;
const empty = (): Tree => ({ type: 'doc', content: [{ type: 'paragraph' }] });
const ceilings = {
  perConversation: 1000,
  blocks: 10_000,
  stateBytes: 8_388_608,
  commitBytes: 1_048_576,
};
const defaults = (): Policy => ({
  version: 0,
  creators: 'members',
  limits: { perConversation: 200, blocks: 2000, stateBytes: 2_097_152, commitBytes: 262_144 },
  ceilings,
});

export interface Kept {
  document: Document;
  content: Tree;
  commits: Commit[];
  comments: KeptComment[];
  edits: KeptEdit[];
  versions: KeptVersion[];
}

const state = { documents: [] as Kept[], policy: defaults() };

export function resetDocuments() {
  state.documents = [];
  state.policy = defaults();
}

export const allKept = () => state.documents;
const channelOf = (id: string) => chat.channels.find((c) => c.id === id && reads(c));
export const documentOf = (id: string) =>
  state.documents.find((d) => d.document.id === id && channelOf(d.document.channelId));
export const mayWrite = (k: Kept) => {
  const c = channelOf(k.document.channelId);
  return c !== undefined && mayPost(c) && !c.archived;
};

/** Whether the policy lets the caller create documents in a conversation, by
 * the server's rule. */
const mayCreate = (c: NonNullable<ReturnType<typeof channelOf>>) =>
  state.policy.creators !== 'managers' ||
  mockMe().role === 'admin' ||
  c.kind === 'direct' ||
  c.createdBy === me();

export function changed(
  d: Document,
  change: 'created' | 'renamed' | 'text' | 'comments' | 'version' | 'edits' | 'deleted' | 'channel',
) {
  mockRealtime.emit(`channel:${d.channelId}`, {
    type: 'document.changed',
    channelId: d.channelId,
    documentId: d.id,
    version: d.version,
    change,
  });
}

const withText = (k: Kept) => ({ ...k.document, schema, content: k.content });

/** Adds a document as if a person had created it, with the text given. */
export function mockDocument(channelId: string, title: string, by = me(), content = empty()) {
  const m = addMessage(channelId, by, title);
  emitPosted(m);
  const now = new Date().toISOString();
  const kept: Kept = {
    document: {
      id: crypto.randomUUID(),
      channelId,
      messageId: m.id,
      title,
      version: 0,
      createdBy: by,
      updatedBy: by,
      createdAt: now,
      updatedAt: now,
      channelDocument: false,
    },
    content,
    commits: [],
    comments: [],
    edits: [],
    versions: [],
  };
  state.documents.push(kept);
  changed(kept.document, 'created');
  return kept.document;
}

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
  state.documents.find((d) => d.document.channelId === channelId && d.document.channelDocument);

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

/** Stores a commit by the server's rule, one sent twice once: moved over the commits since, a
 * step that no longer fits dropped. Undefined when it does not apply. */
export async function stored(k: Kept, body: NewCommit, by: string): Promise<Commit | undefined> {
  // The editor's code, which only an open document needs.
  const [{ documentSchema }, { takes }, { moveOver, readCommit }] = await Promise.all([
    import('../schema'),
    import('../accepted'),
    import('../steps'),
  ]);
  // Looked for only now: from here to its storing nothing else runs.
  const known = k.commits.find((c) => c.ref === body.ref);
  if (known) return known;
  try {
    const own = readCommit(documentSchema, body).steps;
    const others = k.commits
      .filter((c) => c.version > body.version)
      .flatMap((c) => readCommit(documentSchema, c).steps);
    const { doc, kept } = moveOver(documentSchema.nodeFromJSON(k.content), own, others);
    doc.check();
    if (!takes(doc)) return undefined;
    const createdAt = new Date().toISOString();
    const version = k.document.version + 1;
    const commit: Commit = {
      version,
      ref: body.ref,
      steps: kept.map((m) => m.step.toJSON() as Tree),
      by,
      createdAt,
    };
    k.content = doc.toJSON() as Tree;
    movePlaces(k, kept);
    k.commits.push(commit);
    k.document = { ...k.document, version, updatedBy: by, updatedAt: createdAt };
    changed(k.document, 'text');
    return commit;
  } catch {
    return undefined;
  }
}

/** Another person's edit of an open document, on its newest version. */
export async function mockCommitFrom(by: string, documentId: string, steps: Tree[]) {
  const k = documentOf(documentId);
  if (!k) throw new Error('no such document');
  const c = await stored(
    k,
    { version: k.document.version, ref: crypto.randomUUID(), schema, steps },
    by,
  );
  if (!c) throw new Error('the steps do not apply');
  return c;
}

const conflict = (name: string, title: string) => ({
  type: problemType(name),
  title,
  status: 409 as const,
});

export const documentHandlers = [
  http.get('/channels/{channelId}/document', ({ params, response }) => {
    if (!channelOf(params.channelId)) {
      return response('default').json(problem(404), { status: 404 });
    }
    const k = ofChannel(params.channelId);
    return response(200).json(k ? { document: k.document } : {});
  }),
  http.post('/channels/{channelId}/document', ({ params, response }) => {
    const c = channelOf(params.channelId);
    if (!c) return response('default').json(problem(404), { status: 404 });
    const there = ofChannel(c.id);
    if (there) return response(200).json(there.document);
    if (!mayPost(c) || !mayCreate(c))
      return response('default').json(problem(403), { status: 403 });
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
  http.get('/channels/{channelId}/documents', ({ params, response }) => {
    if (!channelOf(params.channelId))
      return response('default').json(problem(404), { status: 404 });
    const items = state.documents
      .filter((d) => d.document.channelId === params.channelId)
      .map((d) => d.document)
      .reverse();
    return response(200).json({ items });
  }),
  http.post('/channels/{channelId}/documents', async ({ params, request, response }) => {
    const c = channelOf(params.channelId);
    if (!c) return response('default').json(problem(404), { status: 404 });
    if (!mayPost(c) || !mayCreate(c))
      return response('default').json(problem(403), { status: 403 });
    if (c.encrypted) return response('default').json(problem(409), { status: 409 });
    const title = (await request.json()).title.trim();
    if (title === '') return response('default').json(problem(422), { status: 422 });
    const d = mockDocument(c.id, title);
    return response(201).json(withText(documentOf(d.id) as Kept));
  }),
  http.get('/channel-documents/{documentId}', ({ params, response }) => {
    const k = documentOf(params.documentId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    return response(200).json(withText(k));
  }),
  http.patch('/channel-documents/{documentId}', async ({ params, request, response }) => {
    const k = documentOf(params.documentId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    if (!mayWrite(k)) return response('default').json(problem(403), { status: 403 });
    const title = (await request.json()).title.trim();
    if (title === '') return response('default').json(problem(422), { status: 422 });
    k.document = { ...k.document, title, updatedBy: me(), updatedAt: new Date().toISOString() };
    changed(k.document, 'renamed');
    return response(200).json(k.document);
  }),
  http.delete('/channel-documents/{documentId}', ({ params, response }) => {
    const k = documentOf(params.documentId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    if (k.document.createdBy !== me() && channelOf(k.document.channelId)?.createdBy !== me())
      return response('default').json(problem(403), { status: 403 });
    if (k.document.channelDocument) return response('default').json(problem(409), { status: 409 });
    state.documents = state.documents.filter((d) => d !== k);
    const root = k.document.messageId;
    for (const m of chat.messages.filter((x) => x.id === root || x.threadRootId === root)) {
      m.deleted = true;
      m.markdown = '';
      emitMessage('message.deleted', m);
    }
    changed(k.document, 'deleted');
    return response(204).empty();
  }),
  http.get('/channel-documents/{documentId}/commits', ({ params, query, response }) => {
    const k = documentOf(params.documentId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    const after = Number(query.get('cursor') ?? query.get('after'));
    const limit = Number(query.get('limit') ?? 50);
    const rest = k.commits.filter((c) => c.version > after);
    const items = rest.slice(0, limit);
    const last = items.at(-1);
    return response(200).json({
      items,
      schema,
      ...(last && rest.length > limit ? { nextCursor: String(last.version) } : {}),
    });
  }),
  http.post('/channel-documents/{documentId}/commits', async ({ params, request, response }) => {
    const k = documentOf(params.documentId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    if (!mayWrite(k)) return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    if (body.schema !== schema)
      return response('default').json(conflict('document-outdated', 'Document schema outdated'), {
        status: 409,
      });
    const commit = await stored(k, body, me());
    if (!commit) return response('default').json(problem(422), { status: 422 });
    return response(200).json(commit);
  }),
  http.post('/channel-documents/{documentId}/caret', async ({ params, request, response }) => {
    const k = documentOf(params.documentId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    if (!mayWrite(k)) return response('default').json(problem(403), { status: 403 });
    const { version, selection } = await request.json();
    mockRealtime.emit(`channel:${k.document.channelId}`, {
      type: 'document.caret',
      channelId: k.document.channelId,
      documentId: k.document.id,
      userId: me(),
      version,
      ...selection,
    });
    return response(204).empty();
  }),
  http.get('/document-policy', ({ response }) => response(200).json(state.policy)),
  http.put('/document-policy', async ({ request, response }) => {
    const body = await request.json();
    if (body.version !== state.policy.version)
      return response('default').json(versionStale(), { status: 409 });
    const over = Object.entries(body.limits).some(
      ([name, v]) => v < 1 || v > ceilings[name as keyof typeof ceilings],
    );
    if (over) return response('default').json(problem(422), { status: 422 });
    state.policy = {
      ...body,
      version: body.version + 1,
      ceilings,
      updatedBy: me(),
      updatedAt: new Date().toISOString(),
    };
    return response(200).json(state.policy);
  }),
];

/** The stored text of a document; undefined once it is deleted. */
export function mockTextOf(documentId: string): string | undefined {
  const words = (n: Tree): string =>
    typeof n.text === 'string' ? n.text : ((n.content ?? []) as Tree[]).map(words).join('');
  const k = state.documents.find((d) => d.document.id === documentId);
  return k && words(k.content);
}

/** Every document with its text, for the mock's search. */
export const mockDocuments = (): readonly Kept[] => state.documents;

/** The stored tree of a document. */
export const mockContentOf = (documentId: string): Tree | undefined =>
  state.documents.find((d) => d.document.id === documentId)?.content;

export const mockPolicy = () => state.policy;

/** Bob writes in the open document while the caller does: at its start,
 * with his caret behind his words. For the browser tests
 * (window.mockBobWrites). */
export async function mockBobWrites(title: string, text: string) {
  const k = state.documents.find((d) => d.document.title === title);
  const bob = mockAccounts()[1]?.id ?? '';
  if (!k) throw new Error(`no document ${title}`);
  const c = await mockCommitFrom(bob, k.document.id, [
    {
      stepType: 'replace',
      from: 1,
      to: 1,
      slice: { content: [{ type: 'text', text }] },
    },
  ]);
  const at = 1 + text.length;
  mockRealtime.emit(`channel:${k.document.channelId}`, {
    type: 'document.caret',
    channelId: k.document.channelId,
    documentId: k.document.id,
    userId: bob,
    version: c.version,
    anchor: at,
    head: at,
  });
}
