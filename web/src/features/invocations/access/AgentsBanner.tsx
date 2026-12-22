// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Notice, NoticeTitle } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import type { Channel } from '../../chat';
import { usePeople } from '../../people/directory';
import { agentsReadingMore, useConversation } from './conversation';

/** Above a conversation's messages: which agents that are no member read
 * more there than the message that asks them (docs/explanation/agents.md, "Consent"), so
 * nobody writes there unaware; nothing when none does. */
export function AgentsBanner({ channel }: { channel: Channel }) {
  const { t } = useTranslation();
  const names = usePeople();
  const { access, people } = useConversation(channel);
  if (!access.data) return null;
  const agents = agentsReadingMore(channel, access.data, people);
  if (agents.length === 0) return null;
  return (
    <Notice variant="line" inset="surface">
      <NoticeTitle>
        {t('invocations.banner', {
          count: agents.length,
          names: agents.map((a) => names(a).displayName).join(', '),
        })}
      </NoticeTitle>
    </Notice>
  );
}
