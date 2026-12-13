// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Fact, Select, Stack, Switch } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import type { Level, NotificationSettings } from '..';
import type { Draft, DraftFields } from './draft';

const pushLevels: (Level | 'same')[] = ['same', 'all', 'mentions', 'nothing'];

/** The push level apart from the desktop's, and the desktop sound: as in
 * Mattermost and Slack. */
export function PushFields({ draft, onChange }: DraftFields) {
  const { t } = useTranslation();
  const id = useId();
  return (
    <Stack variant="form">
      <Select
        id={`${id}-push`}
        label={t('notify.settings.pushLevel')}
        hint={t('notify.settings.pushLevelHint')}
        value={draft.pushLevel}
        onChange={(event) => {
          onChange({ pushLevel: event.target.value as Draft['pushLevel'] });
        }}
      >
        {pushLevels.map((level) => (
          <option key={level} value={level}>
            {t(level === 'same' ? 'notify.settings.pushSame' : `notify.level.${level}`)}
          </option>
        ))}
      </Select>
      <Switch
        id={`${id}-sound`}
        on={draft.sound}
        onToggle={(sound) => {
          onChange({ sound });
        }}
        title={t('notify.settings.sound')}
        description={t('notify.settings.soundHint')}
        layout="row"
      />
    </Stack>
  );
}

/** The push level and the sound, as facts of the saved settings. */
export function PushFacts({ settings }: { settings: NotificationSettings }) {
  const { t } = useTranslation();
  return (
    <>
      <Fact label={t('notify.settings.pushLevel')}>
        {t(settings.pushLevel ? `notify.level.${settings.pushLevel}` : 'notify.settings.pushSame')}
      </Fact>
      <Fact label={t('notify.settings.sound')}>
        {t(settings.sound ? 'notify.settings.on' : 'notify.settings.off')}
      </Fact>
    </>
  );
}
