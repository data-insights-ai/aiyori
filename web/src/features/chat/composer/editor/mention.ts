// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { mergeAttributes, Node } from '@tiptap/core';

/** A mention's token in a message's Markdown (mentionText.ts): `<@id>`,
 * `<@group:id>`, `<@channel>` or `<@here>`. */
const token = /^<@((?:group:)?[0-9a-fA-F-]{36}|channel|here)>/;

interface MentionOptions {
  /** The name a token's id reads as (`@` and a person's name, a group's
   * handle, `channel`); undefined for someone unknown, whose token stays
   * text. */
  nameOf: (id: string) => string | undefined;
}

/**
 * A mention in the editor: shown as `@Name`, one piece the caret steps
 * over and Backspace removes whole, and written as its token, so a renamed
 * person or a name like another's never changes whom it reaches. The
 * mention list inserts it (completion.ts); Markdown with tokens, a draft
 * or a message to edit, reads its tokens as mentions.
 */
export const Mention = Node.create<MentionOptions>({
  name: 'mention',
  group: 'inline',
  inline: true,
  atom: true,
  selectable: false,

  addOptions() {
    return { nameOf: () => undefined };
  },

  addAttributes() {
    return {
      id: { default: '' },
      name: { default: '' },
    };
  },

  parseHTML() {
    return [
      {
        tag: 'span[data-mention]',
        getAttrs: (el) => ({ id: el.getAttribute('data-mention'), name: el.textContent.slice(1) }),
      },
    ];
  },

  renderHTML({ node, HTMLAttributes }) {
    return [
      'span',
      mergeAttributes(HTMLAttributes, { 'data-mention': String(node.attrs.id), class: 'mention' }),
      `@${String(node.attrs.name)}`,
    ];
  },

  renderText({ node }) {
    return `@${String(node.attrs.name)}`;
  },

  markdownTokenizer: {
    name: 'mention',
    level: 'inline',
    start: (src) => src.indexOf('<@'),
    tokenize: (src) => {
      const match = token.exec(src);
      return match?.[1] ? { type: 'mention', raw: match[0], id: match[1] } : undefined;
    },
  },

  parseMarkdown(t) {
    const id = String(t.id);
    const name = this.options.nameOf(id);
    return name === undefined
      ? { type: 'text', text: t.raw ?? '' }
      : { type: 'mention', attrs: { id, name } };
  },

  renderMarkdown(node) {
    return `<@${String(node.attrs?.id ?? '')}>`;
  },
});
