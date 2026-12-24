// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Highlight } from '@data-insights-ai/ui';
import { Fragment } from 'react';

import { ServerText } from '../chat';
import { useNamedMentions } from '../chat/markdown';
import type { SearchResult } from './queries';

/** The part of a hit's text that matched, its words marked. */
export function Snippet({
  channelId,
  parts,
}: {
  channelId: string;
  parts: SearchResult['snippet'];
}) {
  const named = useNamedMentions();
  return (
    <ServerText channelId={channelId}>
      {parts.map((part, i) =>
        part.match ? (
          <Highlight key={i}>{named(part.text)}</Highlight>
        ) : (
          <Fragment key={i}>{named(part.text)}</Fragment>
        ),
      )}
    </ServerText>
  );
}
