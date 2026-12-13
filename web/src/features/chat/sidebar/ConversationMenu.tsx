// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { MenuDivider, MenuGroup, MenuItem, SidebarMenuAction } from '@data-insights-ai/ui';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { OptionsMenu } from './OptionsMenu';
import { focusTarget } from './sidebarFocus';
import {
  useEditSidebar,
  useMenuEdit,
  useSidebarSections,
  moveTo,
  type Section,
  sectionKey,
} from './sections';
import type { Channel } from '..';
import { useCloseConversation } from './CloseConversation';

/** The sections a conversation may be in: favorites, one's own, and
 * channels or direct, where it is when placed nowhere else. */
function homes(sections: Section[], channel: Channel): Section[] {
  const own = channel.kind === 'direct' ? 'direct' : 'channels';
  return sections.filter((s) => s.kind === 'favorites' || s.kind === 'custom' || s.kind === own);
}

/** Whether the conversation is in the section: placed there, or in its
 * own kind's section when placed nowhere. */
function placedIn(sections: Section[], channel: Channel, s: Section): boolean {
  return s.kind === 'favorites' || s.kind === 'custom'
    ? s.channelIds.includes(channel.id)
    : !sections.some((x) => x.channelIds.includes(channel.id));
}

/** "Move to" with the sections a conversation may go to, its own checked;
 * Favorites among them, so it is the one way to make it a favorite.
 * `change` applies the new layout. */
function MoveToItems({
  channel,
  sections,
  sectionName,
  change,
}: {
  channel: Channel;
  sections: Section[];
  sectionName: (s: Section) => string;
  change: (edit: (sections: Section[]) => Section[]) => void;
}) {
  const { t } = useTranslation();
  return (
    <MenuGroup label={t('sidebar.moveTo')}>
      {homes(sections, channel).map((s) => (
        <MenuItem
          key={sectionKey(s)}
          checked={placedIn(sections, channel, s)}
          onSelect={() => {
            change((all) => moveTo(all, channel.id, sectionKey(s)));
          }}
        >
          {sectionName(s)}
        </MenuItem>
      ))}
    </MenuGroup>
  );
}

/** A conversation's place in the sidebar, the keyboard's way to what
 * dragging it does; focus then goes to its menu button. */
export function ConversationMenu({
  channel,
  name,
  sections,
  sectionName,
}: {
  channel: Channel;
  name: string;
  sections: Section[];
  sectionName: (s: Section) => string;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const edit = useMenuEdit(() => {
    setOpen(false);
  });
  return (
    <SidebarMenuAction>
      <OptionsMenu
        open={open}
        onOpenChange={setOpen}
        label={t('sidebar.conversationOptions', { name })}
        focusId={focusTarget.conversation(channel.id)}
      >
        <MoveToItems
          channel={channel}
          sections={sections}
          sectionName={sectionName}
          change={(c) => {
            edit(c, focusTarget.conversation(channel.id));
          }}
        />
        <CloseItem
          channel={channel}
          before={() => {
            setOpen(false);
          }}
        />
      </OptionsMenu>
    </SidebarMenuAction>
  );
}

/** The conversation's place for its own menu, in its header: whether it
 * has one (a member, once the sidebar loaded), the section it is in, the
 * "Move to" items, which close the menu before they apply, and closing a
 * direct conversation. */
export function useSidebarPlace(channel: Channel) {
  const { t } = useTranslation();
  const sections = useSidebarSections();
  const { edit } = useEditSidebar();
  const sectionName = (s: Section) => s.name ?? t(`sidebar.kind.${s.kind}`);
  const here = homes(sections, channel).find((s) => placedIn(sections, channel, s));
  return {
    shown: channel.role !== undefined && sections.length > 0,
    current: here ? sectionName(here) : undefined,
    items: (close: () => void) => (
      <MoveToItems
        channel={channel}
        sections={sections}
        sectionName={sectionName}
        change={(c) => {
          close();
          edit(c);
        }}
      />
    ),
    /** "Close conversation" for a direct or group conversation. */
    closeItem: (close: () => void) => <CloseItem channel={channel} before={close} />,
  };
}

/** "Close conversation" for a direct or group conversation (Mattermost's
 * "Close conversation", Slack's "Hide"); nothing for a channel. before
 * closes the menu first. */
function CloseItem({ channel, before }: { channel: Channel; before: () => void }) {
  const { t } = useTranslation();
  const close = useCloseConversation(channel.id);
  if (channel.kind !== 'direct') return null;
  return (
    <>
      <MenuDivider />
      <MenuItem
        onSelect={() => {
          before();
          close();
        }}
      >
        {t('sidebar.close')}
      </MenuItem>
    </>
  );
}
