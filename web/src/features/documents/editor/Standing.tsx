// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeAction, NoticeTitle } from '@data-insights-ai/ui';
import type { Editor } from '@tiptap/core';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { Standing as Kind } from '../together';
import { unsent } from './useDocumentEditor';

/** Whether everything is saved, in a word; nothing once the writing ended
 * (Ended says it). */
export function Standing({ standing }: { standing: Kind }) {
  const { t } = useTranslation();
  // Told aloud only when saving stops and when it is through again, not
  // after each word.
  const [told, setTold] = useState<Kind>();
  if (standing === 'offline' && told !== 'offline') setTold('offline');
  if (standing === 'saved' && told === 'offline') setTold('saved');
  return (
    <>
      {(standing === 'saved' || standing === 'saving' || standing === 'offline') && (
        <span className="hint">{t(`documents.standing.${standing}`)}</span>
      )}
      <span className="sr-only" role="status">
        {told === undefined ? '' : t(`documents.standing.${told}`)}
      </span>
    </>
  );
}

/** Why the writing ended, and how to go on without losing what is not
 * saved. */
export function Ended({
  standing,
  editor,
  onStartAgain,
}: {
  standing: Kind;
  editor: Editor;
  onStartAgain: () => void;
}) {
  const { t } = useTranslation();
  if (standing === 'saved' || standing === 'saving' || standing === 'offline') return null;
  const loses = unsent(editor);
  return (
    <Notice variant="line" tone={standing === 'outdated' ? 'neutral' : 'danger'}>
      <NoticeTitle>{t(`documents.standing.${standing}`)}</NoticeTitle>
      <NoticeAction>
        {loses && standing !== 'outdated' && (
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              void navigator.clipboard.writeText(editor.getText({ blockSeparator: '\n' }));
            }}
          >
            {t('documents.standing.copy')}
          </Button>
        )}
        {standing === 'outdated' && (
          <Button
            variant="secondary"
            size="sm"
            onClick={() => {
              window.location.reload();
            }}
          >
            {t('ui.reload')}
          </Button>
        )}
        {(standing === 'behind' || standing === 'refused') && (
          <Button variant="secondary" size="sm" onClick={onStartAgain}>
            {t('documents.standing.startAgain')}
          </Button>
        )}
      </NoticeAction>
    </Notice>
  );
}
