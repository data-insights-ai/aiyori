// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  SidebarGroup,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
} from '@data-insights-ai/ui';
import { Link, useRouterState } from '@tanstack/react-router';
import { Bookmark } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useTitle, type Channel, useMyChannels } from '..';
import { slot } from '../../slots';
import { QuickSwitcher } from './switcher';
import {
  arrange,
  type Opened,
  openedNow,
  shownOrder,
  withUnreads,
  useHideConversation,
  useSidebarSections,
} from './sections';
import { SidebarSections } from './SidebarSections';
import { ThreadsNav } from '../threads';
import { useActivity } from '../presence';
import { useConversationKeys } from './useConversationKeys';
import { useMuted } from './useMuted';
import { usePreferenceValues } from '../../people/preferences';
import { Avatar } from '../../people/profile';
import { avatarOf, usePeople } from '../../people/directory';
import { PartBoundary } from '../../../ui/PartBoundary';
import '../chat.css';

/** The sidebar's conversations: followed threads, saved messages and
 * what is kept for later (drafts, scheduled messages, reminders), then the
 * person's sections (favorites, their own, channels, direct messages)
 * in their order, each by name with its unread count and, for a direct
 * message with one other person, their presence; and the ways to find or
 * start more; unread ones first in a section of their own when the person
 * groups them. It also holds the quick switcher (Ctrl+K) and Alt+Up/Down. */
export function ConversationNav({ me }: { me: string }) {
  const { t } = useTranslation();
  // The sidebar is there while one is signed in: presence follows what one does.
  useActivity();
  const title = useTitle();
  const mine = useMyChannels();
  const sections = useSidebarSections();
  const path = useRouterState({ select: (s) => s.location.pathname });
  const openId = /^\/channels\/([^/]+)$/.exec(path)?.[1];
  const shown = useShownConversations(mine.data, openId);
  const muted = useMuted();
  const sorted = arrange(sections, shown, (c) => title(c, me));
  // Unread ones on top when the person asked for it, live as the list
  // refetches on each message and read.
  const keep = useKeptUnread(openId, shown, muted);
  const arranged = usePreferenceValues().unreadSection ? withUnreads(sorted, muted, keep) : sorted;
  useConversationKeys(shownOrder(arranged, openId), openId);

  return (
    <>
      <ThreadsNav />
      <SidebarGroup>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              label={t('navigation.saved')}
              active={path === '/saved'}
              render={<Link to="/saved" />}
            >
              <Bookmark />
            </SidebarMenuButton>
          </SidebarMenuItem>
          {slot('sidebar').map((Item, i) => (
            <PartBoundary key={i}>
              <Item />
            </PartBoundary>
          ))}
        </SidebarMenu>
      </SidebarGroup>
      <SidebarSections
        arranged={arranged}
        ctx={{
          me,
          path,
          name: (c) => title(c, me).replace(/^#/, ''),
          isNotes: (c) => isNotes(c, me),
          // The notes to self are there before they are opened: the item
          // opens them through /direct/$userId.
          notes: mine.data && <OpenNotes key="notes" me={me} active={path === `/direct/${me}`} />,
        }}
      />
      <QuickSwitcher me={me} />
    </>
  );
}

/** Whether a direct conversation is the notes to self: oneself, and only
 * oneself, in it (a conversation without members listed is none). */
function isNotes(c: Channel, me: string) {
  const members = c.directMembers ?? [];
  return c.kind === 'direct' && members.length > 0 && members.every((id) => id === me);
}

/** The notes to self before they were first opened. */
function OpenNotes({ me, active }: { me: string; active: boolean }) {
  const { t } = useTranslation();
  const person = usePeople()(me);
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        label={t('chat.direct.self', { name: person.displayName })}
        active={active}
        render={<Link to="/direct/$userId" params={{ userId: me }} />}
      >
        <span className="nav-person">
          <Avatar {...avatarOf(person)} size={16} />
        </span>
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
}

/** The conversations the sidebar lists: those the person closed are left
 * out, except the open one. Opening a closed one shows it again, as in
 * Mattermost and Slack (showConversation); one open here that another
 * device closes stays closed: it only shows while it is open. */
function useShownConversations(mine: Channel[] | undefined, openId: string | undefined) {
  const { mutate } = useHideConversation();
  const decided = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (!mine || openId === decided.current) return;
    decided.current = openId;
    if (mine.some((c) => c.id === openId && c.hidden === true) && openId)
      mutate({ channelId: openId, hidden: false });
  }, [mine, openId, mutate]);
  return (mine ?? []).filter((c) => c.hidden !== true || c.id === openId);
}

/** The open conversation while it stays in Unreads: only when it was
 * unread as it opened, so opening a read one does not move it there. */
function useKeptUnread(
  openId: string | undefined,
  channels: Channel[],
  muted: ReadonlySet<string>,
): string | undefined {
  const [opened, setOpened] = useState<Opened>({ id: undefined, unread: false });
  const next = openedNow(opened, openId, channels, muted);
  if (next !== opened) setOpened(next);
  return next.id === openId && next.unread ? openId : undefined;
}
