// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Page,
  PageHeader,
  PageHeaderAside,
  PageHeaderTitle,
  TabPanel,
  Tabs,
} from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { usePageTitle } from '../../../app/pageTitle';
import { useMe } from '../../identity';
import { WaitingForYou } from './WaitingForYou';
import { ActivityList, MarkAllDone, useActivityItems } from './ActivityList';
import type { Kind } from './inboxItems';

/** The filters, each a set of kinds; "all" every one. */
const filters = {
  all: undefined,
  mentions: ['mention'],
  direct: ['direct'],
  threads: ['thread'],
  later: ['reminder', 'actionItem', 'poll', 'agent'],
  channels: ['channel', 'membership'],
  reactions: ['reaction'],
} satisfies Record<string, Kind[] | undefined>;
type Filter = keyof typeof filters;

/**
 * The inbox: what waits for the person's yes (WaitingForYou), then what
 * needs them, one compact list, the newest first
 * (ActivityList, which the bell's panel shows too). "Mark all done" does
 * the list shown; filters narrow it by kind.
 */
export function InboxPage() {
  const { t } = useTranslation();
  const me = useMe().data?.id ?? '';
  usePageTitle(t('inbox.title'));
  const activity = useActivityItems(me);
  const [filter, setFilter] = useState<Filter>('all');
  const all = activity.items;
  const kinds: Kind[] | undefined = filters[filter];
  const shown = kinds ? all.filter((i) => kinds.includes(i.kind)) : all;
  const count = (f: Filter) => {
    const k: Kind[] | undefined = filters[f];
    return k ? all.filter((i) => k.includes(i.kind)).length : all.length;
  };
  return (
    <Page width="list">
      <PageHeader lede={t('inbox.lede')}>
        <PageHeaderTitle>{t('inbox.title')}</PageHeaderTitle>
        {shown.length > 0 && (
          <PageHeaderAside>
            <MarkAllDone activity={activity} items={shown} variant="secondary" />
          </PageHeaderAside>
        )}
      </PageHeader>
      <WaitingForYou />
      {all.length === 0 ? (
        <ActivityList activity={activity} items={all} />
      ) : (
        // One block: the page's gap between blocks would part the tabs
        // from the list they filter.
        <div>
          <Tabs
            label={t('inbox.filter')}
            value={filter}
            onChange={(v) => {
              setFilter(v as Filter);
            }}
            items={(Object.keys(filters) as Filter[]).map((f) => ({
              value: f,
              label: `${t(`inbox.filters.${f}`)} ${String(count(f))}`,
            }))}
          />
          {/* The tabs and the list they filter read as one block. */}
          <TabPanel value={filter} gap={4}>
            <ActivityList activity={activity} items={shown} />
          </TabPanel>
        </div>
      )}
    </Page>
  );
}
