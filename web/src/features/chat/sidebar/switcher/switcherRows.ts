// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { Channel } from '../..';

/** Where a row of the quick switcher goes. */
export type Destination =
  { to: 'channel'; id: string } | { to: 'person'; id: string } | { to: 'search'; q: string };

export interface Row {
  key: string;
  label: string;
  meta: string;
  go: Destination;
}

export interface RowGroups {
  recent: Row[];
  conversations: Row[];
  others: Row[];
  people: Row[];
}

/** Text as it is compared: lower case, without accents, so "zurich"
 * finds "Zürich". */
const folded = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();

const recentCount = 8;

/** The switcher's rows for what is typed: with nothing, the conversations
 * with the newest activity; else one's conversations, public channels one
 * is not in and people whose name holds it. */
export function switcherRows({
  q,
  mine,
  publicChannels,
  people,
  title,
  meta,
}: {
  q: string;
  mine: Channel[];
  publicChannels: Channel[];
  people: { id: string; displayName: string }[];
  title: (c: Channel) => string;
  meta: (c: Channel) => string;
}): RowGroups {
  const row = (c: Channel): Row => ({
    key: c.id,
    label: title(c),
    meta: meta(c),
    go: { to: 'channel', id: c.id },
  });
  const open = mine.filter((c) => !c.archived);
  const want = folded(q.trim().replace(/^#/, ''));
  if (want === '') {
    const recent = [...open]
      .sort((a, b) => (b.lastActivityAt ?? '').localeCompare(a.lastActivityAt ?? ''))
      .slice(0, recentCount);
    return { recent: recent.map(row), conversations: [], others: [], people: [] };
  }
  const matches = (c: Channel) => folded(title(c)).includes(want);
  const ids = new Set(mine.map((c) => c.id));
  // A direct conversation of two is already the person's row.
  const direct = new Set(
    open.filter((c) => c.kind === 'direct').flatMap((c) => c.directMembers ?? []),
  );
  return {
    recent: [],
    conversations: open.filter(matches).map(row),
    others: publicChannels.filter((c) => !ids.has(c.id) && matches(c)).map(row),
    people: people
      .filter((p) => !direct.has(p.id))
      .map((p) => ({
        key: p.id,
        label: p.displayName,
        meta: '',
        go: { to: 'person', id: p.id },
      })),
  };
}
