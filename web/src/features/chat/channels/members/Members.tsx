// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Button,
  Entry,
  EntryList,
  Menu,
  MenuDivider,
  MenuItem,
  Stack,
  StatusPill,
} from '@data-insights-ai/ui';
import { Link } from '@tanstack/react-router';
import { MoreHorizontal, Plus } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { Collection, useCreating } from '../../../../ui/lists/collection';
import { FormDialog } from '../../../../ui/page/dialogs';
import { closingItem, useMenuWithDialog } from '../../../../ui/page/menus';
import { useMe } from '../../../identity';
import { ErrorText } from '../../../../ui/ErrorText';
import { DndMark } from '../../../notify/availability';
import { LinkedGroups } from './LinkedGroups';
import { useAddMembers, useRemoveMember } from './memberQueries';
import { PresenceWords, StatusMark, WithPresence, usePerson, useShownPeople } from '../../presence';
import { type Channel, useKnownGroups, useMembers } from '../..';
import { PeoplePicker } from '../../../people/picker';
import { Avatar, GuestBadge, ProfileCard } from '../../../people/profile';
import { avatarOf, usePeople } from '../../../people/directory';
import './members.css';

/**
 * A conversation's members, in its details' tab and in the members dialog.
 * The actions follow the server's rules (chat's service): any
 * member, or an admin, adds people to a channel that is not archived;
 * owners and admins remove others; members leave. A direct conversation's
 * members are fixed.
 */
export function ChannelMembers({
  channel,
  framed = false,
}: {
  channel: Channel;
  /** The members and the linked groups on cards, as the details' tab shows
   * them; in the dialog, whose title names them, the list without a card. */
  framed?: boolean;
}) {
  const { t } = useTranslation();
  const people = usePeople();
  const name = (id: string) => people(id).displayName;
  const me = useMe().data;
  const members = useMembers(channel.id);
  const shown = useShownPeople(members.data?.map((m) => m.userId) ?? []);
  const remove = useRemoveMember(channel.id);
  const { canAdd, canRemove } = rights(channel, me?.role === 'admin');
  const adding = useCreating();
  const removeMember = useRemoveHandingFocus(remove, members.data);
  const list = (
    <>
      {adding.opened && (
        <AddMembers
          channelId={channel.id}
          members={members.data?.map((m) => m.userId) ?? []}
          onClose={adding.close}
        />
      )}
      {/* Each entry's end, the remove button, centred on the avatar. */}
      <EntryList label={t('chat.members.list')} align="center">
        {members.data?.map((m) => (
          <MemberEntry
            key={m.userId}
            member={m}
            away={shown(m.userId)?.doNotDisturb ?? false}
            name={name(m.userId)}
            self={m.userId === me?.id}
            pending={remove.isPending && remove.variables === m.userId}
            {...(canRemove && m.userId !== me?.id
              ? {
                  onRemove: () => {
                    removeMember(m.userId);
                  },
                }
              : {})}
          />
        ))}
      </EntryList>
      <ErrorText error={remove.error ?? members.error} />
    </>
  );
  return (
    <Stack>
      {framed ? (
        <Collection
          title={t('chat.members.list')}
          newLabel={t('chat.members.add')}
          onNew={canAdd ? adding.start : undefined}
        >
          {list}
        </Collection>
      ) : (
        <>
          {canAdd && (
            <span>
              <Button variant="primary" size="sm" onClick={adding.start}>
                <Plus aria-hidden />
                {t('chat.members.add')}
              </Button>
            </span>
          )}
          {list}
        </>
      )}
      <LinkedGroups channel={channel} me={me} framed={framed} />
    </Stack>
  );
}

/** A member's row: avatar, name over status, the owner's pill, the menu. */
function MemberEntry({
  member: m,
  away,
  name,
  self,
  pending,
  onRemove,
}: {
  member: { userId: string; role: string; groups?: string[] | undefined };
  away: boolean;
  name: string;
  self: boolean;
  pending: boolean;
  onRemove?: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Entry>
      <span className="member-row">
        <MemberName userId={m.userId} away={away} groupIds={m.groups} />
        {m.role === 'owner' && <StatusPill tone="neutral">{t('chat.channel.owner')}</StatusPill>}
        <MemberMenu
          userId={m.userId}
          name={name}
          self={self}
          pending={pending}
          {...(onRemove ? { onRemove } : {})}
        />
      </span>
    </Entry>
  );
}

/** Removes a member; their row goes with the button that had the focus,
 * so the next member's (else the one before) takes it (WCAG 2.4.3). */
function useRemoveHandingFocus(
  remove: ReturnType<typeof useRemoveMember>,
  members: { userId: string }[] | undefined,
) {
  return (id: string) => {
    const ids = members?.map((m) => m.userId) ?? [];
    const at = ids.indexOf(id);
    const next = ids[at + 1] ?? ids[at - 1];
    remove.mutate(id, {
      onSuccess: () => {
        requestAnimationFrame(() => {
          if (next)
            document.querySelector<HTMLElement>(`[data-member="${CSS.escape(next)}"]`)?.focus();
        });
      },
    });
  };
}

/** The linked groups a member came through; none for one added by hand. */
function Through({ groupIds }: { groupIds: string[] | undefined }) {
  const { t } = useTranslation();
  const groups = useKnownGroups() ?? [];
  const handles = (groupIds ?? []).flatMap((id) => {
    const g = groups.find((x) => x.id === id);
    return g ? [`@${g.handle}`] : [];
  });
  if (handles.length === 0) return null;
  return (
    <span className="member-through">
      {t('chat.groupLinks.through', { groups: handles.join(', ') })}
    </span>
  );
}

/** A member: their avatar with presence, their name, which opens their
 * profile card, and under it their status, title (as Slack's and
 * Mattermost's member lists show the position), do not disturb and the
 * groups they came through. */
function MemberName({
  userId,
  away,
  groupIds,
}: {
  userId: string;
  away: boolean;
  groupIds: string[] | undefined;
}) {
  const person = usePeople()(userId);
  const status = usePerson(userId)?.status;
  return (
    <span className="member">
      <WithPresence userId={userId} silent>
        <Avatar {...avatarOf(person)} />
      </WithPresence>
      <span className="member-text">
        <span className="member-name">
          <ProfileCard userId={userId} name={person.displayName}>
            <bdi>{person.displayName}</bdi>
            <PresenceWords userId={userId} />
          </ProfileCard>
          <GuestBadge guest={person.guest} />
        </span>
        <span className="member-meta">
          {status && <StatusMark status={status} withText />}
          {person.title && <span className="member-title">{person.title}</span>}
          <DndMark away={away} />
          <Through groupIds={groupIds} />
        </span>
      </span>
    </span>
  );
}

/** What the caller may do with the members, as the server decides it. */
function rights(channel: Channel, admin: boolean) {
  const fixed = channel.kind === 'direct';
  return {
    fixed,
    canAdd: !fixed && !channel.archived && (channel.role !== undefined || admin),
    canRemove: !fixed && (channel.role === 'owner' || admin),
  };
}

/** A member's actions, as Mattermost's: write to them, their profile, and
 * for owners and admins removing them from the channel. */
function MemberMenu({
  userId,
  name,
  self,
  pending,
  onRemove,
}: {
  userId: string;
  name: string;
  self: boolean;
  /** Their removal is on its way. */
  pending: boolean;
  onRemove?: () => void;
}) {
  const { t } = useTranslation();
  const { open, setOpen, close } = useMenuWithDialog<never>();
  const label = t('chat.members.actions', { name });
  return (
    <Menu
      open={open}
      onOpenChange={setOpen}
      label={label}
      align="end"
      trigger={(props) => (
        <Button
          {...props}
          variant="ghost"
          size="sm"
          iconOnly
          loading={pending}
          data-member={userId}
          aria-label={label}
          title={label}
        >
          <MoreHorizontal aria-hidden />
        </Button>
      )}
    >
      {!self && (
        <MenuItem onSelect={close} render={<Link to="/direct/$userId" params={{ userId }} />}>
          {t('chat.members.message')}
        </MenuItem>
      )}
      <MenuItem onSelect={close} render={<Link to="/people/$userId" params={{ userId }} />}>
        {t('chat.members.profile')}
      </MenuItem>
      {onRemove && (
        <>
          <MenuDivider />
          {closingItem(close)(t('chat.members.removeFromChannel'), onRemove, 'danger')}
        </>
      )}
    </Menu>
  );
}

/** Group values in the picker, apart from people's ids. */
const groupMark = 'group:';

/** Adds members in one dialog: people picked from the directory, without
 * those already in, and groups, whose members join at once. */
function AddMembers({
  channelId,
  members,
  onClose,
}: {
  channelId: string;
  members: string[];
  onClose: () => void;
}) {
  const { t } = useTranslation();
  const [chosen, setChosen] = useState<string[]>([]);
  const groups = useKnownGroups() ?? [];
  const add = useAddMembers(channelId);
  const groupOptions = groups.map((g) => ({
    value: groupMark + g.id,
    label: `@${g.handle} – ${g.displayName}`,
    detail: [t('chat.members.groupCount', { count: g.memberIds.length })],
    marks: [{ label: t('chat.members.groupMark') }],
  }));
  return (
    <FormDialog
      eyebrow={t('chat.members.list')}
      title={t('chat.members.add')}
      submitLabel={t('chat.members.addSubmit')}
      pending={add.isPending}
      canSubmit={chosen.length > 0}
      onClose={onClose}
      onSubmit={() => {
        add.mutate({
          userIds: chosen.filter((v) => !v.startsWith(groupMark)),
          groupIds: chosen
            .filter((v) => v.startsWith(groupMark))
            .map((v) => v.slice(groupMark.length)),
        });
      }}
      done={
        add.data === undefined ? undefined : (
          <p role="status">{t('chat.members.added', { count: add.data })}</p>
        )
      }
    >
      <PeoplePicker
        id={`add-people-${channelId}`}
        label={t('chat.members.addLabel')}
        values={chosen}
        onChange={setChosen}
        exclude={members}
        also={groupOptions}
      />
      <ErrorText error={add.error} />
    </FormDialog>
  );
}
