// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Zap } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { useStoredWorkflow } from './editor';

/** The mark above an answer an event rule started, so a reader knows no
 * person asked. Since 0.5.0 the rule is a workflow of its id (ADR 0037),
 * named here; one deleted since, or not shown to the reader, is a
 * removed rule. Nothing shows until it is read. */
export function AnswerRuleMark({ message }: { message: { answer?: { eventRuleId?: string } } }) {
  const ruleId = message.answer?.eventRuleId;
  return ruleId === undefined ? null : <RuleMark ruleId={ruleId} />;
}

function RuleMark({ ruleId }: { ruleId: string }) {
  const { t } = useTranslation();
  const workflow = useStoredWorkflow(ruleId, true);
  if (workflow.isPending) return null;
  return (
    <p className="msg-answer-status">
      <Zap aria-hidden size={14} />{' '}
      {workflow.data
        ? t('workflows.startedBy', { name: workflow.data.name })
        : t('workflows.startedByRemoved')}
    </p>
  );
}
