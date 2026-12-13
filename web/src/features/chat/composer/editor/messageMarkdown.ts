// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import Link from '@tiptap/extension-link';
import { Markdown } from '@tiptap/markdown';

import { escapeText, messageLines, withEmptyLines } from '../../markdown';

/** What the message needs of the Markdown manager: its escaping of a
 * text node, which is ours (escapeText), and its parsing and writing of a
 * whole text, which follow a message's lines (lines.ts). */
interface Manager {
  encodeTextForMarkdown: (
    text: string,
    node: { marks?: { type: string }[] },
    parent?: { type?: string },
  ) => string;
  parse: (markdown: string) => Json;
  serialize: (doc: Json | Json[]) => string;
}

/** A node of the editor's document, as JSON. */
interface Json {
  type?: string;
  content?: Json[];
  text?: string;
  marks?: unknown[];
}

const codeTypes = new Set(['code', 'codeBlock']);

/**
 * Markdown in and out, as the message stores it (ADR 0003: Markdown is
 * what is sent and kept). The manager escapes every character that could
 * format and every HTML character; a chat message escapes only what would
 * change how it reads (escapeText), so what a person wrote stays readable
 * in the stored Markdown, for people and for agents.
 */
export const MessageMarkdown = Markdown.extend({
  onBeforeCreate(event) {
    this.parent?.(event);
    const manager = this.editor.markdown as unknown as Manager | undefined;
    if (!manager) return;
    manager.encodeTextForMarkdown = (text, node, parent) =>
      codeTypes.has(parent?.type ?? '') || node.marks?.some((m) => codeTypes.has(m.type))
        ? text
        : escapeText(text);
    const parse = manager.parse.bind(manager);
    const serialize = manager.serialize.bind(manager);
    manager.parse = (markdown) => parse(withEmptyLines(markdown));
    manager.serialize = (doc) => messageText(doc, serialize);
  },
});

/**
 * A document as a message's text (lines.ts): a blank line between two
 * blocks, as Markdown has it, one more for each empty paragraph between
 * them, and a line break for a hard break (Shift+Enter) instead of
 * CommonMark's two trailing spaces, which a blank line swallows.
 */
function messageText(doc: Json | Json[], serialize: (doc: Json | Json[]) => string): string {
  if (Array.isArray(doc) || doc.type !== 'doc') return serialize(doc);
  let out = '';
  let empty = 0;
  for (const block of doc.content ?? []) {
    if (block.type === 'paragraph' && !block.content?.length) {
      empty++;
      continue;
    }
    // The manager writes a block of line breaks alone as nothing.
    const text =
      serialize({ type: 'doc', content: [withLineBreaks(block)] }) || '\n'.repeat(breaks(block));
    if (out !== '') out += '\n'.repeat(empty + 2);
    out += block.type === 'paragraph' ? escapeLineStarts(text) : unpadded(block, text);
    empty = 0;
  }
  return messageLines(out);
}

/** A paragraph line that Markdown would read as the start of another
 * block: a heading, a quote, a list item, or a setext underline or rule
 * (a run of `=` or `-`). `*` is escaped as text already (escapeText). */
const blockLine = /^( {0,3})(#{1,6}(?=\s|$)|>|[-+](?=\s|$)|[=-]+\s*$|\d{1,9}[.)](?=\s|$))/;

/** The paragraph's text with each line that would start another block
 * escaped, so that it reads as the text it is. */
function escapeLineStarts(text: string): string {
  return text
    .split('\n')
    .map((line) =>
      line.replace(blockLine, (_, indent: string, start: string) =>
        /^\d/.test(start)
          ? `${indent}${start.slice(0, -1)}\\${start.slice(-1)}`
          : `${indent}\\${start}`,
      ),
    )
    .join('\n');
}

/** How many hard breaks the node holds. */
function breaks(node: Json): number {
  if (node.type === 'hardBreak') return 1;
  return (node.content ?? []).reduce((n, child) => n + breaks(child), 0);
}

/** The node with each hard break as a line break in its text. */
function withLineBreaks(node: Json): Json {
  if (node.type === 'hardBreak')
    return { type: 'text', text: '\n', ...(node.marks && { marks: node.marks }) };
  return node.content ? { ...node, content: node.content.map(withLineBreaks) } : node;
}

/** A link the editor shows; one whose text is its address is written as
 * the bare address, which a message shows as a link too. */
export const MessageLink = Link.extend({
  renderMarkdown(node, helpers, context) {
    const href = String(node.attrs?.href ?? '');
    const text = (context.meta as { markText?: string } | undefined)?.markText;
    const children = helpers.renderChildren(node);
    if (text === href) return children;
    const title = node.attrs?.title ? ` "${String(node.attrs.title)}"` : '';
    return `[${children}](${href}${title})`;
  },
}).configure({ autolink: false, linkOnPaste: true, markdownLinks: true, openOnClick: false });

/** The editor's text as the Markdown to send (messageText). */
export function markdownOf(editor: Editor): string {
  return editor.getMarkdown();
}

/** A block's text without the blank lines the table serializer puts
 * around a table, which would read as empty lines between the blocks. */
const unpadded = (block: Json, text: string) =>
  block.type === 'table' ? text.replace(/^\n+|\n+$/g, '') : text;
