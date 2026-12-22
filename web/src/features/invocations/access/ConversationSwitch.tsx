// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Switch } from '@data-insights-ai/ui';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import { type ChannelAgentAccess, useSwitchConversation } from '../queries';

/**
 * The conversation's switch for agents that are no member (docs/explanation/agents.md,
 * "Consent"): it can only turn the workspace's switch off here, so it is
 * off and fixed while the workspace's is off. Off ends the open calls of
 * outside agents here at once. For a channel's owners and admins and the
 * people of a direct or group conversation (`may`).
 */
export function ConversationSwitch({
  channelId,
  access,
  may,
}: {
  channelId: string;
  access: ChannelAgentAccess;
  may: boolean;
}) {
  const { t } = useTranslation();
  const id = useId();
  const change = useSwitchConversation(channelId);
  const hint = !access.mentionWithoutMembership
    ? t('invocations.access.workspaceOff')
    : may
      ? t('invocations.access.switchHint')
      : t('invocations.access.switchOthers');
  return (
    <>
      <Switch
        id={`${id}-switch`}
        on={access.mentionWithoutMembership && !access.switchedOff}
        onToggle={(on) => {
          change.mutate(!on);
        }}
        title={t('invocations.access.switch')}
        description={hint}
        layout="row"
        disabled={!access.mentionWithoutMembership || !may || change.isPending}
      />
      <ErrorText error={change.error} />
    </>
  );
}
