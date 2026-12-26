// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Extensions, getSchema, mergeAttributes, Node, wrappingInputRule } from '@tiptap/core';
import { OrderedList, TaskItem, TaskList } from '@tiptap/extension-list';
import { TableKit } from '@tiptap/extension-table';
import type { Node as ModelNode } from '@tiptap/pm/model';
import StarterKit from '@tiptap/starter-kit';

import { numbered, safeHref } from './accepted';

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

/** A block that shows a module's data (LiveBlockPart): its kind and
 * parameters, never the data. */
export const LiveBlock = Node.create({
  name: 'liveBlock',
  group: 'block',
  atom: true,
  addAttributes: () => ({
    kind: { default: '', validate: 'string', rendered: false },
    params: { default: {}, validate: 'object', rendered: false },
  }),
  parseHTML: () => [{ tag: 'div[data-live-block]', getAttrs: writtenLive }],
  renderHTML: ({ node }) => [
    'div',
    {
      'data-live-block': String(node.attrs.kind),
      'data-params': JSON.stringify(node.attrs.params),
    },
  ],
});

/** A live block as copied; nothing for parameters that are no JSON object. */
function writtenLive(el: HTMLElement) {
  try {
    const params: unknown = JSON.parse(el.dataset.params ?? '');
    if (params === null || typeof params !== 'object' || Array.isArray(params)) return false;
    return { kind: el.dataset.liveBlock, params };
  } catch {
    return false;
  }
}

/** A numbered list as typed: only from a number the server takes. One
 * pasted is read as any other text (editor/formats.ts), not by a rule of
 * the list's own, which no filter sees. */
const NumberedList = OrderedList.extend({
  addProseMirrorPlugins: () => [],
  addInputRules() {
    return [
      wrappingInputRule({
        find: numbered,
        type: this.type,
        getAttributes: (match) => ({ start: Number(match[1]) }),
        joinPredicate: (match, node) =>
          node.childCount + Number(node.attrs.start) === Number(match[1]),
      }),
    ];
  },
});

/** What a document can hold. The server's copy of this schema
 * (internal/modules/documents/internal/engine/schema.json) is written from it
 * by together/together.test.ts; a node or mark is only ever added (ADR 0038). */
export const documentNodes: Extensions = [
  StarterKit.configure({
    undoRedo: false,
    // Every browser would add its own last line to an edit of someone else.
    trailingNode: false,
    underline: false,
    // Looks as in a message.
    code: { HTMLAttributes: { class: 'md-code' } },
    orderedList: false,
    heading: { levels: [1, 2, 3] },
    link: { openOnClick: false, isAllowedUri: (url) => safeHref(url) },
  }),
  NumberedList,
  TaskList,
  TaskItem.configure({ nested: true }),
  TableKit,
  Callout,
  DocumentMention,
  LiveBlock,
];

export const documentSchema = getSchema(documentNodes);

/** The empty document, which the server starts every one from. */
export const emptyDocument = { type: 'doc', content: [{ type: 'paragraph' }] };

/** The words between two positions as the server quotes them: a space
 * between blocks, a mention as its token. */
export const wordsBetween = (doc: ModelNode, from: number, to: number): string =>
  doc
    .textBetween(from, to, ' ', (leaf) =>
      leaf.type.name === DocumentMention.name ? `<@${String(leaf.attrs.id)}>` : ' ',
    )
    .trim();
