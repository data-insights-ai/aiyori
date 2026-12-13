// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useChannel } from './queries';

/** Whether a conversation's messages may show the text the server lists
 * (ADR 0006): `plain` once the conversation is known not to be end-to-end
 * encrypted; `sealed` when it is, where only the sealing opens a message;
 * `unknown` while it loads or cannot be read, when nothing the server says
 * a message holds is shown. */
export type Sealing = 'plain' | 'sealed' | 'unknown';

export function useSealing(channelId: string): Sealing {
  const channel = useChannel(channelId).data;
  if (!channel) return 'unknown';
  return channel.encrypted ? 'sealed' : 'plain';
}

/** A message's text as the server lists it, for a list or a title: the
 * text outside end-to-end encrypted conversations, a note that it is
 * encrypted in one, nothing while that is not known. */
export function useServerText(channelId: string, markdown: string): string {
  const { t } = useTranslation();
  const sealing = useSealing(channelId);
  if (sealing === 'plain') return markdown;
  return sealing === 'sealed' ? t('chat.message.sealedElsewhere') : '';
}

/** Shows `children`, a message's text as the server lists it, only
 * outside end-to-end encrypted conversations; in one, the note that it
 * opens in the conversation; nothing while that is not known. Every view of
 * a message's text outside the conversation goes through this or
 * useServerText. */
export function ServerText({ channelId, children }: { channelId: string; children: ReactNode }) {
  const { t } = useTranslation();
  const sealing = useSealing(channelId);
  if (sealing === 'unknown') return null;
  if (sealing === 'sealed')
    return <span className="msg-context">{t('chat.message.sealedElsewhere')}</span>;
  return children;
}
