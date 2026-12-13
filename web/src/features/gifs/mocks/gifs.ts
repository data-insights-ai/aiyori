// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';

type GifSettings = components['schemas']['GifSettings'];
type Gif = components['schemas']['Gif'];

// GIF search as the server answers it: off until an admin enables GIPHY
// with a key; while off, search and images are not found. The mock never
// calls a provider: its GIFs are a few fixed ones served from memory.

/** A 1×1 GIF, every mock GIF's image. */
const pixel = Uint8Array.from(atob('R0lGODlhAQABAAAAACH5BAEKAAEALAAAAAABAAEAAAICTAEAOw=='), (c) =>
  c.charCodeAt(0),
).buffer;

const found: Omit<Gif, 'markdown'>[] = [
  { id: 'cat1', title: 'Dancing cat', width: 200, height: 200 },
  { id: 'cat2', title: 'Cat typing', width: 260, height: 200 },
  { id: 'ship1', title: 'Ship it', width: 356, height: 200 },
];

const state: { settings: GifSettings } = {
  settings: { enabled: false, provider: 'giphy', keySet: false },
};

/** Starts the mock off, or with settings applied; tests call it. */
export function resetGifMock(settings: Partial<GifSettings> = {}) {
  state.settings = { enabled: false, provider: 'giphy', keySet: false, ...settings };
}

/** Whether GIF search is on, for the commands mock. */
export function mockGifsOn(): boolean {
  return state.settings.enabled;
}

const notFound = () => problem(404);

export const gifHandlers = [
  http.get('/gif-settings', ({ response }) => response(200).json(state.settings)),
  http.patch('/gif-settings', async ({ request, response }) => {
    if (mockAccounts()[0]?.role !== 'admin')
      return response('default').json(problem(403), { status: 403 });
    const change = await request.json();
    const keySet = state.settings.keySet || (change.key ?? '').trim() !== '';
    const enabled = change.enabled ?? state.settings.enabled;
    if (enabled && !keySet)
      return response('default').json(
        problem(422, 'enabled: needs a provider this server has and its key'),
        { status: 422 },
      );
    state.settings = { enabled, provider: 'giphy', keySet };
    mockRealtime.emit('public-channels', { type: 'gifs.changed' });
    return response(200).json(state.settings);
  }),
  http.get('/gifs', ({ query, response }) => {
    if (!state.settings.enabled) return response('default').json(notFound(), { status: 404 });
    const q = query.get('q').trim().toLowerCase();
    const items = found
      .filter((g) => g.title.toLowerCase().includes(q))
      .map((g) => ({
        ...g,
        markdown: `![${g.title}](/api/v1/gifs/${g.id}/image#${String(g.width)}x${String(g.height)})`,
      }));
    return response(200).json({ items });
  }),
  http.get('/gifs/{gifId}/image', ({ response }) => {
    if (!state.settings.enabled) return response('default').json(notFound(), { status: 404 });
    return response.untyped(
      new Response(pixel, {
        headers: {
          'Content-Type': 'image/gif',
          'X-Content-Type-Options': 'nosniff',
          'Content-Security-Policy': "default-src 'none'; sandbox",
          'Cache-Control': 'private, max-age=604800',
        },
      }),
    );
  }),
];
