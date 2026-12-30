// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Toolbar } from '@data-insights-ai/ui';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { type Stop, useMayStop, useStopAnswer } from './answerStopQueries';
import type { Message } from '..';
import { usePeople } from '../../people/directory';
import './answers.css';

type Answer = NonNullable<Message['answer']>;
type Step = Answer['steps'][number];

/** The tools whose steps have words of their own; any other is named. */
const toolsWithWords = new Set([
  'ask_person',
  'read_thread',
  'react',
  'read_skill',
  'run_skill_script',
  'use_browser',
  'list_files',
  'read_file',
  'search_files',
  'write_file',
  'edit_file',
  'attach_file',
  'run',
  'web_fetch',
  'web_search',
  'propose_entries',
  'create_reminder',
  'schedule_followup',
  'schedule_task',
  'list_documents',
  'read_document',
  'create_document',
  'create_document_in_channel',
  'open_channel_document',
  'edit_document',
]);

/** What a step says: the assistant's own words, or the tool it used. */
function useStepText(): (s: Step) => string {
  const { t } = useTranslation();
  return (s) =>
    s.text ??
    (s.tool && toolsWithWords.has(s.tool)
      ? t(`chat.answer.tool.${s.tool}`)
      : t('chat.answer.tool.other', { tool: s.tool ?? '' }));
}

/** m:ss, or h:mm:ss past an hour. */
function formatElapsed(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = String(total % 60).padStart(2, '0');
  return h > 0 ? `${String(h)}:${String(m).padStart(2, '0')}:${s}` : `${String(m)}:${s}`;
}

/** The time now, a second at a time while on: a local clock for the
 * elapsed time of a run, which asks the server nothing. */
function useNow(on: boolean): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!on) return;
    const timer = setInterval(() => {
      setNow(Date.now());
    }, 1000);
    return () => {
      clearInterval(timer);
    };
  }, [on]);
  return now;
}

/**
 * The work of an answer's run, once it has steps: the current step and
 * how long it runs or ran, and every step in a list that opens. Steps
 * change with "answer.updated"; the time runs on a local clock, out of
 * screen readers' way, which hear the steps in the list.
 */
export function RunSteps({ answer, createdAt }: { answer: Answer; createdAt: string }) {
  const { t } = useTranslation();
  const text = useStepText();
  const open = answer.closedAt === undefined;
  const now = useNow(open && answer.steps.length > 0);
  if (answer.steps.length === 0) return null;
  const end = answer.closedAt ? Date.parse(answer.closedAt) : now;
  const elapsed = formatElapsed(end - Date.parse(createdAt));
  const current = answer.steps.at(-1);
  return (
    <div className="msg-answer-run">
      {open && current && (
        <p className="msg-answer-step">
          {text(current)} <span aria-hidden>· {t('chat.answer.running', { time: elapsed })}</span>
        </p>
      )}
      <details className="msg-answer-log">
        <summary>
          {t('chat.answer.steps', { count: answer.steps.length })}
          {!open && ` · ${t('chat.answer.took', { time: elapsed })}`}
        </summary>
        <ol>
          {answer.steps.map((s, i) => (
            <li key={`${s.at}-${String(i)}`}>
              <time dateTime={s.at}>{formatElapsed(Date.parse(s.at) - Date.parse(createdAt))}</time>{' '}
              {text(s)}
            </li>
          ))}
        </ol>
      </details>
    </div>
  );
}

/** Cancel and Take over for an answer still going, shown to those who may
 * stop it: the person it is for and whoever manages the conversation. */
export function StopAnswer({
  id,
  channelId,
  answer,
}: {
  id: string;
  channelId: string;
  answer: Answer;
}) {
  const { t } = useTranslation();
  const may = useMayStop(channelId, answer.forId);
  const stop = useStopAnswer(id);
  if (!may) return null;
  const choices: { how: Stop; label: string }[] = [
    { how: 'cancel', label: t('chat.answer.cancel') },
    { how: 'takeOver', label: t('chat.answer.takeOver') },
  ];
  return (
    <>
      <Toolbar aria-label={t('chat.answer.stopLabel')}>
        {choices.map((c) => (
          <Button
            key={c.how}
            size="sm"
            variant="secondary"
            loading={stop.isPending && stop.variables === c.how}
            disabled={stop.isPending}
            onClick={() => {
              stop.mutate(c.how);
            }}
          >
            {c.label}
          </Button>
        ))}
      </Toolbar>
      <ErrorText error={stop.error} conflict={t('chat.answer.stopGone')} />
    </>
  );
}

/** Who stopped an answer, and how: the problem's text names them. */
export function useStoppedText(): (answer: Answer, author: string) => string | undefined {
  const { t } = useTranslation();
  const people = usePeople();
  return (answer, author) => {
    if (answer.problem !== 'takenOver' && !(answer.problem === 'canceled' && answer.stoppedBy))
      return undefined;
    const by = answer.stoppedBy ? people(answer.stoppedBy).displayName : t('chat.unknownPerson');
    return t(
      answer.problem === 'takenOver' ? 'chat.answer.takenOverBy' : 'chat.answer.canceledBy',
      { name: author, by },
    );
  };
}
