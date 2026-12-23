// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import { useEffect } from 'react';

import { standingOf } from '../together';
import { pointOut, showComments } from './marks';
import { useDocumentComments } from './queries';

/** Keeps the marks of an open editor to the document's comments, and
 * brings the words of the comment the reader looks at into view. */
export function useCommentMarks(
  editor: Editor,
  document: { id: string; channelId: string },
  current: string | undefined,
) {
  const { data, refetch } = useDocumentComments(document);
  useEffect(() => {
    if (!data || editor.isDestroyed) return;
    // Read before the last edits came in here: once more, they are fewer
    // than one answer apart.
    if (data.version < standingOf(editor.state).version) void refetch();
    else editor.view.dispatch(showComments(editor.state, data));
  }, [editor, data, refetch]);
  useEffect(() => {
    if (editor.isDestroyed) return;
    editor.view.dispatch(pointOut(editor.state, current));
    if (current === undefined) return;
    const words = editor.view.dom.querySelector(`[data-comment="${CSS.escape(current)}"]`);
    words?.scrollIntoView({ block: 'center' });
  }, [editor, current, data]);
}
