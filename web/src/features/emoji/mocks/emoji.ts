// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockRealtime } from '../../../mocks/realtime';
import { mockEmojiCreation } from '../../workspace/mocks/workspace';
import { problem } from '../../../mocks/problem';

type CustomEmoji = components['schemas']['CustomEmoji'];

// Custom emoji as the server keeps them: a name, an image typed from its
// first bytes, who added it. A change tells everyone on public-channels.

/** A 1×1 PNG, the seeded emoji's image. */
const dot = Uint8Array.from(
  atob(
    'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==',
  ),
  (c) => c.charCodeAt(0),
).buffer;

interface Stored {
  emoji: CustomEmoji;
  bytes: ArrayBuffer;
}

const state = { emoji: new Map<string, Stored>() };

const me = () => mockAccounts()[0];

/** Starts the mock with `:shipit:`, added by Bob; tests call it. */
export function resetEmojiMock() {
  state.emoji.clear();
  const bob = mockAccounts()[1];
  state.emoji.set('shipit', {
    emoji: {
      id: '0193a5d0-0000-7000-e000-000000000001',
      name: 'shipit',
      contentType: 'image/png',
      animated: false,
      createdBy: bob?.id ?? '',
      createdAt: '2026-11-20T09:00:00Z',
    },
    bytes: dot,
  });
}
resetEmojiMock();

const mayAdd = () => mockEmojiCreation() === 'everyone' || me()?.role === 'admin';

/** The type of an image from its first bytes, as the server sniffs it. */
function typeOf(bytes: ArrayBuffer): CustomEmoji['contentType'] | undefined {
  const head = String.fromCharCode(...new Uint8Array(bytes.slice(0, 12)));
  if (head.startsWith('\x89PNG')) return 'image/png';
  if (head.startsWith('GIF8')) return 'image/gif';
  if (head.startsWith('RIFF') && head.slice(8, 12) === 'WEBP') return 'image/webp';
  return undefined;
}

/** Whether a GIF loops, as an encoder marks an animated one; the server
 * counts its frames. */
function animatedGif(bytes: ArrayBuffer): boolean {
  return new TextDecoder('latin1').decode(bytes).includes('NETSCAPE2.0');
}

function changed() {
  mockRealtime.emit('public-channels', { type: 'emoji.changed' });
}

/** Someone else adds an emoji: the emoji and its realtime event. */
export function mockEmojiFromBob(name: string) {
  const bob = mockAccounts()[1];
  state.emoji.set(name, {
    emoji: {
      id: crypto.randomUUID(),
      name,
      contentType: 'image/png',
      animated: false,
      createdBy: bob?.id ?? '',
      createdAt: new Date().toISOString(),
    },
    bytes: dot,
  });
  changed();
}

export const emojiHandlers = [
  http.get('/emoji', ({ query, response }) => {
    const cursor = query.get('cursor') ?? '';
    const limit = Number(query.get('limit') ?? 0);
    const all = [...state.emoji.values()]
      .map((s) => s.emoji)
      .sort((a, b) => a.name.localeCompare(b.name))
      .filter((e) => e.name > cursor);
    const items = limit > 0 ? all.slice(0, limit) : all;
    const last = items.at(-1);
    return response(200).json({
      items,
      canAdd: mayAdd(),
      ...(limit > 0 && all.length > limit && last ? { nextCursor: last.name } : {}),
    });
  }),
  http.put('/emoji/{name}', async ({ params, request, response }) => {
    if (!mayAdd()) return response('default').json(problem(403), { status: 403 });
    if (state.emoji.has(params.name))
      return response('default').json(problem(409, 'name: taken'), { status: 409 });
    const bytes = await request.arrayBuffer();
    const contentType = typeOf(bytes);
    if (!contentType || bytes.byteLength > 256 * 1024)
      return response('default').json(problem(422, 'image: PNG, GIF or WebP only'), {
        status: 422,
      });
    const emoji: CustomEmoji = {
      id: crypto.randomUUID(),
      name: params.name,
      contentType,
      animated: contentType === 'image/gif' && animatedGif(bytes),
      createdBy: me()?.id ?? '',
      createdAt: new Date().toISOString(),
    };
    state.emoji.set(params.name, { emoji, bytes });
    changed();
    return response(201).json(emoji);
  }),
  http.delete('/emoji/{name}', ({ params, response }) => {
    const stored = state.emoji.get(params.name);
    if (!stored) return response('default').json(problem(404), { status: 404 });
    if (stored.emoji.createdBy !== me()?.id && me()?.role !== 'admin')
      return response('default').json(problem(403), { status: 403 });
    state.emoji.delete(params.name);
    changed();
    return response(204).empty();
  }),
  http.get('/emoji/{name}/image', ({ params, response }) => {
    const stored = state.emoji.get(params.name);
    if (!stored) return response('default').json(problem(404), { status: 404 });
    return response.untyped(
      new Response(stored.bytes, {
        headers: {
          'Content-Type': stored.emoji.contentType,
          'X-Content-Type-Options': 'nosniff',
          'Content-Security-Policy': "default-src 'none'; sandbox",
          'Cache-Control': 'private, max-age=86400',
        },
      }),
    );
  }),
];
