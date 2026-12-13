// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { Button, StatusPill } from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { ArrowLeft, Info, Lock, Paperclip, Pin, UserRound, Users } from 'lucide-react';
import { type ReactElement, type ReactNode, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { DndMark } from '../../notify/availability';
import { ObserverMark, MembersDialog, useFileCount } from '../channels';
import { PinsDialog, usePins } from '../organizing';
import { slot } from '../../slots';
import { type Channel, useMembers } from '..';
import { useShownPeople } from '../presence';
import { ChannelMenu } from './ChannelMenu';
import { useUpClick } from '../../../ui/navigation/backStack';
import { PartBoundary } from '../../../ui/PartBoundary';
import '../chat.css';
import './conversation.css';

/** The conversation's name, which opens its menu (ChannelMenu), and topic
 * above its messages, with its members and its details page
 * (ChannelDetailsRoute) a press away; all else is in the menu or the
 * details. */
export function ChannelHeader({
  channel,
  title,
  me,
}: {
  channel: Channel;
  title: string;
  me: string;
}) {
  const { t } = useTranslation();
  const up = useUpClick();
  const [dialog, setDialog] = useState<'members' | 'pins'>();
  const close = () => {
    setDialog(undefined);
  };
  return (
    <header className="chat-head">
      {/* On a phone the conversation fills the screen; this goes back to
          the list (PhoneHome), back when it came from there (backStack.ts). */}
      <Button
        variant="ghost"
        size="sm"
        iconOnly
        className="chat-back"
        aria-label={t('chat.channel.back')}
        title={t('chat.channel.back')}
        render={<Link to="/" replace onClick={up} />}
      >
        <ArrowLeft aria-hidden />
      </Button>
      <div className="chat-head-text">
        <ChannelTitle channel={channel} title={title} me={me} />
        {channel.topic && <p className="chat-topic">{channel.topic}</p>}
      </div>
      <div className="chat-head-actions">
        <HeadActions channel={channel} open={setDialog} />
      </div>
      {dialog === 'members' && <MembersDialog channel={channel} title={title} onClose={close} />}
      {dialog === 'pins' && <PinsDialog channel={channel} title={title} onClose={close} />}
    </header>
  );
}

/** The header's quick icons, each with its count: the members, the
 * pinned messages and the files; then the details. Each name begins with
 * the count it shows (WCAG 2.5.3, label in name). */
function HeadActions({
  channel,
  open,
}: {
  channel: Channel;
  open: (dialog: 'members' | 'pins') => void;
}) {
  const { t } = useTranslation();
  const members = useMembers(channel.id).data?.length;
  const pins = usePins(channel.id).data?.length;
  const files = useFileCount(channel.id).data;
  const fileCount =
    files && (files.more ? t('chat.channel.atLeast', { count: files.count }) : String(files.count));
  const quick = (
    icon: ReactNode,
    count: string | undefined,
    label: string,
    props: { className?: string; onClick?: () => void; render?: ReactElement },
  ) => (
    <Button
      variant="ghost"
      size="sm"
      aria-label={label}
      title={label}
      {...props}
      className={`chat-quick ${props.className ?? ''}`}
    >
      {icon}
      {count !== undefined && <span aria-hidden>{count}</span>}
    </Button>
  );
  const to = {
    to: '/channels/$channelId/details/$tab',
    params: { channelId: channel.id },
  } as const;
  return (
    <>
      {members !== undefined &&
        quick(
          <Users aria-hidden />,
          String(members),
          t('chat.channel.members', { count: members }),
          {
            onClick: () => {
              open('members');
            },
          },
        )}
      {quick(
        <Pin aria-hidden />,
        pins === undefined ? undefined : String(pins),
        t('chat.channel.pinned', { count: pins ?? 0 }),
        {
          className: 'is-more',
          onClick: () => {
            open('pins');
          },
        },
      )}
      {quick(
        <Paperclip aria-hidden />,
        fileCount,
        files === undefined
          ? t('chat.channel.filesPlain')
          : t(files.more ? 'chat.channel.filesAtLeast' : 'chat.channel.files', {
              count: files.count,
            }),
        {
          className: 'is-more',
          render: <Link {...to} params={{ ...to.params, tab: 'files' }} />,
        },
      )}
      {quick(<Info aria-hidden />, undefined, t('chat.details.open'), {
        render: <Link to="/channels/$channelId/details" params={{ channelId: channel.id }} />,
      })}
    </>
  );
}

/** The kind's icon before the name. An encrypted channel's lock is named
 * and has a tooltip: on a phone it is the only mark the header has room
 * for (its flags are hidden), and the encryption feature's badge beside it
 * is only seen. */
function TitleIcon({ Icon, encrypted }: { Icon: typeof Lock | undefined; encrypted: boolean }) {
  const { t } = useTranslation();
  if (!encrypted) return Icon && <Icon aria-hidden className="chat-title-icon" />;
  const label = t('chat.kind.encrypted');
  return (
    <span role="img" aria-label={label} title={label} className="chat-title-lock">
      <Lock aria-hidden className="chat-title-icon" />
    </span>
  );
}

/** The conversation's heading: its kind and name, which open its menu,
 * then its flags (an assistant that reads it, and what features mark,
 * among them) and, in a direct conversation of two, whether the other does
 * not want to be disturbed. */
function ChannelTitle({ channel, title, me }: { channel: Channel; title: string; me: string }) {
  const { t } = useTranslation();
  const others = (channel.directMembers ?? []).filter((id) => id !== me);
  const shown = useShownPeople(others);
  // A channel's name starts with "#", so a public one needs no icon; a
  // private one's lock is heard as a word, as a pill beside it would repeat it.
  // A conversation of more than two shows a group, as in the sidebar.
  const direct = others.length > 1 ? Users : UserRound;
  const Icon = channel.kind === 'direct' ? direct : channel.kind === 'private' ? Lock : undefined;
  return (
    <h1 id="channel-title" className="chat-title" tabIndex={-1}>
      <ChannelMenu channel={channel} title={title} me={me}>
        <TitleIcon Icon={Icon} encrypted={channel.encrypted} />
        <span>{title}</span>
      </ChannelMenu>
      {channel.kind === 'private' && (
        <span className="visually-hidden">{t('chat.kind.privateShort')}</span>
      )}
      {channel.archived && (
        <span className="chat-archived">
          <StatusPill tone="warn">{t('chat.channel.archived')}</StatusPill>
        </span>
      )}
      {channel.deactivated && (
        <StatusPill tone="warn">{t('chat.direct.deactivatedMark')}</StatusPill>
      )}
      <ObserverMark channel={channel} />
      {slot('channelHeader').map(({ Part }, i) => (
        <PartBoundary key={i}>
          <Part channel={channel} title={title} me={me} />
        </PartBoundary>
      ))}
      {others.length === 1 && <DndMark away={shown(others[0] ?? '')?.doNotDisturb ?? false} />}
    </h1>
  );
}
