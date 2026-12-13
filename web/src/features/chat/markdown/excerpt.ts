// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import { useKnownGroups } from '../parts';
import { useNames } from '../../people/directory';
import { groupToken, isBroadcast, isGroup, mentionToken } from './mentionText';

/** What a mention's token reads as: a person's or group's name, or
 * undefined for one not known. */
type NameOf = (token: string) => string | undefined;

// Marks that frame a word (bold, italic, strike-through, code); an
// underscore inside a word, as in snake_case, stays.
const framing = /(\*\*|__|~~|\*|`|(?<![\p{L}\p{N}])_)(\S(?:.*?\S)?)\1(?![\p{L}\p{N}])/gu;

/** One line of Markdown as it reads: no block marks, links as their text. */
function plainLine(line: string): string {
  return line
    .replace(/^\s*(?:#{1,6}\s+|>\s?|[-*+]\s+|\d+[.)]\s+)+/, '')
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(framing, '$2')
    .replace(/\\([\\`*_{}[\]()#+\-.!<>~|])/g, '$1');
}

/** A text with each mention token as `@name`. */
function named(text: string, nameOf: NameOf): string {
  return text.replace(mentionToken, (_, id: string) =>
    isBroadcast(id) ? `@${id}` : `@${nameOf(id) ?? '…'}`,
  );
}

/**
 * The start of a message's Markdown as one plain line, for a list's title
 * or a row's second line: its marks dropped, a mention as `@name`, code
 * fences left out, cut at `length`. A mention `nameOf` does not know reads
 * `@…`, never its token.
 */
export function excerpt(markdown: string, nameOf: NameOf = () => undefined, length = 120): string {
  const text = named(
    markdown
      .split('\n')
      .filter((l) => !/^\s*(```|~~~)/.test(l))
      .map(plainLine)
      .join(' '),
    nameOf,
  )
    .replace(/\s+/g, ' ')
    .trim();
  return text.length > length ? `${text.slice(0, length - 1)}…` : text;
}

function useNameOf(): NameOf {
  const names = useNames();
  const groups = useKnownGroups();
  return (token) =>
    isGroup(token) ? groups?.find((g) => groupToken(g.id) === token)?.handle : names(token);
}

/** excerpt with the names of the people and groups a text mentions. */
export function useExcerpt(): (markdown: string, length?: number) => string {
  const nameOf = useNameOf();
  return (markdown, length) => excerpt(markdown, nameOf, length);
}

/** A plain text, such as a search's snippet, with its mentions by name. */
export function useNamedMentions(): (text: string) => string {
  const nameOf = useNameOf();
  return (text) => named(text, nameOf);
}
