// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Extension } from '@tiptap/core';
import { history, redo, undo } from '@tiptap/pm/history';
import type { Command } from '@tiptap/pm/state';

declare module '@tiptap/core' {
  interface Commands<ReturnType> {
    documentUndo: {
      undoOwn: () => ReturnType;
      redoOwn: () => ReturnType;
    };
  }
}

/** The history may remember a selection in text that someone else took
 * away, and throws then: that step cannot be undone. */
const safely =
  (command: Command): Command =>
  (state, dispatch, view) => {
    try {
      return command(state, dispatch, view);
    } catch (error) {
      if (error instanceof RangeError) return false;
      throw error;
    }
  };

const own = { undo: safely(undo), redo: safely(redo) };

/** Undoes and redoes this person's edits, never another's: theirs come in
 * outside the history (together/state.ts). */
export const DocumentUndo = Extension.create({
  name: 'documentUndo',
  addProseMirrorPlugins: () => [history()],
  addCommands: () => ({
    undoOwn:
      () =>
      ({ state, dispatch, view }) =>
        own.undo(state, dispatch, view),
    redoOwn:
      () =>
      ({ state, dispatch, view }) =>
        own.redo(state, dispatch, view),
  }),
  addKeyboardShortcuts() {
    const undoes = () => this.editor.commands.undoOwn();
    const redoes = () => this.editor.commands.redoOwn();
    return { 'Mod-z': undoes, 'Shift-Mod-z': redoes, 'Mod-y': redoes };
  },
});
