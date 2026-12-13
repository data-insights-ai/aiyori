// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Entry, EntryList, Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../ui/ErrorText';
import { useDate } from '../people';
import { useNames } from '../people/directory';
import { useHoldSteps } from './queries';

/** The steps of a hold, or of the settings without one, newest first:
 * when, what, who and the reason given, which only compliance accounts
 * read (the audit log names the step without it). */
export function HoldSteps({ holdId }: { holdId?: string }) {
  const { t } = useTranslation();
  const date = useDate();
  const name = useNames();
  const steps = useHoldSteps(holdId);
  return (
    <Stack gap={12}>
      <h3>{t('holds.steps')}</h3>
      <ErrorText error={steps.error} />
      {steps.data?.length === 0 && <p className="hint">{t('holds.noSteps')}</p>}
      {steps.data && steps.data.length > 0 && (
        <EntryList label={t('holds.steps')}>
          {steps.data.map((s) => {
            const action = t(`holds.step.${s.action}`, { defaultValue: s.action });
            return (
              <Entry key={s.id}>
                <span>
                  {`${date(s.at)} · ${s.actorId ? t('holds.stepBy', { action, name: name(s.actorId) }) : action}`}
                </span>
                <span>{s.reason}</span>
              </Entry>
            );
          })}
        </EntryList>
      )}
    </Stack>
  );
}
