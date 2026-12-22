// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, Panel, Stack, Toolbar } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import { useTimeZone } from '../../people';
import { useClock } from '../../people/preferences';
import { zoned } from '../../../ui/when';

import { untilTomorrow } from './DndMenu';
import { type NotificationSettings, useDoNotDisturb } from '..';

/** Do not disturb now: its state, a pause for a while, and resuming. */
export function DndPanel({ settings }: { settings: NotificationSettings }) {
  const { t, i18n } = useTranslation();
  const zone = useTimeZone();
  const clock = useClock();
  const dnd = useDoNotDisturb();
  const status = settings.doNotDisturb;
  const at = status.changesAt
    ? new Date(status.changesAt).toLocaleString(regional(i18n.language), {
        ...zoned(zone),
        ...clock,
        weekday: 'short',
        hour: '2-digit',
        minute: '2-digit',
      })
    : '';
  const state = status.active
    ? t(`notify.dnd.on.${status.reason ?? 'manual'}`, { time: at })
    : t('notify.dnd.off');
  return (
    <Panel title={t('notify.dnd.title')} heading={3}>
      <Stack>
        <p role="status">{state}</p>
        <Toolbar>
          <Button
            variant="secondary"
            onClick={() => {
              dnd.mutate(60);
            }}
          >
            {t('notify.dnd.for.hour1')}
          </Button>
          <Button
            variant="secondary"
            onClick={() => {
              dnd.mutate(untilTomorrow(zone));
            }}
          >
            {t('notify.dnd.for.tomorrow')}
          </Button>
          {status.active && status.reason === 'manual' && (
            <Button
              variant="ghost"
              onClick={() => {
                dnd.mutate(null);
              }}
            >
              {t('notify.dnd.resume')}
            </Button>
          )}
        </Toolbar>
      </Stack>
    </Panel>
  );
}
