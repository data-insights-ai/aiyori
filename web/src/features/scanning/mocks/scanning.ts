// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';
import { mockAccounts } from '../../identity/mocks/identity';

type ScanningSettings = components['schemas']['ScanningSettings'];

// The settings as the server answers them: off until an admin sets up a
// scanner. The mock scans no file (features/files/mocks scans for tests).

const initial: Required<ScanningSettings> = {
  mode: 'off',
  host: '',
  maxSize: 100 * 1024 * 1024,
  overLimit: 'store',
  url: '',
  unreachable: 'hold',
  releaseAfterMinutes: 60,
  backfillPerMinute: 60,
  backfillWaiting: 0,
};
const state: { settings: Required<ScanningSettings> } = { settings: initial };

/** Starts the mock with scanning off, or with settings applied; tests call it. */
export function resetScanningMock(settings: Partial<ScanningSettings> = {}) {
  const next = { ...initial, ...settings };
  state.settings = { ...next, host: hostOf(next.url) };
}

/** Sets how many stored files wait and tells the admin, as the server's
 * check of stored files does once a round; tests call it. */
export function mockBackfillWaiting(n: number, adminId: string) {
  state.settings = { ...state.settings, backfillWaiting: n };
  mockRealtime.emit(`user:${adminId}`, { type: 'scanning.changed' });
}

/** The host name of an address, as the server reports it. */
function hostOf(raw: string): string {
  try {
    return new URL(raw.replace(/^icaps?:/, 'http:')).hostname;
  } catch {
    return '';
  }
}

/** The settings as the caller may read them: everyone where files go and
 * which are checked, an admin everything. */
function asRead(): ScanningSettings {
  if (mockAccounts()[0]?.role === 'admin') {
    const { backfillWaiting, ...rest } = state.settings;
    return rest.mode === 'icap' ? { ...rest, backfillWaiting } : rest;
  }
  const { mode, host, maxSize, overLimit } = state.settings;
  return { mode, host, maxSize, overLimit };
}

export const scanningHandlers = [
  http.get('/scanning-settings', ({ response }) => response(200).json(asRead())),
  http.patch('/scanning-settings', async ({ request, response }) => {
    if (mockAccounts()[0]?.role !== 'admin')
      return response('default').json(problem(403), { status: 403 });
    const change = await request.json();
    const url = (change.url ?? state.settings.url).trim();
    const next: Required<ScanningSettings> = {
      ...state.settings,
      ...change,
      url,
      host: hostOf(url),
    };
    const valid = url === '' || /^icaps?:\/\/[^/?#@]+\/[^?#]+$/.test(url);
    if (!valid || (next.mode === 'icap' && url === ''))
      return response('default').json(problem(422, 'url: icap://host[:port]/service or icaps://'), {
        status: 422,
      });
    state.settings = next;
    mockRealtime.emit('public-channels', { type: 'scanning.changed' });
    return response(200).json(state.settings);
  }),
];
