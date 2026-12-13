// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Disclosure, Loading, StatusPill, Toolbar } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import {
  type Evaluation,
  useEvaluation,
  useEvaluationAction,
  useEvaluations,
} from './feedbackQueries';
import { useUsd } from '..';
import './feedback.css';
import '../assistant.css';

/** The comparisons of an assistant, newest first; each opens to its
 * answers side by side. evaluation.updated keeps them current while the
 * work role answers. */
export function EvaluationList({ assistantId, name }: { assistantId: string; name: string }) {
  const { t } = useTranslation();
  const list = useEvaluations(assistantId);
  return (
    <>
      <ErrorText error={list.error} />
      {list.data?.map((e) => (
        <Item key={e.id} assistantId={assistantId} name={name} evaluation={e} />
      ))}
      {list.data?.length === 0 && <p className="hint">{t('assistants.evaluations.none')}</p>}
    </>
  );
}

/** A side as words: its saved version, or the candidate. */
function useSideName() {
  const { t } = useTranslation();
  return (side: Evaluation['sides'][number]) =>
    side.version === undefined
      ? t('assistants.evaluations.candidateOf', { model: side.model })
      : t('assistants.evaluations.versionOption', { version: side.version, model: side.model });
}

function Item({
  assistantId,
  name,
  evaluation,
}: {
  assistantId: string;
  name: string;
  evaluation: Evaluation;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const sideName = useSideName();
  const title = t('assistants.evaluations.item', {
    name: evaluation.setName,
    first: evaluation.sides[0] ? sideName(evaluation.sides[0]) : '',
    second: evaluation.sides[1] ? sideName(evaluation.sides[1]) : '',
  });
  return (
    <Disclosure title={title} headingLevel={5} open={open} onOpenChange={setOpen}>
      <StatusPill tone={evaluation.state === 'failed' ? 'warn' : 'ok'}>
        {t(`assistants.evaluations.state.${evaluation.state}`)}
      </StatusPill>
      {open && <Answers assistantId={assistantId} name={name} evaluationId={evaluation.id} />}
    </Disclosure>
  );
}

/** Each question with both sides' answers, what each side cost, and
 * deleting it once it finished. */
function Answers({
  assistantId,
  name,
  evaluationId,
}: {
  assistantId: string;
  name: string;
  evaluationId: string;
}) {
  const { t } = useTranslation();
  const one = useEvaluation(assistantId, evaluationId);
  const remove = useEvaluationAction(assistantId);
  const usd = useUsd();
  const sideName = useSideName();
  if (one.isPending) return <Loading label={t('ui.loading')} />;
  if (one.error) return <ErrorText error={one.error} />;
  const e = one.data;
  return (
    <>
      <p className="hint">
        {e.sides
          .map((s) => t('assistants.evaluations.cost', { side: sideName(s), cost: usd(s.costUsd) }))
          .join(' · ')}
      </p>
      {e.questions.map((question, q) => (
        <section key={q} aria-label={question}>
          <h6>{question}</h6>
          <ul className="evaluation-answers">
            {e.sides.map((s, side) => {
              const a = e.answers.find((x) => x.question === q && x.side === side);
              return (
                <li key={side} className="evaluation-answer">
                  <strong>{sideName(s)}</strong>
                  <AnswerText answer={a} name={name} />
                </li>
              );
            })}
          </ul>
        </section>
      ))}
      {e.state !== 'running' && (
        <Toolbar align="end">
          <Button
            variant="danger"
            size="sm"
            disabled={remove.isPending}
            onClick={() => {
              remove.mutate(e.id);
            }}
          >
            {t('assistants.evaluations.delete')}
          </Button>
        </Toolbar>
      )}
      <ErrorText error={remove.error} />
    </>
  );
}

/** An answer's text, why it failed, or that it is still to come. */
function AnswerText({
  answer,
  name,
}: {
  answer: Evaluation['answers'][number] | undefined;
  name: string;
}) {
  const { t } = useTranslation();
  let text = answer?.markdown ?? t('assistants.evaluations.waiting');
  if (answer?.state === 'failed')
    text = t(`chat.answer.problem.${answer.problem ?? 'failed'}`, { name });
  return <p className="assistant-instructions">{text}</p>;
}
