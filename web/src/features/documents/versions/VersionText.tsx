// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { EditorContent, useEditor } from '@tiptap/react';
import { useEffect, useState } from 'react';

import { useMentionNames } from '../../chat/composer/completion';
import { useNames } from '../../people/directory';
import { readingExtensions, renameMentions } from '../editor';

/** A version's text as the document shows it, to read. */
export function VersionText({
  channelId,
  content,
  label,
}: {
  /** The conversation of its document. */
  channelId: string;
  content: Record<string, unknown>;
  label: string;
}) {
  const nameOf = useNames();
  const mentionName = useMentionNames();
  const mentioned = (id: string) => mentionName(id) ?? nameOf(id);
  const [extensions] = useState(() => readingExtensions(channelId, mentioned));
  const editor = useEditor({
    extensions,
    content,
    editable: false,
    // The base rules come from editor.css: the CSP refuses inline <style>.
    injectCSS: false,
    editorProps: {
      attributes: {
        class: 'document-text md',
        role: 'article',
        'aria-label': label,
        tabindex: '0',
      },
    },
  });
  // A name may load after the text.
  useEffect(() => {
    renameMentions(editor, mentioned);
  });
  return <EditorContent editor={editor} className="document-page" />;
}
