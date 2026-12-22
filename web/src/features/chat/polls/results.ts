// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { regional } from '../../../i18n/regional';
import type { Poll } from './pollQueries';

type Option = Poll['options'][number];

/** An option's share of the voters, 0 to 1; a multiple-choice poll's
 * shares add up to more than 1. */
export const shareOf = (o: Option, poll: Poll) => (poll.voters === 0 ? 0 : o.votes / poll.voters);

/** An option's result as text, beside its bar: "3 of 7 votes, 43 %". */
export function useResultText() {
  const { t, i18n } = useTranslation();
  const percent = new Intl.NumberFormat(regional(i18n.language), { style: 'percent' });
  return (o: Option, poll: Poll) =>
    t(poll.multiple ? 'chat.poll.resultMultiple' : 'chat.poll.result', {
      votes: o.votes,
      voters: poll.voters,
      percent: percent.format(shareOf(o, poll)),
    });
}

/** What changed in the results since the poll was last shown, as a
 * sentence for the poll's status line ("Graz: 4 of 8 votes, 50 %"):
 * someone else's vote or closing changes the counts away from the focus.
 * Empty while nothing changed or the counts are hidden. */
export function useResultChanges(poll: Poll): string {
  const resultText = useResultText();
  const [seen, setSeen] = useState(poll);
  const [said, setSaid] = useState('');
  if (seen !== poll) {
    setSeen(poll);
    const before = new Map(seen.options.map((o) => [o.value, o.votes]));
    const changed = poll.countsShown
      ? poll.options.filter((o) => before.get(o.value) !== o.votes)
      : [];
    if (changed.length > 0)
      setSaid(changed.map((o) => `${o.label}: ${resultText(o, poll)}`).join('; '));
  }
  return said;
}
