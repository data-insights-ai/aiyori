// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Page,
  PageHeader,
  PageHeaderAside,
  PageHeaderTitle,
  Panel,
} from '@data-insights-ai/ui';
import { Plus } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { usePageTitle } from '../../../app/pageTitle';
import { ListFilters } from '../../../ui/lists/ListFilters';
import { useMe } from '../../identity';
import { maxChannelSearch } from './channelLookup';
import { ChannelList } from './ChannelList';
import { CreateChannelDialog, useMayCreateChannel } from './CreateChannelForm';
import { DirectForm } from './DirectForm';
import type { DirectoryShow, DirectorySort, DirectoryType } from './channelDirectory';

const sorts: DirectorySort[] = ['name', 'newest', 'members'];
// The first value of each is what it is when nothing is set (ListFilters).
const types: DirectoryType[] = ['all', 'public', 'private', 'archived'];
const shows: DirectoryShow[] = ['all', 'joined', 'notJoined'];

/** What the directory is filtered by: the text, the order, the kind of
 * channel and whether the caller is in it. */
interface ChannelFilter {
  text: string;
  sort: DirectorySort;
  type: DirectoryType;
  show: DirectoryShow;
}

const noFilter: ChannelFilter = { text: '', sort: 'name', type: 'all', show: 'all' };

/** Create a channel or write to someone, or browse the channels among
 * thousands: the public ones and one's private ones (searched by name or
 * topic on the server, of a kind or the archived ones, joined or not,
 * sorted, read page by page as the page scrolls, so the forms come first);
 * a guest only writes to someone. The caller's own conversations are in the
 * sidebar. */
export function ChannelsPage() {
  const { t } = useTranslation();
  const user = useMe().data;
  const me = user?.id ?? '';
  const mayCreate = useMayCreateChannel();
  const [filter, setFilter] = useState<ChannelFilter>(noFilter);
  const [creating, setCreating] = useState(false);
  usePageTitle(t('chat.channels.title'));
  // A guest neither creates nor joins channels (docs/explanation/guests.md); it writes to
  // the people of its channels.
  if (user?.role === 'guest')
    return (
      <Page width="list">
        <PageHeader lede={t('chat.channels.guestIntro')}>
          <PageHeaderTitle>{t('chat.channels.title')}</PageHeaderTitle>
        </PageHeader>
        <Panel title={t('chat.direct.title')}>
          <DirectForm me={me} />
        </Panel>
      </Page>
    );

  return (
    <Page width="list">
      <PageHeader lede={mayCreate ? t('chat.channels.intro') : t('chat.create.adminsOnly')}>
        <PageHeaderTitle>{t('chat.channels.title')}</PageHeaderTitle>
        {mayCreate && (
          <PageHeaderAside>
            <Button
              onClick={() => {
                setCreating(true);
              }}
            >
              <Plus aria-hidden />
              {t('chat.create.title')}
            </Button>
          </PageHeaderAside>
        )}
      </PageHeader>
      {creating && (
        <CreateChannelDialog
          onClose={() => {
            setCreating(false);
          }}
        />
      )}
      <ChannelFilters filter={filter} onFilter={setFilter} />
      <ChannelList {...filter} />
    </Page>
  );
}

/** The search, the kind of channel, joined or not, and the order. */
function ChannelFilters({
  filter,
  onFilter,
}: {
  filter: ChannelFilter;
  onFilter: (filter: ChannelFilter) => void;
}) {
  const { t } = useTranslation();
  const set = (change: Partial<ChannelFilter>) => {
    onFilter({ ...filter, ...change });
  };
  return (
    <ListFilters
      label={t('chat.channels.filter')}
      search={{
        id: 'channels-search',
        label: t('chat.channels.search'),
        placeholder: t('chat.channels.searchHint'),
        maxLength: maxChannelSearch,
        value: filter.text,
        onChange: (text) => {
          set({ text });
        },
      }}
      choices={[
        {
          name: 'type',
          label: t('chat.channels.type'),
          value: filter.type,
          values: types,
          words: (v) => t(`chat.channels.types.${v}`),
          onChange: (v) => {
            set({ type: v as DirectoryType });
          },
        },
        {
          name: 'show',
          label: t('chat.channels.show'),
          value: filter.show,
          values: shows,
          words: (v) => t(`chat.channels.shows.${v}`),
          onChange: (v) => {
            set({ show: v as DirectoryShow });
          },
        },
        {
          name: 'sort',
          kind: 'sort',
          label: t('chat.channels.sort'),
          value: filter.sort,
          values: sorts,
          words: (v) => t(`chat.channels.sorts.${v}`),
          onChange: (v) => {
            set({ sort: v as DirectorySort });
          },
        },
      ]}
    />
  );
}
