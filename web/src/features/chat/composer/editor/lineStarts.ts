// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Extension } from '@tiptap/core';
import { closeHistory } from '@tiptap/pm/history';
import { type EditorState, Plugin, PluginKey, type Transaction } from '@tiptap/pm/state';
import type { EditorView } from '@tiptap/pm/view';

/**
 * Lines in the message field, as a chat writes them: Enter that does not
 * send (on a touch screen, or at a desk that sends with Ctrl+Enter) adds a
 * line, as Shift+Enter does, not a paragraph; in a list it makes the next
 * item and in a quote or code it does what it does there. A block typed
 * at the start of such a line (`- `, `1. `, `# `, `> `, `---`, a code
 * fence) begins there: the line becomes a paragraph of its own, and the
 * extensions' input rules, which look from a paragraph's start, take it.
 */
export const LineStarts = Extension.create({
  name: 'lineStarts',
  addKeyboardShortcuts() {
    return {
      Enter: () => {
        const { $from } = this.editor.state.selection;
        if ($from.parent.type.name !== 'paragraph' || $from.depth !== 1) return false;
        return this.editor.commands.setHardBreak();
      },
    };
  },
  addProseMirrorPlugins() {
    return [
      new Plugin({ key: new PluginKey('lineStarts'), props: { handleTextInput: blockAtLine } }),
    ];
  },
});

/** What an input rule keeps to undo itself (Tiptap's `undoInputRule`,
 * which Backspace runs right after it). */
interface Undoable {
  transform: Transaction;
  from: number;
  to: number;
  text: string;
}

/**
 * Typing at the start of a line after a hard break: the paragraph is
 * split at the break, and the extensions' input rules are given the input
 * there, at a paragraph's start; Tiptap's own rules decide. When one
 * takes it, the split and the block it makes are one change, which one
 * Mod+Z, or Backspace right after it, takes back to the line as typed.
 * When none does, nothing changed and the input goes in as usual.
 */
function blockAtLine(view: EditorView, from: number, to: number, text: string): boolean {
  if (view.composing || from !== to) return false;
  const { state } = view;
  const breakAt = lineBreakBefore(state, from);
  if (breakAt === undefined) return false;
  // The break goes, and the paragraph splits where it was: one position
  // less for the break, two more for the new paragraph's edges.
  const split = state.tr.delete(breakAt, breakAt + 1).split(breakAt);
  // A plugin may change the split as it applies; the rules would then
  // read another document than the steps below build.
  const splitState = state.apply(split);
  if (!splitState.doc.eq(split.doc)) return false;
  const rule = ruleOn(view, splitState, from + 1, text);
  if (!rule) return false;
  const tr = state.tr;
  for (const step of [split, ...rule.trs].flatMap((t) => t.steps))
    if (tr.maybeStep(step).failed) return false;
  tr.setSelection(rule.selection.getBookmark().resolve(tr.doc));
  closeHistory(tr);
  tr.setMeta('inputRule', true);
  // Undoable as one, as Tiptap's own rule is, when it keeps itself so.
  if (rule.undoable) tr.setMeta(rule.plugin, { transform: tr, from, to, text } satisfies Undoable);
  view.dispatch(tr);
  return true;
}

/** Where the hard break before `at` in its top-level paragraph is, if
 * there is one. */
function lineBreakBefore(state: EditorState, at: number): number | undefined {
  const $at = state.doc.resolve(at);
  if ($at.parent.type.name !== 'paragraph' || $at.depth !== 1) return undefined;
  let breakAt: number | undefined;
  state.doc.nodesBetween($at.start(), at, (node, pos) => {
    if (node.type.name === 'hardBreak') breakAt = pos;
  });
  return breakAt;
}

/**
 * The input rule that takes `text` at `at` in `split`, and what it
 * does there (the typed text, then the block), without doing it: the
 * rules read the view's state and dispatch to it, so for the call the
 * view holds the split state and keeps what is dispatched. A rule that
 * throws counts as none, and the input is typed as usual.
 */
function ruleOn(view: EditorView, split: EditorState, at: number, text: string) {
  const own = view.state;
  const ownDispatch = Object.getOwnPropertyDescriptor(view, 'dispatch');
  const target = view as { state: EditorState; dispatch: (tr: Transaction) => void };
  let taken: Transaction[] = [];
  target.dispatch = (tr) => {
    taken.push(tr);
    target.state = target.state.apply(tr);
  };
  try {
    for (const plugin of split.plugins) {
      if (!plugin.spec.isInputRules) continue;
      taken = [];
      target.state = split;
      plugin.props.handleTextInput?.call(plugin, view, at, at, text, () => split.tr);
      const last = taken.at(-1);
      if (last?.getMeta('inputRule'))
        return {
          plugin,
          trs: taken,
          selection: last.selection,
          undoable: last.getMeta(plugin) !== undefined,
        };
    }
    return undefined;
  } catch {
    return undefined;
  } finally {
    target.state = own;
    if (ownDispatch) Object.defineProperty(view, 'dispatch', ownDispatch);
    else Reflect.deleteProperty(target, 'dispatch');
  }
}
