// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0

/**
 * A mention is stored in a message's Markdown as `<@user-id>`, a mention of
 * the whole channel as `<@channel>` or `<@here>`, a group's as
 * `<@group:group-id>`: the id stays when the person or group is renamed,
 * and CommonMark reads the token as plain text, so every
 * renderer shows it as written (docs/explanation/frontend.md, Mentions).
 * The composer shows a mention as `@Name` and writes its token
 * (composer/editor/mention.ts).
 */
export const mentionToken =
  /<@(channel|here|(?:group:)?[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})>/g;

/** The mentions of a whole channel; their token's id is their name. */
export const broadcasts = ['channel', 'here'] as const;

export function isBroadcast(id: string): boolean {
  return (broadcasts as readonly string[]).includes(id);
}

/** How many distinct people of a message's tokens count, as on the server
 * (chat.maxParsed, which notifies up to 50 of them who may read the
 * channel); further tokens stay text. */
export const maxParsed = 100;

/** How many distinct groups of a message's tokens count, as on the server
 * (chat.maxParsedGroups). */
export const maxParsedGroups = 10;

/** Whether a token's id names a group (`group:<id>`). */
export const isGroup = (id: string) => id.startsWith('group:');

/** A group's mention token, as the server reads it. */
export const groupToken = (id: string) => `group:${id}`;

/** The mention being typed at the caret: where its `@` is and what follows
 * it, or undefined when the caret is in no mention. */
export function mentionAt(
  text: string,
  caret: number,
): { start: number; query: string } | undefined {
  const match = /(^|\s)@([^\s@<>]{0,40})$/u.exec(text.slice(0, caret));
  if (!match) return undefined;
  const query = match[2] ?? '';
  return { start: caret - query.length - 1, query };
}

/** Whether a name is found by a query: its start or the start of a word. */
export function nameMatches(name: string, query: string): boolean {
  const n = name.toLowerCase();
  const q = query.toLowerCase();
  return n.startsWith(q) || n.includes(` ${q}`);
}
