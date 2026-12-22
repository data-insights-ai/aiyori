// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { ChoiceGroup, Stack, Switch, TextField } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { type DraftFields, spansOf, type Weekday, weekdays, withHours } from './draft';
import { useSpanLines } from './schedule';

/** The notification hours: on which days, from when to when. Outside
 * them do not disturb is on. The times are native time inputs: the design
 * system's TimeField draws segments below the 24px target size (WCAG 2.5.8). */
export function ScheduleFields({ draft, onChange }: DraftFields) {
  const { t } = useTranslation();
  const id = useId();
  const lines = useSpanLines(draft);
  // The first chosen day's; with other hours on other days, a hint says so.
  const { start, end } = spansOf(draft)[0] ?? draft.hours.monday;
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
            value={start}
            {...(lines.length > 1
              ? { hint: t('notify.schedule.perDay', { hours: lines.join('; ') }) }
              : {})}
            onChange={(event) => {
              onChange(withHours(draft, { start: event.target.value }));
            }}
          />
          <TextField
            id={`${id}-end`}
            type="time"
            label={t('notify.schedule.end')}
            value={end}
            onChange={(event) => {
              onChange(withHours(draft, { end: event.target.value }));
            }}
          />
        </>
      )}
    </Stack>
  );
}
