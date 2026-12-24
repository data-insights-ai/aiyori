// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Panel } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';

import { type Channel, useTitle } from '../chat';
import { useListTime } from '../people/preferences';
import type { SearchText } from './queries';
import { Snippet } from './Snippet';

/** The documents and entries of the record a search found, on a card of
 * their own before the messages. */
export function TextHits({
  texts,
  channels,
  me,
}: {
  texts: SearchText[];
  channels: Map<string, Channel>;
  me: string;
}) {
  const { t } = useTranslation();
  const id = useId();
  const title = useTitle();
  if (texts.length === 0) return null;
  return (
    <section aria-labelledby={id}>
      <Panel>
        <h2 id={id} className="search-group">
          {t('search.texts')}
        </h2>
        <ol className="search-hits">
          {texts.map((x) => {
            const channel = channels.get(x.channelId);
            return <TextHit key={x.id} text={x} place={channel ? title(channel, me) : ''} />;
          })}
        </ol>
      </Panel>
    </section>
  );
}

function TextHit({ text: x, place }: { text: SearchText; place: string }) {
  const { t } = useTranslation();
  const listTime = useListTime();
  const kind = x.entryKind ? t(`memory.kind.${x.entryKind}`) : t('documents.kind');
  return (
    <li className="search-hit">
      <Link className="search-hit-link" {...linkOf(x)}>
        <span className="search-hit-head">
          <span className="msg-author">{x.title ?? kind}</span>{' '}
          <span className="msg-time">
            {[...(x.title === undefined ? [] : [kind]), place].join(' · ')} ·{' '}
            <time dateTime={x.at}>{listTime(x.at)}</time>
          </span>
        </span>
        {x.snippet.length > 0 && (
          <span className="search-hit-text">
            <Snippet channelId={x.channelId} parts={x.snippet} />
          </span>
        )}
      </Link>
    </li>
  );
}

/** A document opens at the block that matched, an entry in its
 * conversation's record. */
const linkOf = (x: SearchText) =>
  x.kind === 'document'
    ? ({
        to: '/channels/$channelId/documents/$documentId',
        params: { channelId: x.channelId, documentId: x.id },
        search: x.block === undefined ? {} : { block: x.block },
      } as const)
    : ({
        to: '/channels/$channelId/details/$tab',
        params: { channelId: x.channelId, tab: 'record' },
        search: { item: x.id },
      } as const);
