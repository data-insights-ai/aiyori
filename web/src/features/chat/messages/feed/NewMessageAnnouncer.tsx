// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { FeedRow } from './feedRows';
import { useNames } from '../../../people/directory';
import { shownAuthor } from '../author';

/** Tells a screen reader of a new message from someone else, wherever the
 * reader is in the feed. Older pages loading above change nothing here:
 * only a new newest message counts. */
export function NewMessageAnnouncer({ rows, me }: { rows: FeedRow[]; me: string }) {
  const { t } = useTranslation();
  const name = useNames();
  const newest = rows.at(-1);
  const [last, setLast] = useState(newest?.key);
  const [said, setSaid] = useState({ text: '', count: 0 });
  if (newest && newest.key !== last) {
    setLast(newest.key);
    if (last !== undefined && shownAuthor(newest.message) !== me)
      setSaid((s) => ({
        text: t('chat.feed.newFrom', { name: name(shownAuthor(newest.message)) }),
        count: s.count + 1,
      }));
  }
  // The same words twice in a row are not read again, unless they change:
  // an alternating no-break space makes each announcement new.
  return (
    <p role="status" className="sr-only">
      {said.text}
      {said.count % 2 === 1 ? ' ' : ''}
    </p>
  );
}
