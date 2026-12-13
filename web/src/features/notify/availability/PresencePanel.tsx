// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Panel, Switch } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { type NotificationSettings, useAppearOffline } from '..';

/** Whether others see one's presence: appearing offline shows one offline
 * to everyone else (hidePresence), as when one is. It applies at once, so
 * it is a switch. */
export function PresencePanel({ settings }: { settings: NotificationSettings }) {
  const { t } = useTranslation();
  const id = useId();
  const appear = useAppearOffline();
  return (
    <Panel title={t('notify.presence.title')} heading={3}>
      <Switch
        id={`${id}-offline`}
        on={settings.appearOffline}
        onToggle={(on) => {
          appear.mutate(on);
        }}
        title={t('notify.presence.appearOffline')}
        description={
          settings.appearOffline ? t('notify.presence.hidden') : t('notify.presence.shown')
        }
        layout="row"
        disabled={appear.isPending}
      />
      <ErrorText error={appear.error} />
    </Panel>
  );
}
