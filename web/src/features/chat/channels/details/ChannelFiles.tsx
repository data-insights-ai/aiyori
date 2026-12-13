// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { EmptyState, EmptyStateIcon, Loading } from '@data-insights-ai/ui';
import { Files } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { FileRows } from '../../../files';
import { ErrorText } from '../../../../ui/ErrorText';
import { useDate } from '../../../people';
import { useNames } from '../../../people/directory';
import { type FileKind, type FileSort, useChannelFiles } from './settingsQueries';
import { AutoLoad } from '../../../../ui/lists/LoadMore';
import { ListFilters } from '../../../../ui/lists/ListFilters';

const kinds: FileKind[] = ['image', 'video', 'audio', 'document', 'other'];
const sorts: FileSort[] = ['newest', 'name', 'size'];

/** A channel's files as a list with who shared each and when, searched by
 * name, of one kind, newest first or by name or size, all on the server;
 * each opens, shows its message or downloads; more as the list scrolls. */
export function ChannelFiles({ channelId }: { channelId: string }) {
  const { t } = useTranslation();
  const day = useDate();
  const name = useNames();
  const id = useId();
  const [kind, setKind] = useState<FileKind | ''>('');
  const [text, setText] = useState('');
  const [sort, setSort] = useState<FileSort>('newest');
  const files = useChannelFiles(channelId, { kind, text, sort });
  const items =
    files.data?.pages.flatMap((p) =>
      p.items.map((f) => ({
        attachment: f.attachment,
        detail: t('chat.files.shared', {
          name: name(f.uploaderId),
          when: day(f.attachment.createdAt),
        }),
      })),
    ) ?? [];
  const searched = text.trim();
  return (
    <div className="details-files">
      <ListFilters
        label={t('chat.files.find')}
        search={{
          id: `${id}-q`,
          label: t('chat.files.search'),
          placeholder: t('chat.files.searchHint'),
          maxLength: 100,
          value: text,
          onChange: setText,
        }}
        choices={[
          {
            name: 'kind',
            label: t('chat.files.kind'),
            value: kind,
            values: ['', ...kinds],
            words: (k) => (k ? t(`chat.files.${k}`) : t('chat.files.all')),
            onChange: (k) => {
              setKind(k as FileKind | '');
            },
          },
          {
            name: 'sort',
            kind: 'sort',
            label: t('chat.files.sort'),
            value: sort,
            values: sorts,
            words: (s) => t(`chat.files.sorts.${s}`),
            onChange: (s) => {
              setSort(s as FileSort);
            },
          },
        ]}
      />
      <ErrorText error={files.error} />
      {files.isPending && <Loading label={t('ui.loading')} />}
      {files.isSuccess && items.length === 0 && (
        <EmptyState
          title={searched ? t('chat.files.noMatch', { q: searched }) : t('chat.files.empty')}
          body={t('chat.files.emptyBody')}
        >
          <EmptyStateIcon>
            <Files />
          </EmptyStateIcon>
        </EmptyState>
      )}
      <FileRows files={items} label={t('chat.details.files')} />
      <AutoLoad list={files} />
    </div>
  );
}
