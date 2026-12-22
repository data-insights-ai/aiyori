// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  ChoiceGroup,
  Fact,
  FactList,
  Loading,
  Select,
  Stack,
  TextField,
} from '@data-insights-ai/ui';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { SettingsSection } from '../../../ui/page/settings';
import { useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { slot } from '../../slots';
import { ChannelOverrides } from './ChannelOverrides';
import { DndPanel, PresencePanel } from '../availability';
import { type Draft, timeZones, toDraft, toUpdate } from './draft';
import {
  type Level,
  type NotificationSettings,
  useNotificationSettings,
  useUpdateSettings,
} from '..';
import { useSpanLines } from './schedule';
import { ScheduleFields } from './ScheduleFields';
import { ReactionsSection } from './ReactionsSection';
import { PushFacts, PushFields } from './PushFields';
import { PartBoundary } from '../../../ui/PartBoundary';

/** /settings/notifications: do not disturb, appearing offline, the level,
 * keywords, schedule, reactions, browser alerts, web push, the email digest
 * and the overrides per conversation. */
export function SettingsPage() {
  const { t } = useTranslation();
  const me = useMe().data?.id ?? '';
  const settings = useNotificationSettings();
  return (
    <Stack>
      <p className="hint">{t('notify.settings.lede')}</p>
      {settings.data ? (
        <Stack gap={24}>
          <DndPanel settings={settings.data} />
          <PresencePanel settings={settings.data} />
          <SettingsForm settings={settings.data} />
          <ReactionsSection settings={settings.data} />
          {slot('notificationSettings').map((Part, i) => (
            <PartBoundary key={i}>
              <Part settings={settings.data} />
            </PartBoundary>
          ))}
          <ChannelOverrides settings={settings.data} me={me} />
        </Stack>
      ) : (
        settings.isPending && <Loading label={t('ui.loading')} />
      )}
      <ErrorText error={settings.data ? null : settings.error} />
    </Stack>
  );
}

const levels: Level[] = ['all', 'mentions', 'nothing'];

function SettingsForm({ settings }: { settings: NotificationSettings }) {
  const { t } = useTranslation();
  const id = useId();
  const update = useUpdateSettings();
  const [draft, setDraft] = useState<Draft>(() => toDraft(settings));
  const set = (change: Partial<Draft>) => {
    setDraft((d) => ({ ...d, ...change }));
  };
  const stored = toDraft(settings);
  const hours = useSpanLines(stored);
  return (
    <SettingsSection
      title={t('notify.settings.what')}
      facts={
        <FactList layout="stacked">
          <Fact label={t('notify.settings.level')}>{t(`notify.level.${settings.level}`)}</Fact>
          <PushFacts settings={settings} />
          <Fact label={t('notify.settings.keywords')}>{stored.keywords || '—'}</Fact>
          <Fact label={t('notify.settings.timeZone')}>{settings.timeZone}</Fact>
          <Fact label={t('notify.schedule.title')}>
            {stored.scheduled ? hours.map((line) => <div key={line}>{line}</div>) : '—'}
          </Fact>
        </FactList>
      }
      onEdit={() => {
        setDraft(toDraft(settings));
        update.reset();
      }}
      onSave={(done) => {
        update.mutate(toUpdate(draft), { onSuccess: done });
      }}
      saving={update.isPending}
    >
      <ChoiceGroup
        legend={t('notify.settings.level')}
        name={`${id}-level`}
        value={draft.level}
        onChange={(level) => {
          set({ level: level as Level });
        }}
        options={levels.map((value) => ({
          value,
          label: t(`notify.level.${value}`),
          description: t(`notify.level.${value}Hint`),
        }))}
      />
      <PushFields draft={draft} onChange={set} />
      <TextField
        id={`${id}-keywords`}
        label={t('notify.settings.keywords')}
        hint={t('notify.settings.keywordsHint')}
        value={draft.keywords}
        onChange={(event) => {
          set({ keywords: event.target.value });
        }}
      />
      <Select
        id={`${id}-zone`}
        label={t('notify.settings.timeZone')}
        value={draft.timeZone}
        onChange={(event) => {
          set({ timeZone: event.target.value });
        }}
      >
        {timeZones(draft.timeZone).map((zone) => (
          <option key={zone} value={zone}>
            {zone}
          </option>
        ))}
      </Select>
      <ScheduleFields draft={draft} onChange={set} />
      <ErrorText error={update.error} />
    </SettingsSection>
  );
}
