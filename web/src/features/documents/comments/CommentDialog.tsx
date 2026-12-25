// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import { useEditorState } from '@tiptap/react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { FormDialog } from '../../../ui/page/dialogs';
import { MentionField } from '../../chat/composer';
import { useNamedMentions } from '../../chat/markdown';
import type { OpenDocument } from '../encrypted';
import { asked, askedOfServer } from './marks';
import { useComment } from './queries';

/** Writes a comment on the words marked in the text (askComment), which
 * stay marked while others edit. */
export function CommentDialog({
  editor,
  document,
  open,
  onDone,
  onClose,
}: {
  editor: Editor;
  document: { id: string; channelId: string };
  /** A sealed one as this device has it open. */
  open: OpenDocument | undefined;
  /** The comment was posted, as this message. */
  onDone: (messageId: string) => void;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const named = useNamedMentions();
  const [text, setText] = useState('');
  const [unsaved, setUnsaved] = useState(false);
  const comment = useComment(document, open);
  const words = useEditorState({ editor, selector: ({ editor: e }) => asked(e.state)?.words });
  return (
    <FormDialog
      title={t('documents.comments.new')}
      submitLabel={t('documents.comments.post')}
      pending={comment.isPending}
      canSubmit={text.trim() !== '' && words !== undefined}
      onSubmit={() => {
        const at = askedOfServer(editor.state);
        setUnsaved(!at);
        if (!at) return;
        comment.mutate(
          { markdown: text, ...at },
          {
            onSuccess: (messageId) => {
              onDone(messageId);
            },
          },
        );
      }}
      onClose={onClose}
    >
      {words === undefined ? (
        <p className="hint">{t('documents.comments.nothing')}</p>
      ) : (
        <blockquote className="comment-words">{named(words)}</blockquote>
      )}
      <MentionField
        id={`${id}-text`}
        channelId={document.channelId}
        label={t('documents.comments.text')}
        value={text}
        rows={3}
        onChange={setText}
      />
      {unsaved && (
        <p className="hint" role="alert">
          {t('documents.comments.unsaved')}
        </p>
      )}
      <ErrorText error={comment.error} forbidden={t('chat.mention.refused')} />
    </FormDialog>
  );
}
