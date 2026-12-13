// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup, Stack, Switch, TextField } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { type DraftFields, type Weekday, weekdays } from './draft';

/** The notification hours: on which days, from when to when. Outside
 * them do not disturb is on. The times are native time inputs: the design
 * system's TimeField draws segments below the 24px target size (WCAG 2.5.8). */
export function ScheduleFields({ draft, onChange }: DraftFields) {
  const { t } = useTranslation();
  const id = useId();
  return (
    <Stack variant="form">
      <Switch
        id={`${id}-on`}
        on={draft.scheduled}
        onToggle={(scheduled) => {
          onChange({ scheduled });
        }}
        title={t('notify.schedule.title')}
        description={t('notify.schedule.hint')}
        layout="row"
      />
      {draft.scheduled && (
        <>
          <ChoiceGroup
            legend={t('notify.schedule.days')}
            name={`${id}-days`}
            multiple
            appearance="toggles"
            value={draft.days}
            onChange={(days) => {
              onChange({ days: days as Weekday[] });
            }}
            options={weekdays.map((day) => ({
              value: day,
              label: t(`notify.weekday.${day}.short`),
              name: t(`notify.weekday.${day}.long`),
            }))}
          />
          <TextField
            id={`${id}-start`}
            type="time"
            label={t('notify.schedule.start')}
            value={draft.start}
            onChange={(event) => {
              onChange({ start: event.target.value });
            }}
          />
          <TextField
            id={`${id}-end`}
            type="time"
            label={t('notify.schedule.end')}
            value={draft.end}
            onChange={(event) => {
              onChange({ end: event.target.value });
            }}
          />
        </>
      )}
    </Stack>
  );
}
