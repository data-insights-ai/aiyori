// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { MenuItem, MenuSubmenu, MenuSubmenuDetail, StatusPill } from '@data-insights-ai/ui';
import { VolumeX } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import {
  type ChannelSettingsUpdate,
  type Level,
  useChannelSettings,
  useNotificationSettings,
} from '..';

const choices: (Level | 'default')[] = ['default', 'all', 'mentions', 'nothing'];

/** A conversation's overrides, a level undefined where it follows the person's. */
interface Overrides {
  level: Level | undefined;
  pushLevel: Level | undefined;
  muted: boolean;
  ignoreBroadcasts: boolean;
}

function toUpdate(o: Overrides): ChannelSettingsUpdate {
  return {
    muted: o.muted,
    ignoreBroadcasts: o.ignoreBroadcasts,
    ...(o.level ? { level: o.level } : {}),
    ...(o.pushLevel ? { pushLevel: o.pushLevel } : {}),
  };
}

/** A member's overrides of a conversation, the person's own levels they
 * fall back to, and saving one change. */
function useOverrides(channelId: string) {
  const settings = useNotificationSettings();
  const change = useChannelSettings(channelId);
  const own = settings.data?.channels.find((c) => c.channelId === channelId);
  const current: Overrides = {
    level: own?.level,
    pushLevel: own?.pushLevel,
    muted: own?.muted ?? false,
    ignoreBroadcasts: own?.ignoreBroadcasts ?? false,
  };
  const level = settings.data?.level ?? 'mentions';
  return {
    current,
    fallback: { level, pushLevel: settings.data?.pushLevel ?? level },
    save: (next: Partial<Overrides>) => {
      change.mutate(toUpdate({ ...current, ...next }));
    },
  };
}

type Which = 'level' | 'pushLevel';

interface MenuProps {
  channel: { id: string; role?: string };
  close: () => void;
}

/** A level's submenu, for the conversation's members: the person's level
 * (as set for them) or one of its own, the choice now after its label. */
function LevelMenu({ channel, which, close }: MenuProps & { which: Which }) {
  const { t } = useTranslation();
  const o = useOverrides(channel.id);
  if (!channel.role) return null;
  const chosen = o.current[which];
  return (
    <MenuSubmenu label={t(`notify.channel.${which}`)} backLabel={t('notify.channel.back')}>
      <MenuSubmenuDetail>
        {chosen ? t(`notify.level.${chosen}`) : t('notify.channel.asSet')}
      </MenuSubmenuDetail>
      {choices.map((c) => (
        <MenuItem
          key={c}
          checked={c === (chosen ?? 'default')}
          onSelect={() => {
            close();
            o.save({ [which]: c === 'default' ? undefined : c });
          }}
        >
          {c === 'default'
            ? t('notify.channel.default', { level: t(`notify.level.${o.fallback[which]}`) })
            : t(`notify.level.${c}`)}
        </MenuItem>
      ))}
    </MenuSubmenu>
  );
}

/** "Notify me about": a conversation's own notification level, a submenu
 * of its header's menu, as Mattermost's notification preferences. */
export function ChannelLevelMenu(props: MenuProps) {
  return <LevelMenu {...props} which="level" />;
}

/** "Push notifications": what reaches the person's phone from the
 * conversation, a submenu as the level is. */
export function ChannelPushMenu(props: MenuProps) {
  return <LevelMenu {...props} which="pushLevel" />;
}

/** Whether a mention of everyone alerts here, and mute, for its members. */
export function ChannelNotifyToggles({
  channel,
  close,
}: {
  channel: { id: string; role?: string };
  close: () => void;
}) {
  const { t } = useTranslation();
  const o = useOverrides(channel.id);
  if (!channel.role) return null;
  const toggle = (next: Partial<Overrides>) => {
    close();
    o.save(next);
  };
  return (
    <>
      <MenuItem
        onSelect={() => {
          toggle({ ignoreBroadcasts: !o.current.ignoreBroadcasts });
        }}
      >
        {o.current.ignoreBroadcasts
          ? t('notify.channel.heedBroadcasts')
          : t('notify.channel.ignoreBroadcasts')}
      </MenuItem>
      <MenuItem
        onSelect={() => {
          toggle({ muted: !o.current.muted });
        }}
      >
        {o.current.muted ? t('notify.channel.unmute') : t('notify.channel.mute')}
      </MenuItem>
    </>
  );
}

/** "Muted" after a muted conversation's name, for its member. */
export function MutedMark({ channel }: { channel: { id: string; role?: string } }) {
  const { t } = useTranslation();
  const muted = useNotificationSettings().data?.channels.find(
    (c) => c.channelId === channel.id,
  )?.muted;
  if (!channel.role || muted !== true) return null;
  return (
    <StatusPill tone="neutral">
      <VolumeX aria-hidden />
      {t('notify.channel.muted')}
    </StatusPill>
  );
}
