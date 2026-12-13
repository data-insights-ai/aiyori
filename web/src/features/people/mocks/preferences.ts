// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockAccounts } from '../../identity/mocks/identity';
import { mockRealtime } from '../../../mocks/realtime';

type Preferences = components['schemas']['Preferences'];

const defaults: Preferences = {
  theme: 'auto',
  density: 'comfortable',
  language: 'auto',
  timeFormat: 'auto',
  sendKey: 'enter',
  linkPreviews: true,
  unreadSection: false,
  joinLeave: true,
  previewMyLinks: true,
};

// The values each preference takes, as the server checks them.
const choices: Record<keyof Preferences, readonly string[]> = {
  theme: ['auto', 'light', 'dark'],
  density: ['comfortable', 'compact', 'spacious'],
  language: ['auto', 'en', 'de', 'es'],
  timeFormat: ['auto', 'h12', 'h24'],
  sendKey: ['enter', 'modEnter'],
  linkPreviews: ['true', 'false'],
  unreadSection: ['true', 'false'],
  joinLeave: ['true', 'false'],
  previewMyLinks: ['true', 'false'],
};

let current: Preferences = { ...defaults };

/** Back to the defaults; the test setup calls it after each test. */
export function resetPreferencesMock(start: Partial<Preferences> = {}) {
  current = { ...defaults, ...start };
}

function valid(change: Record<string, unknown>): boolean {
  return Object.entries(change).every(
    ([key, value]) => key in choices && choices[key as keyof Preferences].includes(String(value)),
  );
}

export const preferenceHandlers = [
  http.get('/me/preferences', ({ response }) => response(200).json(current)),
  http.patch('/me/preferences', async ({ request, response }) => {
    const change = await request.json();
    if (!valid(change))
      return response('default').json(
        { type: 'about:blank', title: 'Unprocessable Entity', status: 422 },
        { status: 422 },
      );
    current = { ...current, ...change };
    preferencesChanged();
    return response(200).json(current);
  }),
];

/** What the server says on the person's own topic after a change. */
function preferencesChanged() {
  const me = mockAccounts()[0];
  if (me) mockRealtime.emit(`user:${me.id}`, { type: 'preferences.changed', userId: me.id });
}

/** The person changes a preference on another device, for tests of how
 * this one follows. */
export function mockPreferencesFromAnotherDevice(change: Partial<Preferences>) {
  current = { ...current, ...change };
  preferencesChanged();
}

/** A server that fails every change of preferences, for tests of how the
 * app says so. */
export function failingPreferenceChanges() {
  return http.patch('/me/preferences', ({ response }) =>
    response('default').json(
      { type: 'about:blank', title: 'Internal Server Error', status: 500 },
      { status: 500 },
    ),
  );
}
