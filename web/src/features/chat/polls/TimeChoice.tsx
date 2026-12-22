// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Checkbox, DateField, TimeField } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { toFields } from '../../../ui/when';
import type { TimeDraft } from './pollDraft';

/**
 * A time the poll may have (when it closes, when it reminds): a checkbox,
 * and while it is on a day and a time in the person's time zone, which
 * start at `start`. A problem shows under the time.
 */
export function TimeChoice({
  id,
  label,
  description,
  value,
  zone,
  start,
  problem,
  onChange,
}: {
  id: string;
  label: string;
  description: string;
  value: TimeDraft;
  zone: string;
  start: Date;
  problem: string | undefined;
  onChange: (next: TimeDraft) => void;
}) {
  const { t, i18n } = useTranslation();
  const today = toFields(new Date(), zone).day;
  return (
    <div className="poll-dialog-time">
      <Checkbox
        id={id}
        label={label}
        description={description}
        checked={value.on}
        onChange={(e) => {
          const fields = value.day === '' ? toFields(start, zone) : value;
          onChange({ ...fields, on: e.target.checked });
        }}
      />
      {value.on && (
        <div className="poll-dialog-when">
          <DateField
            id={`${id}-day`}
            label={t('schedule.when.day')}
            value={value.day}
            onChange={(day) => {
              onChange({ ...value, day });
            }}
            locale={regional(i18n.language)}
            min={today}
            weekStartsOn={1}
            required
          />
          <TimeField
            id={`${id}-time`}
            label={t('schedule.when.time')}
            value={value.time}
            onChange={(time) => {
              onChange({ ...value, time });
            }}
            locale={regional(i18n.language)}
            required
            hint={problem ? t(`chat.pollDialog.${problem}`) : t('schedule.when.zone', { zone })}
            {...(problem ? { hintTone: 'error' as const } : {})}
          />
        </div>
      )}
    </div>
  );
}
