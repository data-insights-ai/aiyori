// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { state, me, reads, viewChannel, viewMessage } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import { mockAccounts } from '../../identity/mocks/identity';

type Message = components['schemas']['Message'];
type SnippetPart = components['schemas']['SnippetPart'];

// searchMessages on the chat mock, with the server's syntax and rules
// (internal/chat/searchquery.go): words as prefixes ignoring case and
// accents, in:, from:, before:, after:, on:, has:file, is:thread; only
// channels the caller reads; newest first or, with sort=relevance, the
// best match first. The cursor is an offset, as the mock has one list.

const fold = (s: string) =>
  s
    .toLowerCase()
    .replace(/ß/g, 'ss')
    .normalize('NFD')
    .replace(/\p{Mn}/gu, '');
const tokens = (s: string) => [...s.matchAll(/[\p{L}\p{N}]+/gu)];
const day = 86_400_000;
// A word of one letter matches whole words only, as on the server.
const startsWith = (word: string, w: string) => (/^.?$/u.test(w) ? word === w : word.startsWith(w));

interface Query {
  words: string[];
  channels: string[];
  authors: string[];
  since?: number;
  until?: number;
  hasFile: boolean;
  inThread: boolean;
}

function parse(q: string): Query | undefined {
  const query: Query = { words: [], channels: [], authors: [], hasFile: false, inThread: false };
  const terms = q.match(/(?:[^\s"]+|"[^"]*")+/g) ?? [];
  for (const raw of terms) {
    const term = raw.replace(/"/g, '');
    const [key = '', value = ''] = term.split(/:(.*)/s);
    if (!filter(query, key.toLowerCase(), value) && /[\p{L}\p{N}]/u.test(term))
      query.words.push(...tokens(term).map((t) => fold(t[0])));
  }
  const filtered = query.channels.length + query.authors.length > 0 || query.hasFile;
  return query.words.length > 0 || filtered || query.inThread || query.since || query.until
    ? query
    : undefined;
}

function filter(query: Query, key: string, value: string): boolean {
  if (value === '') return false;
  const date = Date.parse(`${value}T00:00:00Z`);
  switch (key) {
    case 'in':
      query.channels.push(value.replace(/^#/, '').toLowerCase());
      return true;
    case 'from': {
      const name = value.replace(/^@/, '').toLowerCase().replace(/[_.-]/g, ' ');
      const people = mockAccounts().filter(
        (a) =>
          (name === 'me' && a.id === me()) ||
          ` ${a.displayName.toLowerCase()}`.includes(` ${name}`),
      );
      query.authors.push(...(people.length ? people.map((a) => a.id) : ['nobody']));
      return true;
    }
    case 'after':
      query.since = Math.max(query.since ?? 0, date + day);
      return true;
    case 'before':
      query.until = Math.min(query.until ?? Infinity, date);
      return true;
    case 'on':
      query.since = Math.max(query.since ?? 0, date);
      query.until = Math.min(query.until ?? Infinity, date + day);
      return true;
    case 'has':
      query.hasFile = true;
      return true;
    case 'is':
      query.inThread = true;
      return true;
  }
  return false;
}

function readable(m: Message): boolean {
  const c = state.channels.find((x) => x.id === m.channelId);
  return !!c && !c.encrypted && reads(c);
}

function inPlace(m: Message, q: Query): boolean {
  const name = state.channels.find((x) => x.id === m.channelId)?.name ?? '';
  return q.channels.length === 0 || q.channels.includes(name) || q.channels.includes(m.channelId);
}

function inTime(m: Message, q: Query): boolean {
  const at = Date.parse(m.createdAt);
  return (q.since === undefined || at >= q.since) && (q.until === undefined || at < q.until);
}

function matches(m: Message, q: Query): boolean {
  const thread =
    m.threadRootId !== undefined || state.messages.some((r) => r.threadRootId === m.id);
  return (
    !m.deleted &&
    readable(m) &&
    inPlace(m, q) &&
    inTime(m, q) &&
    (q.authors.length === 0 || q.authors.includes(m.authorId)) &&
    (!q.hasFile || m.attachments.length > 0) &&
    (!q.inThread || thread)
  );
}

function rank(text: string, words: string[]): number {
  const found = tokens(text).map((t) => fold(t[0]));
  let count = 0;
  for (const w of words) {
    const n = found.filter((t) => startsWith(t, w)).length;
    if (n === 0) return 0;
    count += n;
  }
  return count;
}

/** Plain text, as the server's snippets are (internal/chat/search/snippet.go):
 * single emphasis loses its marks where they stand outside a word. */
const plain = (markdown: string) =>
  markdown
    .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/^[ \t]*(?:#{1,6}[ \t]+|>[ \t]?|[-*+][ \t]+|\d+[.)][ \t]+|`{3}.*$)/gm, '')
    .replace(/\*\*|__|~~|`/g, '')
    .replace(/(?<![\p{L}\p{N}])\*([^\s*](?:[^*\n]*?[^\s*])?)\*(?![\p{L}\p{N}])/gu, '$1')
    .replace(/(?<![\p{L}\p{N}])_([^\s_](?:[^_\n]*?[^\s_])?)_(?![\p{L}\p{N}])/gu, '$1');

function snippet(markdown: string, words: string[]): SnippetPart[] {
  const text = plain(markdown).split(/\s+/).filter(Boolean).join(' ');
  const hit = (t: string) => words.some((w) => startsWith(fold(t), w));
  const first = tokens(text).find((t) => hit(t[0]))?.index ?? 0;
  const start = first > 60 ? text.lastIndexOf(' ', first - 60) + 1 : 0;
  const cut = text.slice(start, start + 200);
  const parts: SnippetPart[] = start > 0 ? [{ text: '…', match: false }] : [];
  const add = (s: string, match: boolean) => {
    const last = parts.at(-1);
    if (s === '') return;
    if (last && last.match === match) last.text += s;
    else parts.push({ text: s, match });
  };
  let at = 0;
  for (const t of tokens(cut)) {
    if (!hit(t[0])) continue;
    add(cut.slice(at, t.index), false);
    add(t[0], true);
    at = t.index + t[0].length;
  }
  add(cut.slice(at), false);
  if (start + 200 < text.length) add('…', false);
  return parts;
}

/** What a search finds, as searchMessages and searchWorkspace answer it. */
function found(q: Query, byRank: boolean, offset: number, limit: number) {
  const ranked = state.messages
    .filter((m) => matches(m, q))
    .map((m) => ({ m, rank: q.words.length ? rank(m.markdown, q.words) : 0 }))
    .filter((r) => q.words.length === 0 || r.rank > 0)
    .sort(
      (a, b) =>
        (byRank ? b.rank - a.rank : 0) ||
        b.m.createdAt.localeCompare(a.m.createdAt) ||
        b.m.id.localeCompare(a.m.id),
    );
  const page = ranked.slice(offset, offset + limit);
  const channels = [...new Set(page.map((r) => r.m.channelId))].flatMap((id) => {
    const c = state.channels.find((x) => x.id === id);
    return c ? [viewChannel(c)] : [];
  });
  return {
    items: page.map(({ m, rank }) => ({
      message: viewMessage(m),
      rank,
      snippet: snippet(m.markdown, q.words),
    })),
    channels,
    ...(offset + limit < ranked.length ? { nextCursor: String(offset + limit) } : {}),
  };
}

const noQuery = {
  type: 'about:blank',
  title: 'Unprocessable',
  status: 422,
  detail: 'q: a word or a filter',
};

export const searchHandlers = [
  // By words alone, as a server without an embedding model.
  http.get('/search/workspace', ({ query, response }) => {
    const q = parse(query.get('q'));
    if (!q) return response('default').json(noQuery, { status: 422 });
    const { items, channels } = found(q, true, 0, Number(query.get('limit') ?? 10));
    return response(200).json({ items, channels, byMeaning: false, problem: 'off' });
  }),
  http.get('/search/messages', ({ query, response }) => {
    const q = parse(query.get('q'));
    if (!q) return response('default').json(noQuery, { status: 422 });
    const byRank = query.get('sort') === 'relevance';
    return response(200).json(
      found(q, byRank, Number(query.get('cursor') ?? 0), Number(query.get('limit') ?? 50)),
    );
  }),
];
