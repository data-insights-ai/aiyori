// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type ChainedCommands, type Extensions, Extension, InputRule } from '@tiptap/core';
import { MarkdownManager } from '@tiptap/markdown';
import { type Schema, Slice } from '@tiptap/pm/model';
import { AllSelection, Plugin, TextSelection } from '@tiptap/pm/state';

import { acceptedSlice, depth, maxDepth } from '../accepted';

/** Puts the selected blocks into a block of the type, or takes them out of
 * it. A selection of the whole document names no block to take out, so it
 * becomes one of all the words first. */
export const toggleWrap = (c: ChainedCommands, type: string, attrs?: Record<string, unknown>) =>
  c
    .command(({ tr }) => {
      if (tr.selection instanceof AllSelection)
        tr.setSelection(
          TextSelection.between(tr.doc.resolve(0), tr.doc.resolve(tr.doc.content.size)),
        );
      return true;
    })
    .toggleWrap(type, attrs);

/** Lets the keyboard scroll a wide table in a text one only reads. While
 * writing the caret does, and a table that took the focus would take it
 * from the text. */
export const reachedByKey = () =>
  new Plugin({
    view: (view) => {
      const update = () => {
        for (const table of view.dom.querySelectorAll('.tableWrapper'))
          if (view.editable) table.removeAttribute('tabindex');
          else table.setAttribute('tabindex', '0');
      };
      update();
      return { update };
    },
  });

/** The longest text read as Markdown: the time it takes grows faster than
 * the text, and the page stands still meanwhile. */
const longest = 32_000;

/** Reads text as Markdown; null for what is no Markdown a document could
 * hold, so that nothing pasted is lost. HTML in it stays text, but for the
 * line break that a table's cell has no other way to write. */
function markdownReader(nodes: Extensions, schema: Schema) {
  const markdown = new MarkdownManager({ extensions: nodes });
  markdown.instance.use({
    tokenizer: {
      html: () => undefined,
      tag: (src) => (/^<br\s*\/?>/i.test(src) ? false : undefined),
    },
  });
  return (text: string): Slice | null => {
    if (text.length > longest) return null;
    try {
      const parsed = schema.nodeFromJSON(markdown.parse(text));
      const doc = parsed.copy(acceptedSlice(new Slice(parsed.content, 0, 0)).content);
      doc.check();
      return depth(doc) > maxDepth ? null : Slice.maxOpen(doc.content);
    } catch {
      return null; // nested too deep to read, or blocks where none may stand
    }
  };
}

/** What one writes and pastes as Markdown, beyond the extensions' own
 * rules: `- [ ] ` makes a task, and plain text pasted is read as Markdown,
 * as in a message (Ctrl+Shift+V pastes it as it is). */
export const written = (nodes: Extensions) =>
  Extension.create({
    name: 'written',
    addKeyboardShortcuts() {
      return {
        // As in a message (MessageKeys).
        'Mod-Shift-x': () => this.editor.commands.toggleStrike(),
        'Mod-Shift-b': () => toggleWrap(this.editor.chain(), 'blockquote').run(),
      };
    },
    addInputRules: () => [
      new InputRule({
        find: /^\[([ x]?)\]\s$/,
        handler: ({ state, range, match, chain }) => {
          // Elsewhere the task item's own rule takes it.
          if (state.doc.resolve(range.from).node(-1).type.name !== 'listItem') return null;
          chain()
            .deleteRange(range)
            .toggleTaskList()
            .updateAttributes('taskItem', { checked: match[1] === 'x' })
            .run();
        },
      }),
    ],
    addProseMirrorPlugins() {
      const read = markdownReader(nodes, this.editor.schema);
      return [
        new Plugin({
          props: {
            // Null leaves the text to ProseMirror, a paragraph a line.
            clipboardTextParser: (text, _context, plain) =>
              (plain ? null : read(text)) as unknown as Slice,
          },
        }),
      ];
    },
  });
