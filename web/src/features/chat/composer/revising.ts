// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import type { Transaction } from '@tiptap/pm/state';

import type { Insertion } from '../../slots';

/** Replacing the text as one step the person can undo, and
 * writing a piece of it as it comes (dictation), in the editor once it
 * is there (else the text alone, as it was at the last render). */
export function revising(
  editor: Editor | undefined,
  setText: (text: string) => void,
  late: { text: string },
) {
  return {
    insertion: () => insertionIn(editor, () => late.text, setText),
    revise: (markdown: string) => {
      if (!editor || editor.isDestroyed) {
        setText(markdown);
        return;
      }
      editor.chain().reviseText(markdown).focus('end').run();
    },
  };
}

/** A piece of text at the caret that each `set` replaces: its ends follow
 * every change of the editor's document, its own and the person's
 * typing, so it stays where it began. It stands apart from the text
 * before it by a space. Before the editor is there it goes at the end. */
function insertionIn(
  editor: Editor | undefined,
  text: () => string,
  setText: (text: string) => void,
): Insertion {
  if (!editor || editor.isDestroyed) {
    const before = text();
    const gap = before === '' || /\s$/.test(before) ? '' : ' ';
    return {
      set: (words) => {
        setText(before + (words === '' ? '' : gap + words));
      },
      end: () => undefined,
    };
  }
  let { from, to } = editor.state.selection;
  const follow = ({ transaction }: { transaction: Transaction }) => {
    from = transaction.mapping.map(from, -1);
    to = transaction.mapping.map(to, 1);
  };
  editor.on('transaction', follow);
  const gap = from > 1 && !/^\s?$/.test(editor.state.doc.textBetween(from - 1, from)) ? ' ' : '';
  return {
    set: (words) => {
      if (editor.isDestroyed) return;
      const piece = words === '' ? '' : gap + words;
      editor
        .chain()
        .command(({ tr }) => {
          tr.insertText(piece, from, to);
          return true;
        })
        .run();
    },
    end: () => {
      editor.off('transaction', follow);
    },
  };
}
