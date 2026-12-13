// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { components } from '../../../api/schema.gen';
import { useIsGuest } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { useToolName } from '../trust';
import { useAssistantHooks, useDeleteAssistantHook } from './hookQueries';

type Step = components['schemas']['AnswerStep'];

/** The receipts of an answer: each call an always-allow rule let run
 * without asking. The person it is for reads where it went and the rule,
 * and revokes it here; anyone else only that a rule allowed it. */
export function RuleReceipts({ message }: { message: { answer?: { steps: Step[] } } }) {
  const steps = (message.answer?.steps ?? []).filter(
    (s) => s.rule !== undefined || s.ruled === true,
  );
  if (steps.length === 0) return null;
  return <Receipts steps={steps} />;
}

function Receipts({ steps }: { steps: Step[] }) {
  const { t } = useTranslation();
  const guest = useIsGuest();
  const mine = useAssistantHooks('person', undefined, !guest).data ?? [];
  const revoke = useDeleteAssistantHook();
  const toolName = useToolName();
  return (
    <div className="msg-answer-receipts">
      <ul aria-label={t('trust.receipts')}>
        {steps.map((s, i) => {
          const rule = mine.find((h) => h.id === s.rule);
          return (
            <li key={`${s.at}-${String(i)}`}>
              <span>
                {t(s.to ? 'trust.receiptTo' : 'trust.receipt', {
                  tool: toolName(s.tool ?? ''),
                  to: s.to ?? '',
                })}
              </span>
              {rule && (
                <>
                  <span>{t('trust.byRule', { name: rule.name })}</span>
                  <Button
                    size="sm"
                    variant="secondary"
                    loading={revoke.isPending && revoke.variables === rule.id}
                    onClick={() => {
                      revoke.mutate(rule.id);
                    }}
                  >
                    {t('trust.revoke')}
                  </Button>
                </>
              )}
            </li>
          );
        })}
      </ul>
      <ErrorText error={revoke.error} />
    </div>
  );
}
