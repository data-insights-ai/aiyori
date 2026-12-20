// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ConnectionPanel, ConnectorPanel } from '../../connectors';
import { HookPanel } from '../aihooks';
import { ProviderPanel } from '../billing';
import { SkillPanel } from '../skills';

/** A channel's AI settings in its details, for its owners and admins: its
 * skills, rules, connectors with their sign-ins, and keys, the same
 * collections the AI sections of the settings show for a chosen channel. */
export function ChannelAiSettings({ channelId, name }: { channelId: string; name: string }) {
  const { t } = useTranslation();
  return (
    <Stack gap={24}>
      <SkillPanel
        label={t('skills.ofChannel', { channel: name })}
        note={t('skills.channelIntro')}
        scope="channel"
        ownerId={channelId}
      />
      <HookPanel
        label={t('hooks.of.channel', { name })}
        note={t('hooks.intro.channel')}
        scope="channel"
        ownerId={channelId}
      />
      <Stack>
        <ConnectorPanel
          label={t('connectors.ofChannel', { channel: name })}
          note={t('connectors.channelIntro')}
          scope="channel"
          ownerId={channelId}
        />
        <ConnectionPanel
          title={t('connectors.channelSignIns', { channel: name })}
          intro={t('connectors.channelSignInsIntro')}
          side="channel"
          ownerId={channelId}
        />
      </Stack>
      <ProviderPanel
        label={t('billing.keys.ofChannel', { channel: name })}
        note={t('billing.keys.channelIntro')}
        scope="channel"
        channelId={channelId}
      />
    </Stack>
  );
}
