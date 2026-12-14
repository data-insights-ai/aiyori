// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { CircleExclamationPoint } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useMe } from '../../identity';
import { type AnswerPart, type AnswerPartProps, slot } from '../../slots';
import { RunSteps, StopAnswer, useStoppedText } from './AnswerRun';
import { Markdown } from '../markdown';
import type { Message } from '..';
import { PartBoundary } from '../../../ui/PartBoundary';
import './answers.css';

type Answer = NonNullable<Message['answer']>;

export function answerOpen(answer: Message['answer']): boolean {
  return answer?.state === 'queued' || answer?.state === 'writing';
}

/**
 * An assistant's answer, the status of its run in the thread: that it
 * will answer, is thinking or working, the step it is at and how long it
 * runs, its text as it streams, what it waits for (the person's
 * confirmation, answer or review, a sandbox), why it failed or who stopped it,
 * and once done whether it helped. Who may stops it there (cancel, take
 * over). While it streams, the text is hidden from screen readers, so the
 * conversation's log does not read every piece; when it closes, a status
 * says so once.
 */
export function AnswerBody({
  id,
  channelId,
  createdAt,
  author,
  answer,
  text,
}: {
  id: string;
  channelId: string;
  createdAt: string;
  author: string;
  answer: Answer;
  text: string;
}) {
  const { t } = useTranslation();
  const open = answerOpen(answer);
  const announce = useClosingAnnouncement(open, answer, author);
  const parts: AnswerPartProps = {
    id,
    channelId,
    answer,
    author,
    render: (markdown) => <Markdown id={id} text={markdown} />,
  };
  return (
    <>
      {open && (
        // Inside the log every change would be read out; the status
        // below says once that the answer is complete.
        <p className="msg-answer-status" aria-hidden>
          {t(statusKey(answer, text), { name: author })}
          <span className="msg-answer-dots" aria-hidden />
        </p>
      )}
      <RunSteps answer={answer} createdAt={createdAt} />
      {text !== '' && (
        <div aria-hidden={open || undefined}>
          <Markdown id={id} text={text} />
        </div>
      )}
      {answer.state === 'waiting' && <Waiting {...parts} />}
      {(open || answer.state === 'waiting') && (
        <StopAnswer id={id} channelId={channelId} answer={answer} />
      )}
      <AnswerParts place="done" {...parts} />
      {answer.problem && <Problem answer={answer} author={author} />}
      <AnswerParts place="end" {...parts} />
      <p role="status" className="sr-only">
        {announce}
      </p>
    </>
  );
}

/** What an open answer says it does: queued, thinking, working (a run
 * with steps), or answering once its text streams. */
function statusKey(answer: Answer, text: string): string {
  if (answer.state === 'queued') return 'chat.answer.queued';
  if (text) return 'chat.answer.writing';
  return answer.steps.length > 0 ? 'chat.answer.working' : 'chat.answer.thinking';
}

/** Why an answer failed, or who canceled it or took it over. */
function Problem({ answer, author }: { answer: Answer; author: string }) {
  const stopped = answer.stoppedBy !== undefined;
  return (
    <p
      className={
        answer.state === 'failed' && !stopped
          ? 'msg-answer-problem is-failed'
          : 'msg-answer-problem'
      }
    >
      <CircleExclamationPoint aria-hidden size={16} />
      {stopped ? (
        <StoppedBy answer={answer} author={author} />
      ) : (
        <ProblemText answer={answer} author={author} />
      )}
    </p>
  );
}

/** Why an answer closed; a kept answer reads to its person as theirs. */
function ProblemText({ answer, author }: { answer: Answer; author: string }) {
  const { t } = useTranslation();
  return answer.problem === 'keptPrivate' ? (
    <KeptNotice forId={answer.forId} author={author} />
  ) : (
    t(`chat.answer.problem.${answer.problem ?? 'failed'}`, { name: author })
  );
}

function KeptNotice({ forId, author }: { forId: string | undefined; author: string }) {
  const { t } = useTranslation();
  const mine = useMe().data?.id === forId;
  return t(mine ? 'chat.answer.problem.keptPrivateMine' : 'chat.answer.problem.keptPrivate', {
    name: author,
  });
}

function StoppedBy({ answer, author }: { answer: Answer; author: string }) {
  const text = useStoppedText();
  return <>{text(answer, author)}</>;
}

/** What the status says once an answer seen open closes; empty before. */
function useClosingAnnouncement(open: boolean, answer: Answer, author: string): string {
  const { t } = useTranslation();
  const wasOpen = useRef(open);
  const [said, setSaid] = useState('');
  useEffect(() => {
    if (wasOpen.current && !open)
      setSaid(
        t(answer.state === 'done' ? 'chat.answer.done' : 'chat.answer.failed', { name: author }),
      );
    wasOpen.current = open;
  }, [open, answer.state, author, t]);
  return said;
}

/** What a waiting answer waits for: a sandbox for its script, with its
 * place in the queue until it runs, or the reader, as the features'
 * answer parts show it (their review of the answer, their confirmation). */
function Waiting(parts: AnswerPartProps) {
  const { t } = useTranslation();
  const { answer, author } = parts;
  if (answer.waitingFor === 'sandbox')
    return (
      <p className="msg-answer-status">
        {answer.place
          ? t('chat.answer.sandboxQueued', { name: author, place: answer.place })
          : t('chat.answer.sandboxRunning', { name: author })}
      </p>
    );
  return (
    <>
      {answer.waitingFor !== 'review' && (
        <p className="msg-answer-status">{t('chat.answer.waiting', { name: author })}</p>
      )}
      <AnswerParts place="waiting" {...parts} />
    </>
  );
}

/** The parts features add to an answer at one place, in their order. */
function AnswerParts({ place, ...parts }: AnswerPartProps & { place: AnswerPart['place'] }) {
  return slot('answerParts')
    .filter((p) => p.place === place)
    .map(({ Part }, i) => (
      <PartBoundary key={i}>
        <Part {...parts} />
      </PartBoundary>
    ));
}
