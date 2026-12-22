// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  SidebarGroup,
  SidebarGroupAction,
  SidebarGroupLabel,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  useSidebar,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { Compass, Plus, SquarePen } from 'lucide-react';
import { type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useIsGuest, useMe } from '../../identity';
import { ErrorText } from '../../../ui/ErrorText';
import { slot } from '../../slots';
import { NewDirectDialog } from '../channels';
import {
  AddChannelsMenu,
  SectionMenu,
  SectionNameDialog,
  addSection,
  type Arranged,
  change,
  moveTo,
  placeSection,
  type Section,
  useEditSidebar,
  useSidebarError,
} from './sections';
import { ConversationItem } from './ConversationItem';
import { ConversationMenu } from './ConversationMenu';
import type { Channel } from '..';
import { SidebarFocus, usePendingFocus } from './sidebarFocus';
import { useMuted } from './useMuted';
import './sidebar.css';

// What a drag carries: a conversation's id or a section's key.
const conversationType = 'application/x-aiyori-conversation';
const sectionType = 'application/x-aiyori-section';

/** What the sidebar's sections need from the page around them. */
export interface SectionsContext {
  me: string;
  path: string;
  /** The conversation's name without its #. */
  name: (c: Channel) => string;
  /** The direct section's first item: the notes to self, or the link
   * that opens them before they exist. */
  notes: ReactNode;
  isNotes: (c: Channel) => boolean;
}

/** The person's sections in their order, each with its heading, which
 * collapses it and is dragged to move it, and its menu; conversations are
 * dragged onto a section to move them there. Menus do both from the
 * keyboard. */
export function SidebarSections({ arranged, ctx }: { arranged: Arranged[]; ctx: SectionsContext }) {
  const { t } = useTranslation();
  const { edit } = useEditSidebar();
  const failed = useSidebarError();
  const [adding, setAdding] = useState(false);
  // The unread section is no section of the person's: nothing moves there.
  const unreads = arranged.find((a) => a.unreads);
  const own = arranged.filter((a) => !a.unreads);
  const sections = own.map((a) => a.section);
  const focusAfter = usePendingFocus(JSON.stringify(sections));
  const sectionName = (s: Section) => s.name ?? t(`sidebar.kind.${s.kind}`);
  const item = useItem(ctx, sections, sectionName);
  return (
    <SidebarFocus value={focusAfter}>
      {unreads && (
        <UnreadsGroup name={t('sidebar.kind.unreads')}>{unreads.channels.map(item)}</UnreadsGroup>
      )}
      {own.map((a, index) => (
        <SectionGroup
          key={a.key}
          arranged={a}
          name={sectionName(a.section)}
          index={index}
          count={own.length}
          after={(own[index + 1] ?? own[index - 1] ?? a).key}
          onDrop={(data) => {
            const channelId = data.getData(conversationType);
            const moved = data.getData(sectionType);
            if (channelId) edit((s) => moveTo(s, channelId, a.key));
            else if (moved) edit((s) => placeSection(s, moved, index));
          }}
        >
          {sectionItems(a, ctx, item)}
        </SectionGroup>
      ))}
      <div className="nav-section-add">
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton
              label={t('sidebar.add')}
              aria-haspopup="dialog"
              onClick={() => {
                setAdding(true);
              }}
            >
              <Plus />
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
        <ErrorText
          error={failed?.error ?? null}
          invalid={t('sidebar.invalid')}
          conflict={failed?.closing ? t('sidebar.closeConflict') : t('sidebar.conflict')}
        />
      </div>
      {adding && (
        <SectionNameDialog
          title={t('sidebar.add')}
          onSave={(name) => {
            edit((s) => addSection(s, name));
          }}
          onClose={() => {
            setAdding(false);
          }}
        />
      )}
    </SidebarFocus>
  );
}

/** A section's items: collapsed, only the open conversation; else its
 * conversations, the notes to self first in direct, as in Slack, then
 * the ways to find more. */
function sectionItems(a: Arranged, ctx: SectionsContext, item: (c: Channel) => ReactNode) {
  if (a.section.collapsed)
    return a.channels.filter((c) => ctx.path === `/channels/${c.id}`).map(item);
  const notes = a.section.kind === 'direct' ? a.channels.find(ctx.isNotes) : undefined;
  const first = a.section.kind === 'direct' ? [notes ? item(notes) : ctx.notes] : [];
  return (
    <>
      {first}
      {a.channels.filter((c) => c !== notes).map(item)}
      <SectionExtras kind={a.section.kind} path={ctx.path} />
    </>
  );
}

/** The ways to find more channels or start a direct message, below their
 * sections; a guest finds no channels to join (docs/explanation/guests.md). */
function SectionExtras({ kind, path }: { kind: Section['kind']; path: string }) {
  const { t } = useTranslation();
  const guest = useIsGuest();
  if (kind === 'channels' && !guest)
    return (
      <SidebarMenuItem>
        <SidebarMenuButton
          label={t('navigation.browse')}
          active={path === '/channels'}
          render={<Link to="/channels" />}
        >
          <Compass />
        </SidebarMenuButton>
      </SidebarMenuItem>
    );
  if (kind === 'direct') return <NewDirect />;
  return null;
}

/** One section, the design system's collapsible `SidebarGroup`: its
 * heading collapses or opens it and is dragged to move it, its menu has
 * the rest, and it takes the conversations and sections dropped on it. */
function SectionGroup({
  arranged: a,
  name,
  index,
  count,
  after,
  onDrop,
  children,
}: {
  arranged: Arranged;
  name: string;
  index: number;
  count: number;
  /** The section that takes focus when this one is deleted. */
  after: string;
  onDrop: (data: DataTransfer) => void;
  children: ReactNode;
}) {
  const { edit } = useEditSidebar();
  // The collapsed rail shows the name alone: no menu the keyboard would
  // stop on unseen.
  const { expanded, mobile } = useSidebar();
  const guest = useIsGuest();
  return (
    <SidebarGroup
      collapsed={a.section.collapsed}
      onCollapsedChange={(collapsed) => {
        edit((s) => change(s, a.key, { collapsed }));
      }}
      dropTypes={[conversationType, sectionType]}
      onDrop={onDrop}
    >
      <SidebarGroupLabel dragType={sectionType} dragValue={a.key}>
        {name}
      </SidebarGroupLabel>
      {(expanded || mobile) && (
        <SidebarGroupAction>
          {a.section.kind === 'channels' && !guest && <AddChannelsMenu />}
          <SectionMenu
            sectionKey={a.key}
            section={a.section}
            name={name}
            first={index === 0}
            last={index === count - 1}
            after={after}
          />
        </SidebarGroupAction>
      )}
      <SidebarMenu>{children}</SidebarMenu>
    </SidebarGroup>
  );
}

/** The unread conversations on top (the unread section preference): the
 * heading collapses it for this visit, and it has no menu and takes no
 * drops, as the person does not arrange it. */
function UnreadsGroup({ name, children }: { name: string; children: ReactNode }) {
  const [collapsed, setCollapsed] = useState(false);
  return (
    <SidebarGroup collapsed={collapsed} onCollapsedChange={setCollapsed}>
      <SidebarGroupLabel>{name}</SidebarGroupLabel>
      <SidebarMenu>{children}</SidebarMenu>
    </SidebarGroup>
  );
}

/** What draws one conversation of a section, with its menu. */
function useItem(ctx: SectionsContext, sections: Section[], sectionName: (s: Section) => string) {
  const muted = useMuted();
  const drafted = useDrafted();
  return (c: Channel) => (
    <ConversationItem
      key={c.id}
      channel={c}
      me={ctx.me}
      name={ctx.name(c)}
      active={ctx.path === `/channels/${c.id}`}
      muted={muted.has(c.id)}
      drafted={drafted.has(c.id)}
      onDragStart={(event) => {
        event.dataTransfer.setData(conversationType, c.id);
      }}
      menu={
        <ConversationMenu
          channel={c}
          name={ctx.name(c)}
          sections={sections}
          sectionName={sectionName}
        />
      }
    />
  );
}

/** "New message" under the direct messages: a side panel to pick the
 * people, as Mattermost's and Slack's. */
function NewDirect() {
  const { t } = useTranslation();
  const me = useMe().data?.id ?? '';
  const [open, setOpen] = useState(false);
  return (
    <SidebarMenuItem>
      <SidebarMenuButton
        label={t('navigation.newDirect')}
        aria-haspopup="dialog"
        onClick={() => {
          setOpen(true);
        }}
      >
        <SquarePen />
      </SidebarMenuButton>
      {open && (
        <NewDirectDialog
          me={me}
          onClose={() => {
            setOpen(false);
          }}
        />
      )}
    </SidebarMenuItem>
  );
}

/** The conversations a feature says hold a draft (slot draftedChannels). */
function useDrafted(): ReadonlySet<string> {
  const sets = slot('draftedChannels').map((drafted) => drafted());
  return new Set(sets.flatMap((s) => [...s]));
}
