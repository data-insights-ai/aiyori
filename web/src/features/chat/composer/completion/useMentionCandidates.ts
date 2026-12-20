// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useTranslation } from 'react-i18next';

import { useIsGuest, useMe } from '../../../identity';
import { broadcasts, groupToken, nameMatches } from '../../markdown';
import { useChannel, useKnownGroups, useMembers, useMentionAgents } from '../..';
import { usePeopleSearch } from '../../../people/picker';
import { type Person, usePersonLookup } from '../../../people/directory';

/** One entry of the mention list; `note` says what sets it apart: not in
 * the channel yet, an assistant asked in a direct conversation, a group's
 * name and size, or a mention of the whole channel. A person has their
 * directory entry, for the avatar; groups, `@channel` and `@here` have
 * none. */
export interface Candidate {
  /** A person's id, a group's token id (`group:<id>`), or `channel` or `here`. */
  id: string;
  /** What the mention reads: a name, a group's handle, `channel`. */
  name: string;
  note?: string;
  person?: Person;
}

const shown = 8;

/**
 * Who a mention being typed may mean: the channel's members first, then,
 * in a direct conversation, the assistants the directory finds that the
 * reader may ask there without them joining (`addable`: the
 * organization's, their own, any for an admin; none for a guest, docs/explanation/assistants.md#who-pays), then, in any conversation, the agents that may be mentioned there
 * without membership (slot mentionAgents, ADR 0040; none for a guest),
 * then the groups whose handle or name matches (docs/explanation/user-groups.md: they
 * reach their members who may read the channel), then `@channel` and `@here` when the reader may
 * notify the whole channel (`mayNotifyAll`), then, in a public channel,
 * any person the directory finds but a guest, who reads no public channel
 * it is not in; an agent that is no member only through mentionAgents. A guest among the members is marked so. A private channel's
 * outsiders are left out: they could not read the message, and the server
 * would drop their mention.
 */
export function useMentionCandidates(channelId: string, query: string | undefined): Candidate[] {
  const { t } = useTranslation();
  const me = useMe().data?.id;
  const asGuest = useIsGuest();
  const channel = useChannel(channelId);
  const members = useMembers(channelId);
  const personOf = usePersonLookup();
  const admits = useMentionAgents(channel.data);
  const kind = channel.data?.kind;
  // A private channel searches the directory for agents alone.
  const open = kind !== undefined && (kind !== 'private' || !asGuest) ? (query ?? '') : '';
  const directory = usePeopleSearch(open, shown);
  const groups = useKnownGroups() ?? [];
  const memberIds = new Set(members.data?.map((m) => m.userId));
  if (query === undefined) return [];
  const inChannel = [...memberIds]
    .flatMap((id) => {
      const person = personOf(id);
      if (id === me || !person || person.disabled || !nameMatches(person.displayName, query))
        return [];
      const guest = person.guest ? { note: t('identity.role.guest') } : {};
      return [{ id, name: person.displayName, person, ...guest }];
    })
    .sort((a, b) => a.name.localeCompare(b.name));
  const byGroup: Candidate[] = groups
    .filter((g) => nameMatches(g.handle, query) || nameMatches(g.displayName, query))
    .map((g) => ({
      id: groupToken(g.id),
      name: g.handle,
      note: t('chat.mention.group', { name: g.displayName, count: g.memberIds.length }),
    }));
  const all: Candidate[] = channel.data?.mayNotifyAll
    ? broadcasts
        .filter((b) => b.startsWith(query.toLowerCase()))
        .map((b) => ({ id: b, name: b, note: t(`chat.mention.${b}`) }))
    : [];
  const { askable, outside } = outsiders(
    { people: directory.people, me, memberIds, kind, asGuest },
    t,
  );
  const asked = new Set(askable.map((c) => c.id));
  const agents = asGuest
    ? []
    : directory.people
        .filter(
          (p) =>
            p.kind !== 'person' &&
            !memberIds.has(p.id) &&
            !asked.has(p.id) &&
            !p.disabled &&
            admits(p, memberIds),
        )
        .map((p) => ({
          id: p.id,
          name: p.displayName,
          note: t(
            p.runtime === 'external' ? 'chat.mention.outsideAgent' : 'chat.mention.assistant',
          ),
          person: p,
        }));
  return [...inChannel, ...askable, ...agents, ...byGroup, ...all, ...outside].slice(0, shown);
}

/** Of what the directory found beyond the members: in a direct
 * conversation the assistants one may ask there (`addable`; none for a
 * guest, docs/explanation/guests.md), in a public channel any person but a guest. An agent
 * that is no member is offered only as mentionAgents admits it: with the
 * workspace's switch off no mention of one starts (ADR 0040). */
function outsiders(
  o: {
    people: readonly Person[];
    me: string | undefined;
    memberIds: ReadonlySet<string>;
    kind: string | undefined;
    asGuest: boolean;
  },
  t: (key: string) => string,
): { askable: Candidate[]; outside: Candidate[] } {
  const others = o.people.filter((p) => p.id !== o.me && !o.memberIds.has(p.id) && !p.guest);
  const as = (note: string) => (p: Person) => ({ id: p.id, name: p.displayName, note, person: p });
  return {
    askable: (o.kind === 'direct' && !o.asGuest ? others : [])
      .filter((p) => p.kind === 'assistant' && p.addable)
      .map(as(t('chat.mention.assistant'))),
    outside: (o.kind === 'public' ? others : [])
      .filter((p) => p.kind === 'person')
      .map(as(t('chat.mention.notMember'))),
  };
}
