// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { EmptyState, Button, Entry, EntryEnd, EntryList, Panel } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { useConversationName, type NotificationSettings, useChannelSettings } from '..';

/** The conversations that differ from the person's level, each with a way back. */
export function ChannelOverrides({ settings, me }: { settings: NotificationSettings; me: string }) {
  const { t } = useTranslation();
  const name = useConversationName(me);
  return (
    <Panel title={t('notify.overrides.title')} heading={3}>
      {settings.channels.length === 0 ? (
        <EmptyState title={t('notify.overrides.none')} body={t('notify.overrides.noneBody')} />
      ) : (
        <EntryList>
          {settings.channels.map((c) => (
            <Entry key={c.channelId}>
              {name(c.channelId)}
              <EntryEnd>
                {c.muted ? t('notify.overrides.muted') : t(`notify.level.${c.level ?? 'mentions'}`)}{' '}
                <Reset channelId={c.channelId} label={name(c.channelId)} />
              </EntryEnd>
            </Entry>
          ))}
        </EntryList>
      )}
    </Panel>
  );
}

function Reset({ channelId, label }: { channelId: string; label: string }) {
  const { t } = useTranslation();
  const change = useChannelSettings(channelId);
  return (
    <Button
      variant="ghost"
      size="sm"
      aria-label={t('notify.overrides.resetFor', { name: label })}
      onClick={() => {
        change.mutate({ muted: false });
      }}
    >
      {t('notify.overrides.reset')}
    </Button>
  );
}
