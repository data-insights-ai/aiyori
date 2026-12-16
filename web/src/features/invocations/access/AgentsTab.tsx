// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { ErrorText } from '../../../ui/ErrorText';
import type { Channel } from '../../chat';
import { manages } from '../../chat/channels';
import { useMe } from '../../identity';
import { ChannelGrants } from './ChannelGrants';
import { ConversationSwitch } from './ConversationSwitch';
import { DirectConsents } from './DirectConsents';
import { useConversation } from './conversation';

/**
 * A conversation's Agents tab: the switch for agents that are no member,
 * and in a channel its owners' grants, in a direct or group conversation
 * who said yes to which outside agent.
 */
export function AgentsTab({ channel, admin }: { channel: Channel; admin: boolean }) {
  const { t } = useTranslation();
  const me = useMe().data?.id ?? '';
  const { access, members, people } = useConversation(channel);
  const direct = channel.kind === 'direct';
  const may = direct ? people.includes(me) : manages(channel, admin);
  return (
    <Stack gap={24}>
      <p className="hint">{t('invocations.access.intro')}</p>
      {channel.kind === 'public' && <p className="hint">{t('invocations.access.publicNote')}</p>}
      <ErrorText error={access.error} />
      {access.data && (
        <>
          <ConversationSwitch channelId={channel.id} access={access.data} may={may} />
          {direct ? (
            <DirectConsents channelId={channel.id} access={access.data} people={people} me={me} />
          ) : (
            <ChannelGrants
              channelId={channel.id}
              access={access.data}
              may={may}
              members={members}
            />
          )}
        </>
      )}
    </Stack>
  );
}
