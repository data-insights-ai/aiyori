// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useMe } from '../../../identity';
import {
  groupToken,
  isBroadcast,
  isGroup,
  maxParsed,
  maxParsedGroups,
  mentionToken,
} from './mentionText';
import { useKnownGroups } from '../..';

import { type MdNode, splitText } from '../textTokens';
import { useNames, usePersonLookup } from '../../../people/directory';
import { ProfileCard } from '../../../people/profile';

/** The element a mention token becomes, for Markdown's `span` override. */
export const mentionAttribute = 'data-mention';

/** The element a token after a backslash becomes: it names the person
 * without mentioning them, as a quote's mentions do (quoteMessage). */
export const namedAttribute = 'data-named';

interface Counts {
  /** Tokens as written: they mention. */
  literal: Map<string, number>;
  /** Tokens after a backslash: they only name. */
  escaped: Map<string, number>;
}

/** How often each token stands in a text node's source as written, and
 * how often after a backslash; one spelt with entities (`&lt;@…&gt;`) is
 * neither, which the node's decoded value hides. The server reads the
 * same rule (internal/chat/mentions/tokens.go);
 * internal/chat/mentions/testdata/mention-tokens.json holds the cases both run. */
function literalTokens(node: MdNode, source: string): Counts {
  const counts: Counts = { literal: new Map(), escaped: new Map() };
  const from = node.position?.start.offset;
  const to = node.position?.end.offset;
  if (from === undefined || to === undefined) return counts;
  for (const match of source.slice(from, to).matchAll(mentionToken)) {
    const kind = source[from + match.index - 1] === '\\' ? counts.escaped : counts.literal;
    const id = (match[1] ?? '').toLowerCase();
    kind.set(id, (kind.get(id) ?? 0) + 1);
  }
  return counts;
}

/** Takes one of the id's tokens from counts; false when none is left. */
function take(counts: Map<string, number>, id: string): boolean {
  const left = counts.get(id) ?? 0;
  if (left === 0) return false;
  counts.set(id, left - 1);
  return true;
}

/** Whether a token counts: a broadcast always, a person among the first
 * maxParsed of the message, a group among the first maxParsedGroups;
 * `seen` holds the people and groups counted so far. */
function counted(id: string, seen: Set<string>): boolean {
  if (isBroadcast(id) || seen.has(id)) return true;
  const group = isGroup(id);
  const n = [...seen].filter((s) => isGroup(s) === group).length;
  if (n >= (group ? maxParsedGroups : maxParsed)) return false;
  seen.add(id);
  return true;
}

/** What a token becomes: a mention, a name, or text (undefined). One
 * beyond what the server reads (counted) stays text. */
function attributeOf(id: string, counts: Counts, seen: Set<string>): string | undefined {
  if (take(counts.literal, id)) return counted(id, seen) ? mentionAttribute : undefined;
  return take(counts.escaped, id) ? namedAttribute : undefined;
}

/** Splits a text node at its tokens that stand as written, and those
 * after a backslash: every person or group it may notify shows as a
 * chip, every one it only names as their name. */
function split(node: MdNode, source: string, people: Set<string>): MdNode[] {
  const counts = literalTokens(node, source);
  return splitText(node.value ?? '', mentionToken, (match) => {
    const id = (match[1] ?? '').toLowerCase();
    const attribute = attributeOf(id, counts, people);
    if (attribute === undefined) return undefined;
    return {
      type: 'mention',
      data: { hName: 'span', hProperties: { [attribute]: id } },
      children: [],
    };
  });
}

function walk(node: MdNode, source: string, people: Set<string>) {
  if (!node.children) return;
  node.children = node.children.flatMap((child) => {
    if (child.type === 'text' && child.value?.includes('<@')) return split(child, source, people);
    walk(child, source, people);
    return [child];
  });
}

/** A remark plugin: each `<@user-id>`, `<@group:id>`, `<@channel>` and `<@here>` in text
 * becomes a mention element. Code and raw HTML keep it as text, as the
 * server reads it when it stores mentions (CommonMark on both sides). */
export function remarkMentions() {
  return (tree: MdNode, file: { value: unknown }) => {
    walk(tree, typeof file.value === 'string' ? file.value : '', new Set());
  };
}

/** A mention as a name chip with the person's current name. A group
 * shows its current `@handle`, highlighted for its members. The reader's
 * own name and `@channel` or `@here`, which address the reader too, stand
 * out. An id of no account, or of a disabled one, stays the token as
 * written: it reaches nobody, so it is no chip. */
export function MentionChip({ userId }: { userId: string }) {
  if (isGroup(userId)) return <GroupChip token={userId} />;
  return <PersonChip userId={userId} />;
}

function PersonChip({ userId }: { userId: string }) {
  const name = useNames();
  const person = usePersonLookup()(userId);
  const me = useMe().data?.id;
  if (isBroadcast(userId))
    return (
      <span className="mention is-me" data-mention={userId}>
        @{userId}
      </span>
    );
  if (person === null || person?.disabled)
    return <span data-mention={userId}>{`<@${userId}>`}</span>;
  // As in Mattermost and Slack, a mention opens the person's card: their
  // title, pronouns and local time.
  return (
    <ProfileCard userId={userId} name={name(userId)}>
      <span className={userId === me ? 'mention is-me' : 'mention'} data-mention={userId}>
        @{name(userId)}
      </span>
    </ProfileCard>
  );
}

/** A person or group a text names without mentioning them (a token
 * after a backslash, as in a quote): the current name or `@handle` in
 * plain text, no chip; an id of no account or group stays as written. */
export function NamedPerson({ userId }: { userId: string }) {
  if (isGroup(userId)) return <NamedGroup token={userId} />;
  return <NamedUser userId={userId} />;
}

function NamedUser({ userId }: { userId: string }) {
  const name = useNames();
  const person = usePersonLookup()(userId);
  if (isBroadcast(userId)) return <span data-named={userId}>@{userId}</span>;
  // Named, not mentioned: a disabled person keeps their name here.
  if (person === null) return <span data-named={userId}>{`<@${userId}>`}</span>;
  return <span data-named={userId}>@{name(userId)}</span>;
}

function NamedGroup({ token }: { token: string }) {
  const group = useKnownGroups()?.find((g) => groupToken(g.id) === token);
  return <span data-named={token}>{group ? `@${group.handle}` : `<@${token}>`}</span>;
}

/** A group mention as `@handle`; a group the reader's list does not hold
 * (deleted) stays the token as written. */
function GroupChip({ token }: { token: string }) {
  const groups = useKnownGroups();
  const me = useMe().data?.id;
  const group = groups?.find((g) => groupToken(g.id) === token);
  if (!group) return <span data-mention={token}>{`<@${token}>`}</span>;
  const mine = me !== undefined && group.memberIds.includes(me);
  return (
    <span
      className={mine ? 'mention is-me' : 'mention'}
      data-mention={token}
      title={group.displayName}
    >
      @{group.handle}
    </span>
  );
}
