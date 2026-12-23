// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Menu, MenuDivider, MenuItem } from '@data-insights-ai/ui';
import { Moon } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { useTimeZone } from '../../people';
import { useClock } from '../../people/preferences';
import { addDays, atDayTime, dayIn, zoned } from '../../../ui/when';

import { useDoNotDisturb, useNotificationSettings } from '..';

/** Minutes until 09:00 tomorrow in `zone`. */
export function untilTomorrow(zone: string, now = new Date()): number {
  const next = atDayTime(addDays(dayIn(now, zone), 1), 9, 0, zone) ?? now;
  return Math.round((next.getTime() - now.getTime()) / 60_000);
}

const pauses = [
  { key: 'minutes30', minutes: () => 30 },
  { key: 'hour1', minutes: () => 60 },
  { key: 'hours2', minutes: () => 120 },
  { key: 'tomorrow', minutes: (zone: string) => untilTomorrow(zone) },
] as const;

/** Pause notifications for a while, or resume them, from the bar. */
export function DndMenu() {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const clock = useClock();
  const [open, setOpen] = useState(false);
  const settings = useNotificationSettings();
  const dnd = useDoNotDisturb();
  const status = settings.data?.doNotDisturb;
  const until = status?.changesAt
    ? new Date(status.changesAt).toLocaleTimeString(regional(i18n.language), {
        ...zoned(zone),
        ...clock,
        hour: '2-digit',
        minute: '2-digit',
      })
    : undefined;
  const label = status?.active
    ? until
      ? t('notify.dnd.activeUntil', { time: until })
      : t('notify.dnd.active')
    : t('notify.dnd.pause');
  return (
    <Menu
      open={open}
      onOpenChange={setOpen}
      label={t('notify.dnd.menu')}
      align="end"
      trigger={(props) => (
        <Button
          {...props}
          variant={status?.active ? 'secondary' : 'ghost'}
          iconOnly
          aria-label={label}
        >
          <Moon aria-hidden />
        </Button>
      )}
    >
      {pauses.map((p) => (
        <MenuItem
          key={p.key}
          onSelect={() => {
            dnd.mutate(p.minutes(zone));
          }}
        >
          {t(`notify.dnd.for.${p.key}`)}
        </MenuItem>
      ))}
      {status?.active && status.reason === 'manual' && (
        <>
          <MenuDivider />
          <MenuItem
            onSelect={() => {
              dnd.mutate(null);
            }}
          >
            {t('notify.dnd.resume')}
          </MenuItem>
        </>
      )}
    </Menu>
  );
}
