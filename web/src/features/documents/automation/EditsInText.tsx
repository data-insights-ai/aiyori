// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Editor } from '@tiptap/core';
import { useEditorState } from '@tiptap/react';
import { createPortal } from 'react-dom';
import { useTranslation } from 'react-i18next';

import { ForeignInput } from '../../notify';
import { usePlaced } from '../together';
import { ChangePreview } from './ChangePreview';
import { Decision } from './Decision';
import { showEdits, type Spot, spotsOf } from './marks';
import { type DocumentEdit, type DocumentEditChange, useDocumentEdits } from './queries';
import { UndoEdit } from './UndoEdit';
import { useWriter } from './useWriter';
import './automation.css';

/** What automation suggests and wrote, at its place in the text: a
 * suggestion with its decision, and below written blocks who wrote them
 * and the way back. Who only reads sees both without the buttons. */
export function EditsInText({
  editor,
  documentId,
  channelId,
  writes,
}: {
  editor: Editor;
  documentId: string;
  /** The conversation of the document. */
  channelId: string;
  writes: boolean;
}) {
  usePlaced(editor, useDocumentEdits(documentId), showEdits);
  const spots = useEditorState({
    editor,
    selector: ({ editor: e }) => spotsOf(e.state),
    equalityFn: Object.is,
  });
  const inText = {
    documentId,
    writes,
    onDone: () => {
      // The buttons go, and the focus stays in the text.
      if (!editor.isDestroyed) editor.view.focus();
    },
  };
  return spots.map((s) =>
    createPortal(
      s.change ? (
        <Suggestion {...inText} channelId={channelId} spot={s} change={s.change} />
      ) : (
        <Written {...inText} edit={s.edit} />
      ),
      s.dom,
      s.key,
    ),
  );
}

interface InText {
  documentId: string;
  writes: boolean;
  onDone: () => void;
}

/** One change a suggestion makes; the first carries who suggests it, why
 * it waits and the decision about all of them. */
function Suggestion({
  spot: { key, edit, first },
  change,
  documentId,
  writes,
  channelId,
  onDone,
}: InText & { channelId: string; spot: Spot; change: DocumentEditChange }) {
  const { t } = useTranslation();
  const { writer, line } = useWriter();
  const takes = change.after === undefined ? 'documents.edits.removes' : 'documents.edits.replaces';
  return (
    <section
      className="edit-suggestion"
      aria-label={t('documents.edits.suggestion', { name: writer(edit) })}
    >
      <p className="hint">
        {first ? t('documents.edits.suggests', { by: line(edit) }) : t('documents.edits.alsoPart')}
      </p>
      {change.gone && <p>{t('documents.edits.gone')}</p>}
      {change.before !== undefined && <p className="hint">{t(takes)}</p>}
      {change.after !== undefined && (
        <ChangePreview id={key} text={change.after} channelId={channelId} />
      )}
      {first && <ForeignInput values={edit.foreignInput} />}
      {first && writes && <Decision edit={edit} documentId={documentId} onDone={onDone} />}
    </section>
  );
}

function Written({ edit, documentId, writes, onDone }: InText & { edit: DocumentEdit }) {
  const { t } = useTranslation();
  const { line } = useWriter();
  return (
    <div className="edit-by">
      <span className="hint">{t('documents.edits.written', { by: line(edit) })}</span>
      {writes && <UndoEdit edit={edit} documentId={documentId} onDone={onDone} />}
    </div>
  );
}
