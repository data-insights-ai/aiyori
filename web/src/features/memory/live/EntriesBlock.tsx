// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { useTopic } from '../../../realtime/useTopic';
import { ErrorText } from '../../../ui/ErrorText';
import { ListStates } from '../../../ui/lists/listStates';
import { isMissing } from '../../../ui/page/missing';
import type { LiveBlockParams } from '../../slots';
import { EntryRows } from '../ChannelRecord';
import { useChannelEntries } from '../queries';
import { isEntriesParams, type EntriesParams, shows } from './entriesParams';

/** Entries of a channel's record in a document, each to open as in the
 * record. */
export function EntriesBlock({
  params,
  channelId,
}: {
  params: LiveBlockParams;
  channelId: string;
}) {
  return isEntriesParams(params) ? <Entries params={params} documentIn={channelId} /> : null;
}

const titles = {
  decision: 'memory.record.decisions',
  question: 'memory.record.questions',
  actionItem: 'memory.record.actionItems',
} as const;

function Entries({ params, documentIn }: { params: EntriesParams; documentIn: string }) {
  const { t } = useTranslation();
  // The page follows the document's own channel.
  useTopic(
    params.channelId === documentIn ? undefined : `channel:${params.channelId}`,
    undefined,
    false,
  );
  // The whole record, which the blocks of one channel and its tab share.
  const entries = useChannelEntries(params.channelId);
  if (isMissing(entries.error)) return <p>{t('memory.live.unreadable')}</p>;
  const all = entries.data ?? [];
  const items = all.filter((e) => shows(params, e));
  return (
    <>
      <p className="hint">
        {[
          t(params.kind ? titles[params.kind] : 'memory.live.all'),
          t(`memory.live.state.${params.state ?? 'inEffect'}`),
          ...(params.open ? [t('memory.live.open')] : []),
        ].join(' · ')}
      </p>
      <ListStates pending={entries.isPending} error={<ErrorText error={entries.error} />} />
      {entries.isSuccess && items.length === 0 && <p>{t('memory.live.empty')}</p>}
      <EntryRows items={items} all={all} />
    </>
  );
}
