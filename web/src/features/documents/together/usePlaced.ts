// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import type { EditorState, Transaction } from '@tiptap/pm/state';
import { useEffect } from 'react';

import { standingOf } from './state';

/** Shows in an open editor what the server lists by its places in the
 * text at a version (comments, edits of automation), or what this device
 * places itself, which has no `refetch`. */
export function usePlaced<L extends { version: number }>(
  editor: Editor,
  { data, refetch }: { data: L | undefined; refetch?: () => unknown },
  show: (state: EditorState, listed: L) => Transaction,
) {
  useEffect(() => {
    if (!data || editor.isDestroyed) return;
    // Read before the last edits came in here: once more, they are fewer
    // than one answer apart.
    if (refetch && data.version < standingOf(editor.state).version) void refetch();
    else editor.view.dispatch(show(editor.state, data));
  }, [editor, data, refetch, show]);
}
