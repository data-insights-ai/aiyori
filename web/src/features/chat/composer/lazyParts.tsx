// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import { type ComponentProps, type CSSProperties, Suspense } from 'react';

import { loadable } from '../../../ui/loadable';
import './composer.css';

type Field = typeof import('./completion').MentionField;

// The message field's editor (Tiptap on ProseMirror, with Markdown in and
// out, and its format bar) is a chunk about a third the size of the rest of
// the app, so the first page does not wait for it.
const editor = loadable<ComponentProps<Field>>(() =>
  import('./completion').then((f) => f.MentionField),
);

/** Loads the message field's editor ahead of its first field. */
export const loadEditor = editor.load;

/** The message field; until its chunk is there, an empty box of its
 * height holds its place. */
export function MentionField(props: ComponentProps<Field>) {
  return (
    <Suspense
      fallback={
        <div
          className="mention-field di-field"
          style={{ '--message-rows': props.rows } as CSSProperties}
        >
          <div className="di-control message-editor" aria-busy="true" />
        </div>
      }
    >
      <editor.Lazy {...props} />
    </Suspense>
  );
}

/** The blocks in which Enter goes on writing, as in Slack: the next item
 * of a list (an empty one ends the list), the next line of code. */
const writingBlocks = new Set(['listItem', 'taskItem', 'codeBlock']);

/** Whether the caret is in a list or in code, where a plain Enter is the
 * editor's and does not send; Ctrl+Enter still does. It lives beside the
 * field's loader, not in the editor's chunk, as the keys that ask it are
 * on the first load. */
export function writingOn(editor: Editor | undefined): boolean {
  if (!editor || editor.isDestroyed) return false;
  const { $from } = editor.state.selection;
  for (let depth = $from.depth; depth > 0; depth--)
    if (writingBlocks.has($from.node(depth).type.name)) return true;
  return false;
}
