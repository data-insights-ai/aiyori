// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Zap } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { useEventRules } from './eventRuleQueries';

/** Says above an answer which event rule of the channel started it, so a
 * reader knows no person asked; a rule removed since is named as such,
 * and nothing shows until the rules are loaded. */
export function EventRuleMark({ channelId, ruleId }: { channelId: string; ruleId: string }) {
  const { t } = useTranslation();
  const rules = useEventRules(channelId).data;
  if (!rules) return null;
  const rule = rules.find((r) => r.id === ruleId);
  return (
    <p className="msg-answer-status">
      <Zap aria-hidden size={14} />{' '}
      {rule ? t('eventRules.startedBy', { name: rule.name }) : t('eventRules.startedByRemoved')}
    </p>
  );
}

/** The mark above an answer, when an event rule started it. */
export function AnswerRuleMark({
  message,
}: {
  message: { channelId: string; answer?: { eventRuleId?: string } };
}) {
  const ruleId = message.answer?.eventRuleId;
  return ruleId === undefined ? null : (
    <EventRuleMark channelId={message.channelId} ruleId={ruleId} />
  );
}
