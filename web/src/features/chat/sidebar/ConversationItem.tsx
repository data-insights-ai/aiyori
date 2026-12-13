// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { SidebarMenuButton, SidebarMenuItem } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { Hash, Lock, PencilLine, UserRound, Users } from 'lucide-react';
import { type TFunction } from 'i18next';
import type { DragEvent, ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { unreadWords } from '../channels';
import { type PresenceState, usePerson } from '../presence';
import type { Channel } from '..';
import { Avatar } from '../../people/profile';
import { avatarOf, usePeople } from '../../people/directory';
import '../chat.css';

/** A channel's kind, or the other person's avatar in a direct
 * conversation of two, with their presence as a dot on it. */
function ChannelIcon({
  channel: c,
  other,
  presence,
}: {
  channel: Channel;
  other: string | undefined;
  presence: PresenceState | undefined;
}) {
  const people = usePeople();
  if (other)
    return (
      <span className="nav-person">
        <Avatar {...avatarOf(people(other))} size={16} />
        {presence && <span className={`presence-dot is-${presence}`} aria-hidden="true" />}
      </span>
    );
  if (c.kind === 'private') return <Lock />;
  if (c.kind === 'public') return <Hash />;
  return (c.directMembers?.length ?? 0) > 2 ? <Users /> : <UserRound />;
}

/** Dimmed for a muted or read-only conversation, bold for an unread one. */
const toneOf = (dim: boolean, unread: boolean) =>
  dim ? 'is-muted' : unread ? 'is-unread' : undefined;

const count = (n: number) => (n >= 100 ? '99+' : String(n));

/** The badge: mentions, marked @ and in the alert tone, else unread
 * messages in the neutral one. */
function badgeOf(unread: number, mentions: number) {
  if (mentions > 0) return { badge: `@${count(mentions)}`, badgeTone: 'alert' as const };
  if (unread > 0) return { badge: count(unread), badgeTone: 'neutral' as const };
  return {};
}

/** The item's description: a read-only conversation, what the badge
 * counts, the other person's presence and a draft, in words. */
function description(
  t: TFunction,
  d: {
    unread: number;
    news: boolean;
    mentions: number;
    presence: PresenceState | undefined;
    draft: boolean;
    deactivated: boolean;
  },
): string {
  return [
    ...(d.deactivated ? [t('chat.direct.deactivatedMark')] : []),
    ...unreadWords(t, d.unread, d.news),
    ...(d.mentions > 0 ? [t('navigation.mentions', { count: d.mentions })] : []),
    ...(d.presence ? [t(`people.presence.${d.presence}`)] : []),
    ...(d.draft ? [t('schedule.nav.draft')] : []),
  ].join(', ');
}

/** The other person of a direct conversation of two, oneself in the notes
 * to self; none for a group. */
function directPartner(c: Channel, me: string): string | undefined {
  if (c.kind !== 'direct') return undefined;
  const others = (c.directMembers ?? []).filter((id) => id !== me);
  if (others.length === 0) return me;
  return others.length === 1 ? others[0] : undefined;
}

/** One conversation in the sidebar. The icon says what it is, or shows
 * the other person of a direct message with their presence; the badge
 * counts mentions or unread messages. Their words are the description, so
 * the visible name stays the accessible one (WCAG 2.5.3). A draft shows as
 * a pencil in place of the icon while one is not in the conversation; its
 * word joins the description. It is dragged to another section, and its
 * menu, beside it, moves it from the keyboard. */
export function ConversationItem({
  channel: c,
  me,
  name,
  active,
  muted,
  drafted,
  onDragStart,
  menu,
}: {
  channel: Channel;
  me: string;
  name: string;
  active: boolean;
  muted: boolean;
  drafted: boolean;
  onDragStart: (event: DragEvent) => void;
  menu: ReactNode;
}) {
  const { t } = useTranslation();
  const other = directPartner(c, me);
  const presence = usePerson(other)?.state;
  // A direct conversation counts its unread messages; a channel says only
  // whether it has any.
  const unread = c.unreadCount ?? 0;
  const news = c.unread === true;
  const draft = drafted && !active;
  // A mention of everyone is a mention of the reader here too.
  const mentions = (c.mentionCount ?? 0) + (c.broadcastCount ?? 0);
  const said = description(t, {
    unread,
    news,
    mentions,
    presence: other ? presence : undefined,
    draft: drafted && !active,
    deactivated: c.deactivated === true,
  });
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        label={name}
        {...(said === '' ? {} : { 'aria-describedby': `said-${c.id}` })}
        active={active}
        className={toneOf(muted || c.deactivated === true, news || mentions > 0)}
        {...badgeOf(unread, mentions)}
        render={<Link to="/channels/$channelId" params={{ channelId: c.id }} />}
        draggable
        onDragStart={onDragStart}
      >
        {draft ? (
          <PencilLine />
        ) : (
          <ChannelIcon channel={c} other={other} presence={other ? presence : undefined} />
        )}
      </SidebarMenuButton>
      {menu}
      {said !== '' && (
        <span hidden id={`said-${c.id}`}>
          {said}
        </span>
      )}
    </SidebarMenuItem>
  );
}
