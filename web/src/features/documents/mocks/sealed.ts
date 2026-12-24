// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// The mock server's side of documents in end-to-end encrypted
// conversations: it orders what the devices seal and reads none of it
// (internal/modules/documents/sealed.go).
import { problemType } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { mayPost } from '../../chat/mocks/channelSettings';
import { addMessage, me } from '../../chat/mocks/chatState';
import { emitPosted } from '../../chat/mocks/fromBob';
import { state as groups } from '../../encryption/mocks/encryptionState';
import {
  addDocument,
  changed,
  channelOf,
  documentOf,
  type Kept,
  mayWrite,
  schema,
} from './documents';

type Entry = components['schemas']['SealedDocumentEntry'];
type NewEntry = components['schemas']['NewSealedDocumentEntry'];

interface SealedKept {
  entries: Entry[];
  objections: Entry[];
  /** The epoch the newest snapshot was sealed in. */
  epoch: number;
}

const sealed = new Map<string, SealedKept>();

export const resetSealed = () => {
  sealed.clear();
};

/** A sealed document with some entries, for lists of them. */
export function mockSealedDocument(channelId: string, versions: number): string {
  const k = addDocument(addMessage(channelId, me(), ''), 'encrypted');
  const entry = (version: number): Entry =>
    entryOf({ kind: 'commit', version, ref: crypto.randomUUID(), sealed: 'x', schema, epoch: 1 });
  const entries = Array.from({ length: versions }, (_, version) => entry(version));
  sealed.set(k.document.id, { entries, objections: [], epoch: 1 });
  return k.document.id;
}

/** What the mock keeps of a sealed document, for tests that let the server
 * lie. */
export function mockSealed(documentId: string): SealedKept {
  const kept = sealed.get(documentId);
  if (!kept) throw new Error('no such sealed document');
  return kept;
}

const conflict = (name: string) => ({
  type: problemType(name),
  title: 'Conflict',
  status: 409 as const,
});

/** Shows what the server knows of the document again. */
function stand(k: Kept, s: SealedKept) {
  const last = s.entries.findLast((e) => e.kind === 'snapshot' || e.kind === 'settling');
  const snapshot = s.entries.findLast((e) => e.kind === 'snapshot')?.version ?? 0;
  const contested = last?.kind === 'snapshot' && s.objections.some((o) => o.version === snapshot);
  const version = s.entries.at(-1)?.version ?? 0;
  k.document = { ...k.document, version, sealed: { snapshot, contested, due: false } };
}

const entryOf = ({ kind, version, ref, sealed: text }: NewEntry): Entry => ({
  version: kind === 'objection' ? version : version + 1,
  kind,
  ref,
  sealed: text,
  by: me(),
  createdAt: new Date().toISOString(),
});

/** Whether what an entry says in clear is what it is sent as; an objection
 * says which version its writer held. */
function belongs(e: NewEntry, documentId: string, channelId: string): boolean {
  try {
    const { k, d, b, r, m, e: epoch, g } = JSON.parse(e.sealed) as Record<string, unknown>;
    const version = e.kind === 'objection' || b === e.version;
    const what = k === e.kind && d === documentId && r === e.ref && m === e.schema;
    return what && version && epoch === e.epoch && g === groups.groups.get(channelId)?.generation;
  } catch {
    return false;
  }
}

/** Why the server refuses an entry where the document stands, if it
 * does. */
function refused(k: Kept, s: SealedKept, e: NewEntry): string | undefined {
  if (groups.groups.get(k.document.channelId)?.epoch !== e.epoch) return 'stale-epoch';
  const { snapshot, contested } = k.document.sealed ?? { snapshot: 0, contested: false };
  const settled = s.entries.some((x) => x.kind === 'settling' && x.version > snapshot);
  if (e.kind === 'objection')
    return e.version !== snapshot || settled ? 'document-behind' : undefined;
  if (e.version !== k.document.version) return 'document-behind';
  if (!contested) return e.kind === 'settling' ? 'document-behind' : undefined;
  const over = e.kind === 'commit' || (e.kind === 'snapshot' && e.epoch === s.epoch);
  return over ? 'document-unsettled' : undefined;
}

function store(k: Kept, s: SealedKept, e: NewEntry): Entry {
  const entry = entryOf(e);
  if (e.kind === 'objection') s.objections.push(entry);
  else s.entries.push(entry);
  if (e.kind === 'snapshot') s.epoch = e.epoch;
  if (e.kind === 'commit')
    k.document = { ...k.document, updatedBy: me(), updatedAt: entry.createdAt };
  stand(k, s);
  changed(k.document, e.kind === 'objection' ? 'objections' : 'text');
  if (e.kind === 'snapshot') changed(k.document, 'version');
  return entry;
}

export const sealedHandlers = [
  http.post('/channels/{channelId}/sealed-documents', async ({ params, request, response }) => {
    const c = channelOf(params.channelId);
    if (!c) return response('default').json(problem(404), { status: 404 });
    if (!mayPost(c)) return response('default').json(problem(403), { status: 403 });
    const body = await request.json();
    if (!c.encrypted) return response('default').json(problem(409), { status: 409 });
    if (groups.groups.get(c.id)?.epoch !== body.epoch)
      return response('default').json(conflict('stale-epoch'), { status: 409 });
    const { messageId: id, ciphertext, documentId, ref, snapshot, epoch } = body;
    const known = documentOf(documentId);
    if (known) return response(201).json({ ...known.document, schema });
    const entry = { kind: 'snapshot' as const, version: 0, ref, sealed: snapshot, schema, epoch };
    if (!belongs(entry, documentId, c.id))
      return response('default').json(problem(422), { status: 422 });
    const m = addMessage(c.id, me(), '', { id, ciphertext });
    const k = addDocument(m, 'encrypted', { id: documentId });
    const first: SealedKept = { entries: [], objections: [], epoch };
    sealed.set(documentId, first);
    first.entries.push(entryOf(entry));
    stand(k, first);
    emitPosted(m);
    changed(k.document, 'created');
    return response(201).json({ ...k.document, schema });
  }),
  http.get('/channel-documents/{documentId}/sealed-entries', ({ params, query, response }) => {
    const s = documentOf(params.documentId) && sealed.get(params.documentId);
    if (!s) return response('default').json(problem(404), { status: 404 });
    const after = Number(query.get('cursor') ?? query.get('after'));
    const rest = s.entries.filter((e) => e.version > after);
    const items = rest.slice(0, Number(query.get('limit') ?? 50));
    const last = items.at(-1);
    const more = last && rest.length > items.length;
    return response(200).json({ items, ...(more ? { nextCursor: String(last.version) } : {}) });
  }),
  http.post(
    '/channel-documents/{documentId}/sealed-entries',
    async ({ params, request, response }) => {
      const body = await request.json();
      const k = documentOf(params.documentId);
      const s = sealed.get(params.documentId);
      if (!k || !s) return response('default').json(problem(404), { status: 404 });
      if (!mayWrite(k)) return response('default').json(problem(403), { status: 403 });
      const known = [...s.entries, ...s.objections].find((e) => e.ref === body.ref);
      if (known) return response(200).json(known);
      const why = refused(k, s, body);
      if (why) return response('default').json(conflict(why), { status: 409 });
      if (!belongs(body, params.documentId, k.document.channelId))
        return response('default').json(problem(422), { status: 422 });
      return response(200).json(store(k, s, body));
    },
  ),
  http.get('/channel-documents/{documentId}/objections', ({ params, query, response }) => {
    const s = documentOf(params.documentId) && sealed.get(params.documentId);
    if (!s) return response('default').json(problem(404), { status: 404 });
    const version = Number(query.get('version'));
    return response(200).json({ items: s.objections.filter((o) => o.version === version) });
  }),
];

/** The versions of a sealed document: its snapshots. */
export const snapshotsOf = (documentId: string) =>
  sealed
    .get(documentId)
    ?.entries.filter((e) => e.kind === 'snapshot')
    .map(({ version, by, createdAt }) => ({ version, createdAt, authors: by ? [by] : [] }));
