// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { StatusPill } from '@data-insights-ai/ui';
import type { ComponentProps } from 'react';
import { useTranslation } from 'react-i18next';

import { entryOf } from '../../../i18n/i18n';
import { regional } from '../../../i18n/regional';
import type { WorkflowRun } from '../queries';

const runTone: Record<string, ComponentProps<typeof StatusPill>['tone']> = {
  queued: 'neutral',
  running: 'recorded',
  waiting: 'recorded',
  succeeded: 'ok',
  failed: 'danger',
  canceled: 'neutral',
  skipped: 'warn',
};

/** A run's or a step's state as a pill; a state this release does not
 * know shows as itself. */
export function RunState({ state }: { state: string }) {
  const { t } = useTranslation();
  return (
    <StatusPill tone={entryOf(runTone, state) ?? 'neutral'}>
      {t(`workflows.runState.${state}`)}
    </StatusPill>
  );
}

/** Why a run, a step or a pause failed, in words; a code this release does
 * not know shows as itself. */
export function useReason() {
  const { t } = useTranslation();
  return (code: string) => t(`workflows.reason.${code}`);
}

/** What a run cost, in US dollars as the server estimates it. */
export function useCost() {
  const { i18n } = useTranslation();
  const format = new Intl.NumberFormat(regional(i18n.language), {
    style: 'currency',
    currency: 'USD',
    maximumFractionDigits: 4,
  });
  return (run: WorkflowRun) => (run.costUsd === undefined ? undefined : format.format(run.costUsd));
}
