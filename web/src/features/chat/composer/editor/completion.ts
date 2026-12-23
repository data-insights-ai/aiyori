// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type Content, type Editor, Extension } from '@tiptap/core';
import { Plugin } from '@tiptap/pm/state';

/** The text the caret is in, for a completion list: its block's text up
 * to the caret, which block that is, and how to write over the end of it. */
export interface CaretText {
  before: string;
  /** Which block it is, the same while others write before it: a
   * dismissed list stays closed for its word, and opens again in another
   * block. */
  block: number;
  /** Writes content over the last `length` characters before the caret,
   * which ends up behind it. */
  replace: (length: number, content: Content) => void;
}

interface CompletionOptions {
  /** Tells where the caret is after each change: undefined while the
   * editor has no focus or a range is selected. typed says the text
   * changed, which starts a list at its first entry. */
  onCaret: (caret: CaretText | undefined, typed: boolean) => void;
  /** Handles a key before the editor does (an open list, sending); true
   * when it took it. */
  onKey: (event: KeyboardEvent) => boolean;
}

/** The block the caret was in last: where it starts now, and its number. */
interface Blocks {
  start: number;
  id: number;
}

/** Reads the text before the caret in its block; a mention counts as one
 * character that is no space. */
function caretText(editor: Editor, blocks: Blocks): CaretText | undefined {
  const { selection } = editor.state;
  if (!editor.isFocused || !selection.empty) return undefined;
  const { $from } = selection;
  const start = $from.start();
  if (start !== blocks.start) {
    blocks.start = start;
    blocks.id += 1;
  }
  return {
    before: editor.state.doc.textBetween(start, $from.pos, '\n', '￼'),
    block: blocks.id,
    replace: (length, content) => {
      const to = editor.state.selection.from;
      editor
        .chain()
        .focus()
        .insertContentAt({ from: to - length, to }, content)
        .run();
    },
  };
}

/**
 * The completion lists of a message field as an editor extension: `@`
 * mentions, `/` commands and `:` emoji. It tells the field where the
 * caret is after every change and lets an open list take its keys before
 * the editor does (arrows, Enter, Tab, Escape), and the field after them
 * (sending on Enter).
 */
export const Completion = Extension.create<CompletionOptions, Blocks>({
  name: 'completion',
  // Before the editor's own keys (Enter splits a block).
  priority: 1000,

  addOptions() {
    return { onCaret: () => undefined, onKey: () => false };
  },

  addStorage: () => ({ start: -1, id: 0 }),

  onTransaction({ transaction }) {
    if (transaction.docChanged && this.storage.start >= 0)
      this.storage.start = transaction.mapping.map(this.storage.start, -1);
  },
  onSelectionUpdate() {
    this.options.onCaret(caretText(this.editor, this.storage), false);
  },
  onUpdate({ transaction }) {
    // What someone else wrote is not in this person's undo history.
    const typed = transaction.getMeta('addToHistory') !== false;
    this.options.onCaret(caretText(this.editor, this.storage), typed);
  },
  onFocus() {
    this.options.onCaret(caretText(this.editor, this.storage), false);
  },
  onBlur() {
    this.options.onCaret(undefined, false);
  },

  addProseMirrorPlugins() {
    const options = this.options;
    return [
      new Plugin({
        props: {
          handleKeyDown: (_view, event) => options.onKey(event),
        },
      }),
    ];
  },
});
