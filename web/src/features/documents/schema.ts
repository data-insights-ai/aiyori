// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Extensions, getSchema, mergeAttributes, Node } from '@tiptap/core';
import { TaskItem, TaskList } from '@tiptap/extension-list';
import { TableKit } from '@tiptap/extension-table';
import StarterKit from '@tiptap/starter-kit';

/** A block set apart: a note, a warning. */
const Callout = Node.create({
  name: 'callout',
  group: 'block',
  content: 'block+',
  defining: true,
  addAttributes: () => ({ kind: { default: 'info', validate: 'string' } }),
  parseHTML: () => [
    { tag: 'aside[data-callout]', getAttrs: (el) => ({ kind: el.dataset.callout }) },
  ],
  renderHTML: ({ node, HTMLAttributes }) => [
    'aside',
    mergeAttributes(HTMLAttributes, { 'data-callout': String(node.attrs.kind) }),
    0,
  ],
});

/** A mention keeps the id alone, as a message's token does: the reader's
 * client names the person, so an erased account leaves no name behind. */
export const DocumentMention = Node.create({
  name: 'mention',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: false,
  addAttributes: () => ({ id: { default: '', validate: 'string' } }),
  parseHTML: () => [{ tag: 'span[data-mention]', getAttrs: (el) => ({ id: el.dataset.mention }) }],
  renderHTML: ({ node, HTMLAttributes }) => [
    'span',
    mergeAttributes(HTMLAttributes, { 'data-mention': String(node.attrs.id) }),
  ],
});

/** What a document can hold. The server's copy of this schema
 * (internal/modules/documents/internal/engine/schema.json) is written from it
 * by together/together.test.ts; a node or mark is only ever added (ADR 0038). */
export const documentNodes: Extensions = [
  StarterKit.configure({
    undoRedo: false,
    underline: false,
    heading: { levels: [1, 2, 3] },
    link: { openOnClick: false, protocols: ['http', 'https', 'mailto'] },
  }),
  TaskList,
  TaskItem.configure({ nested: true }),
  TableKit,
  Callout,
  DocumentMention,
];

export const documentSchema = getSchema(documentNodes);

/** The empty document, which the server starts every one from. */
export const emptyDocument = { type: 'doc', content: [{ type: 'paragraph' }] };
