// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Extension, type Extensions } from '@tiptap/core';
import { Table, TableKit } from '@tiptap/extension-table';
import { Placeholder } from '@tiptap/extensions';
import { Plugin } from '@tiptap/pm/state';

import { type CaretText, Completion } from '../../chat/composer/editor';
import { acceptedSlice, takes } from '../accepted';
import { editMarks } from '../automation';
import { commentMarks } from '../comments';
import { shownLiveBlock } from '../live';
import { DocumentMention, documentNodes, LiveBlock } from '../schema';
import { carets, fromServer, ownEditsOnly, together } from '../together';
import { reachedByKey, written } from './formats';
import { foundBlock } from './found';
import { DocumentUndo } from './undo';

/** The text the editor starts from: a version and the document there. */
export interface Start {
  version: number;
  content: Record<string, unknown>;
}

export interface EditorHooks {
  start: Start;
  /** The conversation the document belongs to. */
  channelId: string;
  placeholder: () => string;
  /** The name an account id reads as. */
  nameOf: (id: string) => string;
  onCaret: (at: CaretText | undefined, typed: boolean) => void;
  /** A key first, for an open list; true when it took it. */
  onKey: (event: KeyboardEvent) => boolean;
  /** Mod+K: asks for a link's address. */
  onLink: () => void;
  /** A click on words that have a comment. */
  onComment: (messageId: string) => void;
}

/** Every mention on screen, to write its name anew once names are known. */
const shownMentions = new WeakMap<object, Set<{ id: string; dom: HTMLElement }>>();

/** A mention with the reader's name for it. */
const NamedMention = (nameOf: (id: string) => string) =>
  DocumentMention.extend({
    renderText: ({ node }) => `@${nameOf(String(node.attrs.id))}`,
    addNodeView() {
      const { editor } = this;
      return ({ node }) => {
        const dom = document.createElement('span');
        dom.className = 'mention';
        const shown = { id: String(node.attrs.id), dom };
        dom.dataset.mention = shown.id;
        dom.textContent = `@${nameOf(shown.id)}`;
        const all = shownMentions.get(editor) ?? new Set();
        shownMentions.set(editor, all.add(shown));
        return { dom, destroy: () => void all.delete(shown) };
      };
    },
  });

/** Writes the names of an editor's mentions as they read now. */
export function renameMentions(editor: object, nameOf: (id: string) => string) {
  for (const { id, dom } of shownMentions.get(editor) ?? []) dom.textContent = `@${nameOf(id)}`;
}

/** A table whose shape only the person who edits it mends (ownEditsOnly),
 * and which scrolls by itself when it is wider than the text. */
const SharedTable = Table.extend({
  addProseMirrorPlugins() {
    return [...(this.parent?.() ?? []).map(ownEditsOnly), reachedByKey()];
  },
});

/** The document's nodes, those with a part of their own on screen replaced. */
function nodes(channelId: string, nameOf: (id: string) => string): Extensions {
  return documentNodes.flatMap((e) => {
    if (e.name === DocumentMention.name) return [NamedMention(nameOf)];
    if (e.name === LiveBlock.name) return [shownLiveBlock(channelId)];
    if (e.name === TableKit.name) return [TableKit.configure({ table: false }), SharedTable];
    return [e];
  });
}

/** What shows a document's text to read. */
export const readingExtensions = (channelId: string, nameOf: (id: string) => string): Extensions =>
  nodes(channelId, nameOf);

/** What makes the editor one of several on the same document. */
export function documentExtensions(hooks: EditorHooks): Extensions {
  const own = nodes(hooks.channelId, hooks.nameOf);
  return [
    ...own,
    written(own),
    DocumentUndo,
    Placeholder.configure({ placeholder: hooks.placeholder }),
    Completion.configure({ onCaret: hooks.onCaret, onKey: hooks.onKey }),
    Extension.create({
      name: 'together',
      addProseMirrorPlugins() {
        const { version, content } = hooks.start;
        return [
          together({ version, confirmed: this.editor.schema.nodeFromJSON(content) }),
          carets(hooks.nameOf),
          commentMarks(hooks.onComment),
          editMarks(),
          foundBlock(),
          new Plugin({
            props: { transformPasted: acceptedSlice, handleClick: opensLinks },
            // The server refuses the edit, and with it all that is
            // written after.
            filterTransaction: (tr, state) =>
              !tr.docChanged || fromServer(tr) || takes(tr.doc) || !takes(state.doc),
          }),
        ];
      },
      addKeyboardShortcuts: () => ({
        'Mod-k': () => {
          hooks.onLink();
          return true;
        },
      }),
    }),
  ];
}

/** Opens the link that was clicked with Ctrl or Cmd while writing; a plain
 * click puts the caret there. Who only reads clicks a link as anywhere. */
const opensLinks: NonNullable<Plugin['props']['handleClick']> = (view, _pos, event) => {
  if (!view.editable || (!event.metaKey && !event.ctrlKey)) return false;
  const link = (event.target as HTMLElement | null)?.closest('a[href]');
  if (!(link instanceof HTMLAnchorElement)) return false;
  event.preventDefault();
  window.open(link.href, '_blank', 'noopener,noreferrer');
  return true;
};
