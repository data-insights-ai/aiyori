// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { type ChainedCommands, type Extensions, Extension, InputRule } from '@tiptap/core';
import { MarkdownManager } from '@tiptap/markdown';
import { Fragment, Slice } from '@tiptap/pm/model';
import { AllSelection, Plugin, TextSelection } from '@tiptap/pm/state';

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
      const { schema } = this.editor;
      const markdown = new MarkdownManager({ extensions: nodes });
      return [
        new Plugin({
          props: {
            // Null leaves the text to ProseMirror, a paragraph a line.
            clipboardTextParser: (text, _context, plain) => {
              if (plain) return null as unknown as Slice;
              const doc = schema.nodeFromJSON(markdown.parse(text));
              return Slice.maxOpen(Fragment.from(doc.content));
            },
          },
        }),
      ];
    },
  });
