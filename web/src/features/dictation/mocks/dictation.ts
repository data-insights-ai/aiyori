// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';
import { mockAccounts } from '../../identity/mocks/identity';

type DictationSettings = components['schemas']['DictationSettings'];

// Dictation as the server answers it: the browser's recognition until an
// admin chooses otherwise. The mock calls no service: a recording is
// written down as a fixed sentence.

const initial: Required<DictationSettings> = {
  mode: 'browser',
  host: '',
  baseUrl: '',
  model: '',
  keySet: false,
};
const state: { settings: Required<DictationSettings> } = { settings: initial };

/** What a recording is written down as. */
export const mockTranscript = 'See you at the stand-up';

/** Starts the mock with the browser's recognition, or with settings
 * applied; tests call it. */
export function resetDictationMock(settings: Partial<DictationSettings> = {}) {
  const next = { ...initial, ...settings };
  state.settings = { ...next, host: hostOf(next.baseUrl) };
}

/** The host name of an address, as the server reports it. */
function hostOf(base: string): string {
  try {
    return new URL(base).hostname;
  } catch {
    return '';
  }
}

/** The settings as the caller may read them: everyone the mode and the
 * host, an admin everything but the key. */
function asRead(): DictationSettings {
  if (mockAccounts()[0]?.role === 'admin') return state.settings;
  return { mode: state.settings.mode, host: state.settings.host };
}

export const dictationHandlers = [
  http.get('/dictation-settings', ({ response }) => response(200).json(asRead())),
  http.patch('/dictation-settings', async ({ request, response }) => {
    if (mockAccounts()[0]?.role !== 'admin')
      return response('default').json(problem(403), { status: 403 });
    const change = await request.json();
    const baseUrl = (change.baseUrl ?? state.settings.baseUrl).trim().replace(/\/+$/, '');
    const moved = baseUrl !== state.settings.baseUrl;
    const next: Required<DictationSettings> = {
      mode: change.mode ?? state.settings.mode,
      host: hostOf(baseUrl),
      baseUrl,
      model: (change.model ?? state.settings.model).trim(),
      keySet: change.key === undefined ? state.settings.keySet && !moved : change.key.trim() !== '',
    };
    if (next.mode === 'service' && (next.baseUrl === '' || next.model === ''))
      return response('default').json(problem(422, 'mode: service needs a baseUrl and a model'), {
        status: 422,
      });
    state.settings = next;
    mockRealtime.emit('public-channels', { type: 'dictation.changed' });
    return response(200).json(state.settings);
  }),
  http.post('/transcriptions', async ({ request, response }) => {
    if (mockAccounts()[0]?.role === 'guest')
      return response('default').json(problem(403, 'guests dictate in the browser only'), {
        status: 403,
      });
    if (state.settings.mode !== 'service')
      return response('default').json(problem(404), { status: 404 });
    const audio = await request.arrayBuffer();
    if (audio.byteLength === 0)
      return response('default').json(problem(422, 'body: a recording'), { status: 422 });
    return response(200).json({ text: mockTranscript });
  }),
];
