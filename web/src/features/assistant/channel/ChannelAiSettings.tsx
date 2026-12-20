// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ConnectionPanel } from '../../connectors';
import { ScopeRules } from '../agentrules';
import { ProviderPanel } from '../billing';

/** A channel's AI settings in its details, for its owners and admins: its
 * rules for agents (rules, skills, connectors), the sign-ins of its
 * connectors and its AI providers. */
export function ChannelAiSettings({ channelId, name }: { channelId: string; name: string }) {
  const { t } = useTranslation();
  return (
    <Stack gap={24}>
      <ScopeRules scope="channel" ownerId={channelId} name={name} />
      <ConnectionPanel
        title={t('connectors.channelSignIns', { channel: name })}
        intro={t('connectors.channelSignInsIntro')}
        side="channel"
        ownerId={channelId}
      />
      <ProviderPanel
        label={t('billing.keys.ofChannel', { channel: name })}
        note={t('billing.keys.channelIntro')}
        scope="channel"
        channelId={channelId}
      />
    </Stack>
  );
}
