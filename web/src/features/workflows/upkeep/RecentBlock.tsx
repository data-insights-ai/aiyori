// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Stack } from '@data-insights-ai/ui';
import { useTranslation } from 'react-i18next';

import { useTopic } from '../../../realtime/useTopic';
import { ErrorText } from '../../../ui/ErrorText';
import { ListStates } from '../../../ui/lists/listStates';
import { isMissing } from '../../../ui/page/missing';
import { Markdown } from '../../chat/markdown';
import { usePersonLookup } from '../../people/directory';
import { useListTime } from '../../people/preferences';
import type { LiveBlockParams } from '../../slots';
import { useChannelDigest } from './queries';
import { isRecentParams } from './recentParams';

/** What happened in a channel in the last days, as its upkeep's assistant
 * wrote it, marked so: no person checked it. */
export function RecentBlock({ params, channelId }: { params: LiveBlockParams; channelId: string }) {
  return isRecentParams(params) ? (
    <Digest channelId={params.channelId} documentIn={channelId} />
  ) : null;
}

function Digest({ channelId, documentIn }: { channelId: string; documentIn: string }) {
  const { t } = useTranslation();
  // The page follows the document's own channel.
  useTopic(channelId === documentIn ? undefined : `channel:${channelId}`, undefined, false);
  const digest = useChannelDigest(channelId);
  const lookup = usePersonLookup();
  const when = useListTime();
  if (isMissing(digest.error)) return <p>{t('workflows.recent.unreadable')}</p>;
  const { agentId, text, writtenAt } = digest.data ?? {};
  return (
    <>
      <ListStates pending={digest.isPending} error={<ErrorText error={digest.error} />} />
      {text !== undefined && writtenAt !== undefined && (
        <Stack gap={8}>
          <p className="hint">
            {t('workflows.recent.writtenBy', {
              name: (agentId && lookup(agentId)?.displayName) ?? t('workflows.recent.anAssistant'),
              when: when(writtenAt),
            })}
          </p>
          <Markdown id={`digest-${channelId}`} text={text} />
        </Stack>
      )}
      {digest.isSuccess && text === undefined && (
        <p>{t(agentId ? 'workflows.recent.none' : 'workflows.recent.off')}</p>
      )}
    </>
  );
}
