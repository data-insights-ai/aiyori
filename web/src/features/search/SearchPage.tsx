// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  EmptyState,
  EmptyStateIcon,
  Highlight,
  Loading,
  Page,
  PageHeader,
  PageHeaderTitle,
  Panel,
} from '@data-insights-ai/ui';
import { getRouteApi, Link } from '@tanstack/react-router';
import { Fragment, useId } from 'react';
import { SearchX } from 'lucide-react';
import { useTranslation } from 'react-i18next';

import { useListTime } from '../people/preferences';
import { useNamedMentions } from '../chat/markdown';

import { usePageTitle } from '../../app/pageTitle';
import { type Channel, ServerText, messageLink, useTitle } from '../chat';
import { useMe } from '../identity';
import { ErrorText } from '../../ui/ErrorText';
import { type SearchResult, useSearchMessages } from './queries';
import './search.css';
import { useNames } from '../people/directory';
import { AutoLoad } from '../../ui/lists/LoadMore';
import { ListFilters } from '../../ui/lists/ListFilters';
import { usePhoneLayout } from '../../ui/media';
import { SearchBox } from './SearchBox';
import type { SearchSort } from './searchParams';

const route = getRouteApi('/signed-in/search');
const sorts: SearchSort[] = ['newest', 'relevance'];

/** /search?q=…&sort=…, the results page. */
export function SearchRoute() {
  const search = route.useSearch();
  return <SearchPage q={search.q ?? ''} sort={search.sort ?? 'newest'} />;
}

interface Group {
  channel: Channel;
  results: SearchResult[];
}

/** Groups results by channel, in the order of each channel's best result. */
function groupsOf(results: SearchResult[], channels: Map<string, Channel>): Group[] {
  const groups = new Map<string, Group>();
  for (const r of results) {
    const channel = channels.get(r.message.channelId);
    if (!channel) continue;
    const group = groups.get(channel.id) ?? { channel, results: [] };
    group.results.push(r);
    groups.set(channel.id, group);
  }
  return [...groups.values()];
}

/** The results of a search, grouped by channel, newest first or the best
 * match first; a result opens its message in its channel, a reply with its
 * thread open and the channel at its root. */
function SearchPage({ q, sort }: { q: string; sort: SearchSort }) {
  const { t } = useTranslation();
  const me = useMe().data?.id ?? '';
  const title = useTitle();
  const navigate = route.useNavigate();
  const search = useSearchMessages(q, sort);
  usePageTitle(t('search.title'));
  const pages = search.data?.pages ?? [];
  const results = pages.flatMap((p) => p.items);
  const channels = new Map(pages.flatMap((p) => p.channels).map((c) => [c.id, c]));
  const groups = groupsOf(results, channels);
  // A phone has no app bar: the field is on this page, which its start
  // screen's Search opens.
  const phone = usePhoneLayout();

  return (
    <Page width="list">
      {/* With a query the field shows it; the lede only says what to do. */}
      <PageHeader {...(q ? {} : { lede: t('search.intro') })}>
        <PageHeaderTitle>{t('search.title')}</PageHeaderTitle>
      </PageHeader>
      {phone && <SearchBox />}
      <ListFilters
        label={t('search.order')}
        choices={[
          {
            name: 'sort',
            kind: 'sort',
            label: t('search.sort'),
            keep: true,
            value: sort,
            values: sorts,
            words: (s) => t(`search.sorts.${s}`),
            onChange: (s) => {
              void navigate({ search: s === 'relevance' ? { q, sort: s } : { q }, replace: true });
            },
          },
        ]}
      />
      <p className="search-count" role="status">
        {search.isSuccess ? t('search.count', { count: results.length }) : ''}
      </p>
      {/* Until there are hits, what went wrong, the loading line and the
          empty state stand on the card the hits stand on. */}
      {q !== '' && groups.length === 0 && (
        <Panel>
          <ErrorText error={search.error} />
          {search.isPending && <Loading label={t('search.searching')} />}
          {search.isSuccess && results.length === 0 && (
            <EmptyState title={t('search.none')} body={t('search.noneHint')}>
              <EmptyStateIcon>
                <SearchX />
              </EmptyStateIcon>
            </EmptyState>
          )}
        </Panel>
      )}
      {groups.map((g) => (
        <HitGroup key={g.channel.id} title={title(g.channel, me)} results={g.results} />
      ))}
      <AutoLoad list={search} />
      <Filters />
    </Page>
  );
}

/** A channel's hits on one card, a region its name labels: an h2 for the
 * outline, in the size of a label rather than a card's title, so the
 * channels read quietly under the page's heading. */
function HitGroup({ title, results }: { title: string; results: SearchResult[] }) {
  const id = useId();
  return (
    <section aria-labelledby={id}>
      <Panel>
        <h2 id={id} className="search-group">
          {title}
        </h2>
        <ol className="search-hits">
          {results.map((r) => (
            <Hit key={r.message.id} result={r} />
          ))}
        </ol>
      </Panel>
    </section>
  );
}

function Hit({ result }: { result: SearchResult }) {
  const { t } = useTranslation();
  const listTime = useListTime();
  const name = useNames();
  const named = useNamedMentions();
  const m = result.message;
  const root = m.threadRootId;
  const when = listTime(m.createdAt);
  return (
    <li className="search-hit">
      <Link className="search-hit-link" {...messageLink(m)}>
        <span className="search-hit-head">
          <span className="msg-author">{name(m.authorId)}</span>{' '}
          <time className="msg-time" dateTime={m.createdAt}>
            {when}
          </time>
          {root !== undefined && (
            <>
              {' '}
              <span className="msg-time">· {t('search.inThread')}</span>
            </>
          )}
        </span>
        <span className="search-hit-text">
          <ServerText channelId={m.channelId}>
            {result.snippet.length === 0
              ? t('search.files', { count: m.attachments.length })
              : result.snippet.map((part, i) =>
                  part.match ? (
                    <Highlight key={i}>{named(part.text)}</Highlight>
                  ) : (
                    <Fragment key={i}>{named(part.text)}</Fragment>
                  ),
                )}
          </ServerText>
        </span>
      </Link>
    </li>
  );
}

/** How to narrow a search, for people; the API describes the same. */
function Filters() {
  const { t } = useTranslation();
  const filters = ['in', 'from', 'date', 'file', 'thread'] as const;
  return (
    <Panel title={t('search.filters.title')} heading={2} surface="inset">
      <dl className="search-filters">
        {filters.map((f) => (
          <div key={f}>
            <dt>
              <code>{t(`search.filters.${f}.syntax`)}</code>
            </dt>
            <dd>{t(`search.filters.${f}.text`)}</dd>
          </div>
        ))}
      </dl>
    </Panel>
  );
}
