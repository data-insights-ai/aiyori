// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Node } from '@tiptap/pm/model';

import { problemType } from '../../../api/problem';
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { problem } from '../../../mocks/problem';
import { me } from '../../chat/mocks/chatState';
import { addProposalSource } from '../../notify/mocks/proposals';
import { allKept, changed, documentOf, type Kept, mayWrite, schema, stored } from './documents';
import type { KeptEdit } from './kept';

type Edit = components['schemas']['DocumentEdit'];

const read = async (k: Kept) => {
  const { documentSchema } = await import('../schema');
  return { documentSchema, doc: documentSchema.nodeFromJSON(k.content) };
};

/** The blocks of a range as Markdown, which is their words here. */
const words = (doc: Node, from: number, to: number) => doc.textBetween(from, to, '\n\n');

/** Whether the range still holds what the edit wrote. */
const asWritten = (doc: Node, e: KeptEdit) => e.from < e.to && words(doc, e.from, e.to) === e.after;

/** Says what a suggestion shows (DocumentEdit.digest). */
const digest = (before: string | undefined, after: string) =>
  JSON.stringify([before ?? null, after]);

/** The edit as the server answers it. */
function shown(doc: Node, e: KeptEdit): Edit {
  const { from, to, after } = e;
  const gone = e.before !== undefined && from >= to;
  const before = from < to ? words(doc, from, to) : undefined;
  const above = words(doc, 0, from).split('\n\n').filter(Boolean).at(-1) ?? '';
  return {
    id: e.id,
    suggested: e.suggested,
    by: e.by,
    for: e.for,
    createdAt: e.createdAt,
    ...(e.acceptedBy && { acceptedBy: e.acceptedBy }),
    ...(e.foreignInput && { foreignInput: e.foreignInput }),
    ...(e.suggested && !gone && { digest: digest(before, after) }),
    changes: e.suggested
      ? [
          {
            range: { from, to },
            gone,
            after,
            ...(before === undefined ? !gone && { below: above } : { before }),
          },
        ]
      : [],
    written: !e.suggested && asWritten(doc, e) ? [{ from, to }] : [],
  };
}

/** Puts a paragraph, or none, in the range of an edit. */
async function write(k: Kept, e: KeptEdit, text: string | undefined, by: string) {
  const content =
    text === undefined ? [] : [{ type: 'paragraph', content: [{ type: 'text', text }] }];
  const { from, to } = e;
  const steps = [
    { stepType: 'replace', from, to, ...(content.length > 0 && { slice: { content } }) },
  ];
  const { version } = k.document;
  await stored(k, { version, ref: crypto.randomUUID(), schema, steps }, by);
  e.from = from;
  e.to = from + (text === undefined ? 0 : text.length + 2);
}

/** An edit by an assistant or a workflow: `text` as a paragraph in the
 * place of the text's block number `block`, or at its end. */
export async function mockEdit(
  documentId: string,
  by: string,
  text: string,
  more: { block?: number; suggested?: boolean; foreignInput?: Edit['foreignInput'] } = {},
) {
  const k = documentOf(documentId);
  if (!k) throw new Error('no such document');
  const { doc } = await read(k);
  let from = doc.content.size;
  let to = from;
  if (more.block !== undefined) {
    const at = more.block;
    doc.forEach((node, offset, i) => {
      if (i + 1 === at) [from, to] = [offset, offset + node.nodeSize];
    });
  }
  const e: KeptEdit = {
    id: crypto.randomUUID(),
    suggested: more.suggested === true,
    by,
    for: me(),
    createdAt: new Date().toISOString(),
    foreignInput: more.foreignInput,
    ...(from < to && { before: words(doc, from, to) }),
    after: text,
    below: words(doc, 0, from).split('\n\n').filter(Boolean).at(-1),
    from,
    to,
  };
  if (!e.suggested) await write(k, e, text, by);
  k.edits.push(e);
  changed(k.document, 'edits');
  return e.id;
}

const drop = (k: Kept, e: KeptEdit) => {
  k.edits = k.edits.filter((x) => x !== e);
  changed(k.document, 'edits');
};

const blocksChanged = () => ({
  type: problemType('document-blocks-changed'),
  title: 'Document blocks changed',
  status: 409 as const,
});

const waiting = () =>
  allKept()
    .filter(mayWrite)
    .flatMap((k) => k.edits.filter((e) => e.suggested).map((e) => ({ k, e })));

/** A suggestion as a proposal. Its words now are the document's to say;
 * the list shows those it was made on. */
const asProposal = ({ k, e }: { k: Kept; e: KeptEdit }) => ({
  id: e.id,
  kind: 'documentEdit',
  proposedBy: e.by,
  channelId: k.document.channelId,
  createdAt: e.createdAt,
  decidable: true,
  details: {
    documentId: k.document.id,
    title: k.document.title,
    edit: {
      id: e.id,
      suggested: true,
      by: e.by,
      for: e.for,
      createdAt: e.createdAt,
      ...(e.foreignInput && { foreignInput: e.foreignInput }),
      digest: digest(e.before, e.after),
      changes: [
        {
          range: { from: e.from, to: e.to },
          gone: e.before !== undefined && e.from >= e.to,
          after: e.after,
          ...(e.before === undefined ? { below: e.below ?? '' } : { before: e.before }),
        },
      ],
      written: [],
    } satisfies Edit,
  },
});

addProposalSource({
  kinds: ['documentEdit'],
  list: () => waiting().map(asProposal),
  accept: async (p, edits) => {
    const found = waiting().find((w) => w.e.id === p.id);
    if (!found) return { status: 404 };
    const { k, e } = found;
    if (e.before !== undefined && e.from >= e.to) return { status: 409, body: blocksChanged() };
    const now = e.from < e.to ? words((await read(k)).doc, e.from, e.to) : undefined;
    if (edits?.digest !== digest(now, e.after)) {
      if (now !== undefined) e.before = now;
      return { status: 409, body: blocksChanged() };
    }
    e.suggested = false;
    e.acceptedBy = me();
    await write(k, e, e.after, e.by);
    changed(k.document, 'edits');
    return { details: { ...k.document } };
  },
  reject: (p) => {
    const found = waiting().find((w) => w.e.id === p.id);
    if (!found) return { status: 404 };
    drop(found.k, found.e);
    return undefined;
  },
});

export const editHandlers = [
  http.get('/channel-documents/{documentId}/edits', async ({ params, response }) => {
    const k = documentOf(params.documentId);
    if (!k) return response('default').json(problem(404), { status: 404 });
    const { doc } = await read(k);
    const items = k.edits.map((e) => shown(doc, e)).filter((e) => e.suggested || e.written.length);
    return response(200).json({ version: k.document.version, items });
  }),
  http.post('/channel-documents/{documentId}/edits/{editId}/undo', async ({ params, response }) => {
    const k = documentOf(params.documentId);
    const e = k?.edits.find((x) => x.id === params.editId && !x.suggested);
    if (!k || !e) return response('default').json(problem(404), { status: 404 });
    if (!mayWrite(k)) return response('default').json(problem(403), { status: 403 });
    if (!asWritten((await read(k)).doc, e))
      return response('default').json(blocksChanged(), { status: 409 });
    await write(k, e, e.before, me());
    drop(k, e);
    return response(200).json(k.document);
  }),
];
