// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import { useEffect } from 'react';

import { standingOf } from '../together';
import { pointOut, showComments } from './marks';
import type { OpenDocument, OpenState } from '../encrypted';
import { useDocumentComments } from './queries';
import { useSealedComments } from './sealed';

/** Keeps the marks of an open editor to the document's comments, and
 * brings the words of the comment the reader looks at into view. */
export function useCommentMarks(
  editor: Editor,
  {
    document,
    opened,
  }: {
    document: { id: string; channelId: string };
    /** A sealed one as this device has it open. */
    opened?: { open: OpenDocument; state: OpenState } | undefined;
  },
  current: string | undefined,
) {
  const plain = useDocumentComments(opened ? undefined : document);
  const sealed = useSealedComments(opened);
  const { refetch } = plain;
  const data = opened ? sealed : plain.data;
  const there = data?.items.some((c) => c.messageId === current && c.range !== undefined);
  useEffect(() => {
    if (!data || editor.isDestroyed) return;
    // Read before the last edits came in here: once more, they are fewer
    // than one answer apart.
    if (!opened && data.version < standingOf(editor.state).version) void refetch();
    else editor.view.dispatch(showComments(editor.state, data));
  }, [editor, data, refetch, opened]);
  useEffect(() => {
    if (editor.isDestroyed) return;
    editor.view.dispatch(pointOut(editor.state, current));
    if (current === undefined) return;
    const words = editor.view.dom.querySelector(`[data-comment="${CSS.escape(current)}"]`);
    words?.scrollIntoView({ block: 'center' });
  }, [editor, current, there]);
}
