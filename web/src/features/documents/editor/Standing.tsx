// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeAction, NoticeTitle, toast } from '@data-insights-ai/ui';
import type { Editor } from '@tiptap/core';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import type { Standing as Kind } from '../together';
import type { useAsNew } from './useAsNew';
import { unsent } from './useDocumentEditor';

/** Whether what is written is sent, now or once it can be. */
const goesOn = (standing: Kind) =>
  standing === 'saved' || standing === 'saving' || standing === 'offline' || standing === 'held';

/** Whether everything is saved, in a word; nothing once the writing ended
 * (Ended says it). */
export function Standing({ standing }: { standing: Kind }) {
  const { t } = useTranslation();
  // Told aloud only when saving stops and when it is through again, not
  // after each word.
  const [told, setTold] = useState<Kind>();
  const waits = standing === 'offline' || standing === 'held';
  if (waits && told !== standing) setTold(standing);
  if (standing === 'saved' && told !== undefined && told !== 'saved') setTold('saved');
  return (
    <>
      {goesOn(standing) && <span className="hint">{t(`documents.standing.${standing}`)}</span>}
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
  asNew,
}: {
  standing: Kind;
  editor: Editor;
  onStartAgain: () => void;
  /** Saves the text as a new document, for whoever may. */
  asNew: ReturnType<typeof useAsNew> | undefined;
}) {
  const { t } = useTranslation();
  if (goesOn(standing)) return null;
  const loses = unsent(editor);
  return (
    <>
      <Notice variant="line" tone={standing === 'outdated' ? 'neutral' : 'danger'}>
        <NoticeTitle>{t(`documents.standing.${standing}`)}</NoticeTitle>
        <NoticeAction>
          {loses && standing === 'behind' && asNew && (
            <Button
              variant="secondary"
              size="sm"
              disabled={asNew.isPending}
              onClick={() => {
                asNew.mutate();
              }}
            >
              {t('documents.standing.asNew')}
            </Button>
          )}
          {loses && standing !== 'outdated' && (
            <Button
              variant="secondary"
              size="sm"
              onClick={() => {
                navigator.clipboard.writeText(editor.getText({ blockSeparator: '\n' })).then(
                  () => {
                    toast({ title: t('documents.standing.copied') });
                  },
                  () => {
                    toast({ title: t('documents.standing.notCopied') });
                  },
                );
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
      <ErrorText error={asNew?.error ?? null} />
    </>
  );
}
