// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Notice,
  NoticeAction,
  NoticeBody,
  NoticeIcon,
  NoticeText,
  NoticeTitle,
} from '@data-insights-ai/ui';
import { CircleExclamationPoint, Languages } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { useCommandAnswer } from '../queries';
import type { Message } from '../../chat';
import { Markdown } from '../../chat/markdown';
import {
  type ShownTranslation,
  useHideTranslation,
  useShownTranslation,
} from './translationQueries';
import { useNames } from '../../people/directory';

/** The reader's machine translation of a message, or of the thread it
 * starts, beside the original until hidden: marked as machine translated
 * by its assistant once one translates, busy while its text streams in,
 * and saying why there is none, or why it is partial. */
export function MessageTranslation({ message }: { message: Message }) {
  const messageId = message.id;
  const shown = useShownTranslation(messageId);
  // The status exists only while a translation is shown: one live region
  // per message would crowd a screen reader's page and the message's own.
  if (!shown) return null;
  return (
    <>
      <TranslationNotice messageId={messageId} shown={shown} />
      <p role="status" className="sr-only">
        <Announcement shown={shown} />
      </p>
    </>
  );
}

/** A translation as fetched: who translates (empty when none does), its
 * text, whether it streams, is done or is gone, and the text of the
 * problem why there is none, or why it is partial. */
function useStreamed(shown: ShownTranslation) {
  const { t } = useTranslation();
  const names = useNames();
  const answer = useCommandAnswer(shown.answerId).data;
  const name = shown.assistantId === undefined ? '' : names(shown.assistantId);
  const problem = shown.problem ?? answer?.problem;
  const own = problem === 'noAssistant' || problem === 'empty' || problem === 'leftOut';
  return {
    name,
    translates: shown.answerId !== undefined,
    markdown: answer?.markdown ?? '',
    writing: shown.answerId !== undefined && (answer === undefined || answer?.state === 'writing'),
    done: answer?.state === 'done',
    gone: answer === null,
    problem:
      problem === undefined
        ? undefined
        : t(own ? `assistants.translation.${problem}` : `chat.answer.problem.${problem}`, { name }),
  };
}

function TranslationNotice({ messageId, shown }: { messageId: string; shown: ShownTranslation }) {
  const { t } = useTranslation();
  const hide = useHideTranslation(messageId);
  const streamed = useStreamed(shown);
  const title = shown.thread
    ? 'assistants.translation.threadTitle'
    : 'assistants.translation.title';
  return (
    // A banner holds a title with text under it and Hide beside them; the
    // line variant is a single line.
    <Notice>
      <NoticeIcon>
        <Languages />
      </NoticeIcon>
      <NoticeText>
        <NoticeTitle>
          {streamed.translates
            ? t(title, { name: streamed.name })
            : t('assistants.translation.notTranslated')}
        </NoticeTitle>
        <NoticeBody>
          <div aria-busy={streamed.writing}>
            {streamed.markdown !== '' && (
              <Markdown id={`${messageId}-translation`} text={streamed.markdown} />
            )}
            {streamed.writing && (
              <p>{t('assistants.translation.writing', { name: streamed.name })}</p>
            )}
            {streamed.gone && <p>{t('assistants.translation.gone')}</p>}
            {streamed.problem !== undefined && (
              <p className="msg-answer-problem">
                <CircleExclamationPoint aria-hidden size={16} />
                {streamed.problem}
              </p>
            )}
          </div>
        </NoticeBody>
      </NoticeText>
      <NoticeAction>
        <Button
          variant="ghost"
          size="sm"
          onClick={() => {
            hide(shown.answerId);
          }}
        >
          {t('assistants.translation.hide')}
        </Button>
      </NoticeAction>
    </Notice>
  );
}

/** What a screen reader hears once the translation settles: that it is
 * ready only when it is done without a problem, else the problem, or that
 * it is gone. */
function Announcement({ shown }: { shown: ShownTranslation }) {
  const { t } = useTranslation();
  const streamed = useStreamed(shown);
  if (streamed.writing) return null;
  if (streamed.problem !== undefined) return streamed.problem;
  if (streamed.gone) return t('assistants.translation.gone');
  return streamed.done ? t('assistants.translation.arrived', { name: streamed.name }) : null;
}
