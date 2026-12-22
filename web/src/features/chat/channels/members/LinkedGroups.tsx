// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import {
  Badge,
  Button,
  Checkbox,
  Entry,
  EntryEnd,
  EntryList,
  Select,
  Stack,
  Toolbar,
} from '@data-insights-ai/ui';
import { LinkBroken } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useKnownGroups } from '../..';
import { ErrorText } from '../../../../ui/ErrorText';
import type { Channel } from '../..';
import { Collection } from '../../../../ui/lists/collection';
import { useChannelGroups, useLinkGroup, useUnlinkGroup } from './groupLinkQueries';
import '../channels.css';

/**
 * The groups linked to a channel (docs/explanation/user-groups.md): a member of one joins the
 * channel and leaves it with the group; one added by hand stays. An admin
 * links any group, a public channel's owner too, a private channel's
 * owner only a group they manage; owners and admins unlink. Only an admin
 * sets a default link, which only an admin removes. A direct conversation
 * links none.
 */
export function LinkedGroups({
  channel,
  me,
  framed = false,
}: {
  channel: Channel;
  me: { id: string; role: string } | null | undefined;
  /** On a card of its own, as the details' tab shows it. */
  framed?: boolean;
}) {
  const { admin, may, only } = rights(channel, me);
  const { t } = useTranslation();
  const heading = useId();
  const links = useChannelGroups(channel.id);
  const unlink = useUnlinkGroup(channel.id);
  if (channel.kind === 'direct') return null;
  const content = (
    <Stack>
      {links.data?.length === 0 && <p>{t('chat.groupLinks.none')}</p>}
      <EntryList label={t('chat.groupLinks.title')}>
        {links.data?.map((l) => (
          <Entry key={l.groupId}>
            <span className="entry-named">
              <bdi>{l.name}</bdi>
              {l.default && <Badge tone="neutral">{t('chat.groupLinks.default')}</Badge>}
            </span>
            <EntryEnd>
              {may && (admin || !l.default) && (
                <Button
                  variant="ghost"
                  size="sm"
                  iconOnly
                  aria-label={t('chat.groupLinks.unlink', { name: l.name })}
                  title={t('chat.groupLinks.unlink', { name: l.name })}
                  loading={unlink.isPending && unlink.variables === l.groupId}
                  onClick={() => {
                    unlink.mutate(l.groupId);
                  }}
                >
                  <LinkBroken aria-hidden />
                </Button>
              )}
            </EntryEnd>
          </Entry>
        ))}
      </EntryList>
      {may && (
        <LinkForm
          channelId={channel.id}
          admin={admin}
          linked={links.data?.map((l) => l.groupId) ?? []}
          {...(only === undefined ? {} : { managedBy: only })}
        />
      )}
      <ErrorText error={unlink.error ?? links.error} />
    </Stack>
  );
  if (framed)
    return (
      <Collection title={t('chat.groupLinks.title')} note={t('chat.groupLinks.hint')}>
        {content}
      </Collection>
    );
  return (
    <section aria-labelledby={heading}>
      <Stack>
        <h3 id={heading}>{t('chat.groupLinks.title')}</h3>
        <p>{t('chat.groupLinks.hint')}</p>
        {content}
      </Stack>
    </section>
  );
}

/** What the caller may do with the links: an admin anything, an owner
 * link (`only` the groups that account manages, in a private channel). */
function rights(channel: Channel, me: { id: string; role: string } | null | undefined) {
  const admin = me?.role === 'admin';
  return {
    admin,
    may: !channel.archived && (channel.role === 'owner' || admin),
    only: !admin && channel.kind === 'private' ? (me?.id ?? '') : undefined,
  };
}

/** Picks a group not linked yet and links it, as a default link for an
 * admin who asks; managedBy keeps the groups that account manages (a
 * private channel's owner). */
function LinkForm({
  channelId,
  admin,
  linked,
  managedBy,
}: {
  channelId: string;
  admin: boolean;
  linked: string[];
  managedBy?: string;
}) {
  const { t } = useTranslation();
  const [groupId, setGroupId] = useState('');
  const [isDefault, setDefault] = useState(false);
  const link = useLinkGroup(channelId);
  const groups = (useKnownGroups() ?? []).filter(
    (g) => !linked.includes(g.id) && (managedBy === undefined || g.handManagedBy === managedBy),
  );
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        link.mutate(
          { groupId, isDefault },
          {
            onSuccess: () => {
              setGroupId('');
              setDefault(false);
            },
          },
        );
      }}
    >
      <Stack>
        <Select
          id={`link-group-${channelId}`}
          label={t('chat.groupLinks.group')}
          value={groupId}
          onChange={(event) => {
            setGroupId(event.target.value);
          }}
        >
          <option value="">{t('chat.groupLinks.choose')}</option>
          {groups.map((g) => (
            <option key={g.id} value={g.id}>
              {`@${g.handle} – ${g.displayName}`}
            </option>
          ))}
        </Select>
        {admin && (
          <Checkbox
            id={`link-group-default-${channelId}`}
            label={t('chat.groupLinks.makeDefault')}
            description={t('chat.groupLinks.makeDefaultHint')}
            checked={isDefault}
            onChange={(event) => {
              setDefault(event.target.checked);
            }}
          />
        )}
        <Toolbar align="end">
          <Button type="submit" size="sm" disabled={groupId === ''} loading={link.isPending}>
            {t('chat.groupLinks.link')}
          </Button>
        </Toolbar>
        <ErrorText error={link.error} />
      </Stack>
    </form>
  );
}
