// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import { useEffect } from 'react';

import { usePlaced } from '../together';
import { pointOut, showComments } from './marks';
import { useDocumentComments } from './queries';

/** Keeps the marks of an open editor to the document's comments, and
 * brings the words of the comment the reader looks at into view. */
export function useCommentMarks(
  editor: Editor,
  document: { id: string; channelId: string },
  current: string | undefined,
) {
  const comments = useDocumentComments(document);
  const { data } = comments;
  usePlaced(editor, comments, showComments);
  useEffect(() => {
    if (editor.isDestroyed) return;
    editor.view.dispatch(pointOut(editor.state, current));
    if (current === undefined) return;
    const words = editor.view.dom.querySelector(`[data-comment="${CSS.escape(current)}"]`);
    words?.scrollIntoView({ block: 'center' });
  }, [editor, current, data]);
}
