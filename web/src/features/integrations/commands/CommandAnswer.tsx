// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Notice, NoticeAction, NoticeText, NoticeTitle } from '@data-insights-ai/ui';
import { CircleExclamationPoint, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { RateAnswer } from '../../assistant/feedback';
import { Markdown } from '../../chat/markdown';
import type { PrivateCommandAnswer } from './useComposerCommands';
import { useNames } from '../../people/directory';

/** A command's private answer above the composer, and the status line
 * that says it arrived; the line stays in the page so its change is read. */
export function CommandAnswer({
  id,
  answer,
  onDismiss,
}: {
  id: string;
  answer: PrivateCommandAnswer | undefined;
  onDismiss: () => void;
}) {
  return (
    <>
      {answer && <PrivateAnswer id={id} answer={answer} onDismiss={onDismiss} />}
      <PrivateAnswerStatus answer={answer} />
    </>
  );
}

/** A command's answer that only the caller sees, above the composer until
 * dismissed; it is not stored as a message. An assistant's names it, is
 * busy while its text streams in, and says why it gave none (`problem`,
 * `empty` when there was nothing to read). */
function PrivateAnswer({
  id,
  answer,
  onDismiss,
}: {
  id: string;
  answer: PrivateCommandAnswer;
  onDismiss: () => void;
}) {
  const { t } = useTranslation();
  const { by, title } = useAnswerTitle(answer);
  return (
    <Notice variant="line" aria-busy={answer.writing === true}>
      <NoticeText>
        <NoticeTitle>{title}</NoticeTitle>
        {answer.markdown !== '' && <Markdown id={id} text={answer.markdown} />}
        {answer.writing === true && <p>{t('chat.answer.writing', { name: by ?? '' })}</p>}
        {answer.gone === true && <p>{t('chat.composer.answerGone')}</p>}
        {answer.answerId !== undefined &&
          answer.writing === false &&
          answer.problem === undefined && (
            <RateAnswer answerId={answer.answerId} author={by ?? ''} />
          )}
        {answer.problem !== undefined && (
          <p className="msg-answer-problem">
            <CircleExclamationPoint aria-hidden size={16} />
            {t(
              answer.problem === 'empty'
                ? 'chat.composer.nothingToRead'
                : `chat.answer.problem.${answer.problem}`,
              { name: by ?? '' },
            )}
          </p>
        )}
      </NoticeText>
      <NoticeAction>
        <Button
          variant="ghost"
          size="sm"
          iconOnly
          aria-label={t('chat.composer.dismiss')}
          title={t('chat.composer.dismiss')}
          onClick={onDismiss}
        >
          <X aria-hidden />
        </Button>
      </NoticeAction>
    </Notice>
  );
}

/** Who answered and the notice's title. */
function useAnswerTitle(answer: PrivateCommandAnswer) {
  const { t } = useTranslation();
  const names = useNames();
  const by = answer.assistantId === undefined ? undefined : names(answer.assistantId);
  const title =
    by === undefined
      ? t('chat.composer.privateAnswer')
      : t('chat.composer.privateAnswerBy', { name: by });
  return { by, title };
}

/** Says once that a private answer arrived, when its text is complete,
 * since it may come long after the command was sent; the line stays in the
 * page so the change is read. */
function PrivateAnswerStatus({ answer }: { answer: PrivateCommandAnswer | undefined }) {
  return (
    <p role="status" className="sr-only">
      {answer && answer.writing !== true && <AnswerArrived answer={answer} />}
    </p>
  );
}

function AnswerArrived({ answer }: { answer: PrivateCommandAnswer }) {
  const { t } = useTranslation();
  const { title } = useAnswerTitle(answer);
  return t('chat.composer.privateAnswerStatus', { title });
}
