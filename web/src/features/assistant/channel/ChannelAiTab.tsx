// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';

import { type Channel, useTitle } from '../../chat';
import { AssistantModeSection, manages } from '../../chat/channels';
import { useMe } from '../../identity';
import { EventRules } from '../rules';
import { ChannelAiSettings } from './ChannelAiSettings';

/** A conversation's AI tab in its details, the one place of its AI
 * settings: for admins what assistants do there (off, mentions, an
 * observer), for everyone what starts its assistants and, for its owners
 * and admins, its skills, rules, connectors and keys. */
export function ChannelAiTab({ channel, admin }: { channel: Channel; admin: boolean }) {
  const me = useMe().data;
  const title = useTitle();
  return (
    <Stack gap={24}>
      {admin && <AssistantModeSection channel={channel} />}
      <EventRules channelId={channel.id} manage={manages(channel, admin)} />
      {manages(channel, admin) && (
        <ChannelAiSettings channelId={channel.id} name={title(channel, me?.id ?? '')} />
      )}
    </Stack>
  );
}
