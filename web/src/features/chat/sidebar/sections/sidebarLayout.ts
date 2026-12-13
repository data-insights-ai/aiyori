// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../../api/schema.gen';
import type { Channel } from '../..';

export type Section = components['schemas']['SidebarSection'];
export type SectionSort = Section['sort'];

/** One section as the sidebar shows it: its conversations in its order.
 * `unreads` marks the section of unread conversations, which the person
 * does not arrange (withUnreads). */
export interface Arranged {
  key: string;
  section: Section;
  channels: Channel[];
  unreads?: true;
}

/** What names a section: a custom one's id, else its kind. */
export const sectionKey = (s: Section) => s.id ?? s.kind;

/** The sidebar of a person who never changed it, as the server has it. */
export const defaultSections: Section[] = (['favorites', 'channels', 'direct'] as const).map(
  (kind) => ({ kind, collapsed: false, sort: 'alphabetical', channelIds: [] }),
);

/** Whether something is unread in a conversation: a message, or a mention
 * of the reader or of everyone. */
export const hasUnread = (c: Channel) =>
  c.unread === true || (c.mentionCount ?? 0) + (c.broadcastCount ?? 0) > 0;

/** The conversations in a section's order: newest activity first, by
 * name, or unread first and then by name. */
export function sortChannels(
  list: Channel[],
  sort: SectionSort,
  title: (c: Channel) => string,
): Channel[] {
  const byTitle = (a: Channel, b: Channel) => title(a).localeCompare(title(b));
  const out = [...list];
  if (sort === 'recent')
    return out.sort(
      (a, b) => (b.lastActivityAt ?? '').localeCompare(a.lastActivityAt ?? '') || byTitle(a, b),
    );
  if (sort === 'unread')
    return out.sort((a, b) => Number(hasUnread(b)) - Number(hasUnread(a)) || byTitle(a, b));
  return out.sort(byTitle);
}

/** Every section with its conversations: favorites and custom sections
 * hold theirs, channels the channels placed nowhere else that are not
 * archived, direct the direct conversations placed nowhere else. */
export function arrange(
  sections: Section[],
  channels: Channel[],
  title: (c: Channel) => string,
): Arranged[] {
  const byId = new Map(channels.map((c) => [c.id, c]));
  const placed = new Set(sections.flatMap((s) => s.channelIds));
  const rest = channels.filter((c) => !placed.has(c.id));
  const of = (s: Section): Channel[] => {
    if (s.kind === 'channels') return rest.filter((c) => c.kind !== 'direct' && !c.archived);
    if (s.kind === 'direct') return rest.filter((c) => c.kind === 'direct');
    return s.channelIds.flatMap((id) => byId.get(id) ?? []);
  };
  return sections.map((s) => ({
    key: sectionKey(s),
    section: s,
    channels: sortChannels(of(s), s.sort, title),
  }));
}

/** The conversations in the order the sidebar shows them, those of
 * collapsed sections left out except the open one, which stays shown. */
export function shownOrder(arranged: Arranged[], openId: string | undefined): Channel[] {
  return arranged.flatMap((a) =>
    a.section.collapsed ? a.channels.filter((c) => c.id === openId) : a.channels,
  );
}

const without = (s: Section, channelId: string): Section => ({
  ...s,
  channelIds: s.channelIds.filter((id) => id !== channelId),
});

/** Moves a conversation into the section of key, out of the one it was
 * in; to channels or direct means placed nowhere else. */
export function moveTo(sections: Section[], channelId: string, key: string): Section[] {
  return sections.map((s) => {
    const rest = without(s, channelId);
    const holds = s.kind === 'favorites' || s.kind === 'custom';
    return sectionKey(s) === key && holds
      ? { ...rest, channelIds: [...rest.channelIds, channelId] }
      : rest;
  });
}

/** Moves the section of key by delta places, staying within the list. */
export function moveSection(sections: Section[], key: string, delta: number): Section[] {
  const from = sections.findIndex((s) => sectionKey(s) === key);
  return placeSection(sections, key, from + delta);
}

/** Puts the section of key at index (clamped), the others keeping their
 * order: what dropping a section does. */
export function placeSection(sections: Section[], key: string, index: number): Section[] {
  const moving = sections.find((s) => sectionKey(s) === key);
  if (!moving) return sections;
  const others = sections.filter((s) => s !== moving);
  const at = Math.max(0, Math.min(index, others.length));
  return [...others.slice(0, at), moving, ...others.slice(at)];
}

/** Changes the section of key. */
export function change(sections: Section[], key: string, patch: Partial<Section>): Section[] {
  return sections.map((s) => (sectionKey(s) === key ? { ...s, ...patch } : s));
}

/** Adds a section of one's own after favorites, with what the server
 * names it: no id until it is stored. */
export function addSection(sections: Section[], name: string): Section[] {
  const at = sections.findIndex((s) => s.kind === 'favorites') + 1;
  const added: Section = {
    kind: 'custom',
    name,
    collapsed: false,
    sort: 'alphabetical',
    channelIds: [],
  };
  return [...sections.slice(0, at), added, ...sections.slice(at)];
}

/** Removes a custom section; its conversations go back to channels or
 * direct. */
export const removeSection = (sections: Section[], key: string) =>
  sections.filter((s) => s.kind !== 'custom' || sectionKey(s) !== key);

/** Whether a conversation goes to the unread section: unread, and a muted
 * one only with a mention of the person, as in Mattermost and Slack. */
export function goesToUnreads(c: Channel, muted: ReadonlySet<string>): boolean {
  return muted.has(c.id) ? (c.mentionCount ?? 0) > 0 : hasUnread(c);
}

/** The sections with an "Unreads" section first that takes every unread
 * conversation out of its own, newest activity first; `keep`, the open
 * conversation when it was unread as it opened (openedNow), stays there
 * while it is open, so reading it does not move it under the pointer. Without unread conversations there is no such section. */
export function withUnreads(
  arranged: Arranged[],
  muted: ReadonlySet<string>,
  keep: string | undefined,
): Arranged[] {
  const goes = (c: Channel) => c.id === keep || goesToUnreads(c, muted);
  const unread = arranged.flatMap((a) => a.channels).filter(goes);
  if (unread.length === 0) return arranged;
  const section: Section = {
    kind: 'custom',
    collapsed: false,
    sort: 'recent',
    channelIds: unread.map((c) => c.id),
  };
  const first: Arranged = {
    key: 'unreads',
    section,
    channels: sortChannels(unread, 'recent', () => ''),
    unreads: true,
  };
  return [first, ...arranged.map((a) => ({ ...a, channels: a.channels.filter((c) => !goes(c)) }))];
}

/** The open conversation and whether it was unread as it opened. */
export interface Opened {
  id: string | undefined;
  unread: boolean;
}

/** Opened after a render: unchanged while the same conversation stays
 * open, else the newly open one, once the list has it, with whether it
 * goes to Unreads now. A read one opened stays where it is. */
export function openedNow(
  previous: Opened,
  openId: string | undefined,
  channels: Channel[],
  muted: ReadonlySet<string>,
): Opened {
  if (previous.id === openId) return previous;
  const c = channels.find((x) => x.id === openId);
  if (openId !== undefined && c === undefined) return previous;
  return { id: openId, unread: c !== undefined && goesToUnreads(c, muted) };
}
