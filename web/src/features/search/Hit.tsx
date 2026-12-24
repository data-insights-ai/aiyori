// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Highlight } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { Fragment } from 'react';
import { useTranslation } from 'react-i18next';

import { messageLink, ServerText } from '../chat';
import { useNamedMentions } from '../chat/markdown';
import { useNames } from '../people/directory';
import { useListTime } from '../people/preferences';
import type { SearchResult } from './queries';
import './search.css';

/** A message a search found, a link to it in its conversation. `place` names
 * that where the list around does not. */
export function Hit({ result, place }: { result: SearchResult; place?: string | undefined }) {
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
          {place && <span className="msg-time"> · {place}</span>}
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
