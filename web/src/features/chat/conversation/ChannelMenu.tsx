// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Menu,
  MenuDivider,
  MenuItem,
  MenuSubmenu,
  MenuSubmenuDetail,
  Pressable,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { ChevronDown } from 'lucide-react';
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { usePhoneLayout } from '../../../ui/media';
import { closingItem, useMenuWithDialog } from '../../../ui/page/menus';
import { useMe } from '../../identity';
import { slot } from '../../slots';
import { ArchiveChannelDialog, LeaveChannelDialog, manages } from '../channels';
import { PinsDialog, usePins } from '../organizing';
import { useSidebarPlace } from '../sidebar';
import type { Channel } from '..';
import { PartBoundary } from '../../../ui/PartBoundary';
import './conversation.css';
import '../chat.css';

type Dialog = 'pins' | 'leave' | 'archive';

/**
 * A conversation's menu, opened from its name as in Mattermost, built as
 * the account menu is (the design system's `Menu`, groups between rules):
 * the features' items ("Notify me about", a submenu, and Mute), "Move to",
 * a submenu of its place in the sidebar; on a phone, where the header has
 * no room for them, its pinned messages and files; then leaving it, and
 * archiving it for its owners and admins. Members and the details are
 * the header's buttons, so the menu does not repeat them. A dialog an
 * item opens outlives the menu.
 */
export function ChannelMenu({
  channel,
  title,
  me,
  children,
}: {
  channel: Channel;
  title: string;
  me: string;
  /** What the trigger shows: the conversation's name. */
  children: ReactNode;
}) {
  const { t } = useTranslation();
  const m = useMenuWithDialog<Dialog>();
  return (
    <>
      <Menu
        open={m.open}
        onOpenChange={m.setOpen}
        label={t('chat.channelMenu.label', { name: title })}
        align="start"
        trigger={(props) => (
          <Pressable layout="inline" {...props} className="chat-title-trigger">
            {children}
            <ChevronDown aria-hidden className="chat-title-chevron" />
          </Pressable>
        )}
      >
        <Items channel={channel} title={title} me={me} close={m.close} open={m.setDialog} />
      </Menu>
      {m.dialog === 'pins' && <PinsDialog channel={channel} title={title} onClose={m.done} />}
      {m.dialog === 'leave' && (
        <LeaveChannelDialog channel={channel} title={title} onClose={m.done} />
      )}
      {m.dialog === 'archive' && (
        <ArchiveChannelDialog channel={channel} title={title} onClose={m.done} />
      )}
    </>
  );
}

interface ItemsProps {
  channel: Channel;
  title: string;
  me: string;
  close: () => void;
}

function Items({ open, ...props }: ItemsProps & { open: (dialog: Dialog) => void }) {
  const { t } = useTranslation();
  const { channel, close } = props;
  const admin = useMe().data?.role === 'admin';
  const phone = usePhoneLayout();
  const place = useSidebarPlace(channel);
  const item = closingItem(close);
  return (
    <>
      {slot('channelMenu').map(({ Part }, i) => (
        <PartBoundary key={i}>
          <Part {...props} />
        </PartBoundary>
      ))}
      {place.shown && (
        <MenuSubmenu label={t('sidebar.moveTo')} backLabel={t('chat.message.back')}>
          {place.current !== undefined && <MenuSubmenuDetail>{place.current}</MenuSubmenuDetail>}
          {place.items(close)}
        </MenuSubmenu>
      )}
      {phone && <PhoneItems channel={channel} item={item} open={open} close={close} />}
      {place.closeItem(close)}
      {channel.kind !== 'direct' && (
        <Leaving channel={channel} admin={admin} item={item} open={open} />
      )}
    </>
  );
}

/** The pinned messages and the files, which a phone's header has no room
 * for. */
function PhoneItems({
  channel,
  item,
  open,
  close,
}: {
  channel: Channel;
  item: (label: string, run: () => void) => ReactNode;
  open: (dialog: Dialog) => void;
  close: () => void;
}) {
  const { t } = useTranslation();
  const pins = usePins(channel.id).data?.length ?? 0;
  return (
    <>
      <MenuDivider />
      {item(t('chat.channelMenu.pinned', { count: pins }), () => {
        open('pins');
      })}
      <MenuItem
        onSelect={close}
        render={
          <Link
            to="/channels/$channelId/details/$tab"
            params={{ channelId: channel.id, tab: 'files' }}
          />
        }
      >
        {t('chat.channelMenu.files')}
      </MenuItem>
    </>
  );
}

/** Leave for a member, archive or unarchive for its owners and admins. */
function Leaving({
  channel,
  admin,
  item,
  open,
}: {
  channel: Channel;
  admin: boolean;
  item: (label: string, run: () => void, tone?: 'danger') => ReactNode;
  open: (dialog: 'leave' | 'archive') => void;
}) {
  const { t } = useTranslation();
  const member = channel.role !== undefined;
  const manage = manages(channel, admin);
  if (!member && !manage) return null;
  return (
    <>
      <MenuDivider />
      {member &&
        item(t('chat.settings.leave'), () => {
          open('leave');
        })}
      {manage &&
        item(
          t(channel.archived ? 'chat.settings.unarchive' : 'chat.settings.archive'),
          () => {
            open('archive');
          },
          channel.archived ? undefined : 'danger',
        )}
    </>
  );
}
