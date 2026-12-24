// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Link } from '@tanstack/react-router';
import { useTranslation } from 'react-i18next';

import { messageLink } from '../chat';
import { useNames } from '../people/directory';
import { useListTime } from '../people/preferences';
import type { SearchResult } from './queries';
import { Snippet } from './Snippet';
import './search.css';

/** A message a search found, a link to it in its conversation. `place` names
 * that where the list around does not. */
export function Hit({ result, place }: { result: SearchResult; place?: string | undefined }) {
  const { t } = useTranslation();
  const listTime = useListTime();
  const name = useNames();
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
          {result.snippet.length === 0 ? (
            t('search.files', { count: m.attachments.length })
          ) : (
            <Snippet channelId={m.channelId} parts={result.snippet} />
          )}
        </span>
      </Link>
    </li>
  );
}
