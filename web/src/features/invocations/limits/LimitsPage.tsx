// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { PartBoundary } from '../../../ui/PartBoundary';
import { slot } from '../../slots';
import { InvocationLimits } from './InvocationLimits';

/**
 * Administration → Limits (docs/explanation/agents.md, "Cost"): every limit on what agents
 * use, in one place, each with what the busiest used of it: the
 * invocations per asker and conversation, then what other features add
 * (slot limits): the runs per person and the money per person on the AI
 * providers, the workflows' runs.
 */
export function LimitsPage() {
  const { t } = useTranslation();
  return (
    <Stack gap={24}>
      <p className="hint">{t('limits.intro')}</p>
      <InvocationLimits />
      {slot('limits').map((Part, i) => (
        <PartBoundary key={i}>
          <Part />
        </PartBoundary>
      ))}
    </Stack>
  );
}
