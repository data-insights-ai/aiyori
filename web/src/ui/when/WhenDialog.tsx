// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, DateField, Dialog, DialogFooter, Stack, TimeField } from '@data-insights-ai/ui';
import { type ReactNode, useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../i18n/regional';
import { fromFields, toFields } from './when';

/**
 * Picks a day and a time in the person's time zone (`zone`), after now. `children`
 * go above the fields (the text of a message being edited); `onPick` gets
 * the instant.
 */
export function WhenDialog({
  title,
  zone,
  initial,
  submitLabel,
  busy,
  error,
  onPick,
  onClose,
  children,
}: {
  title: string;
  zone: string;
  initial: Date;
  submitLabel?: string;
  busy?: boolean;
  error?: ReactNode;
  onPick: (at: Date) => void;
  onClose: () => void;
  children?: ReactNode;
}) {
  const { t, i18n } = useTranslation();
  const id = useId();
  const start = toFields(initial, zone);
  const [day, setDay] = useState(start.day);
  const [time, setTime] = useState(start.time);
  const [past, setPast] = useState(false);
  const [today] = useState(() => toFields(new Date(), zone).day);
  return (
    <Dialog
      open
      title={title}
      closeLabel={t('schedule.when.cancel')}
      placement="center"
      size="sm"
      onClose={onClose}
      onSubmit={(event) => {
        // The dialog may open from inside a form (the composer); its submit
        // is its own.
        event.preventDefault();
        event.stopPropagation();
        const at = fromFields(day, time, zone);
        if (!at || at.getTime() <= Date.now()) {
          setPast(true);
          return;
        }
        onPick(at);
      }}
    >
      <Stack variant="form">
        {children}
        <DateField
          id={`${id}-day`}
          label={t('schedule.when.day')}
          value={day}
          onChange={setDay}
          locale={regional(i18n.language)}
          min={today}
          weekStartsOn={1}
          required
        />
        <TimeField
          id={`${id}-time`}
          label={t('schedule.when.time')}
          value={time}
          onChange={setTime}
          locale={regional(i18n.language)}
          required
          hint={past ? t('schedule.when.past') : t('schedule.when.zone', { zone })}
          {...(past ? { hintTone: 'error' as const } : {})}
        />
        {error}
      </Stack>
      <DialogFooter>
        <WhenActions submitLabel={submitLabel} busy={busy} onClose={onClose} />
      </DialogFooter>
    </Dialog>
  );
}

function WhenActions({
  submitLabel,
  busy,
  onClose,
}: {
  submitLabel: string | undefined;
  busy: boolean | undefined;
  onClose: () => void;
}) {
  const { t } = useTranslation();
  return (
    <>
      <Button variant="secondary" onClick={onClose}>
        {t('schedule.when.cancel')}
      </Button>
      <Button type="submit" loading={busy ?? false}>
        {submitLabel ?? t('schedule.when.choose')}
      </Button>
    </>
  );
}
