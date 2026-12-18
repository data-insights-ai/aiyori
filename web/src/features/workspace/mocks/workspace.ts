// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { http } from '../../../mocks/http';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';

import { shortName } from './shortName';

type Settings = components['schemas']['WorkspaceSettings'];
type Change = components['schemas']['WorkspaceSettingsChange'];
type Week = components['schemas']['WeekStatistics'];

const mib = 1024 * 1024;
// The workspace as a new server has it, with the server's bounds.
const initial: Settings = {
  name: 'Aiyori',
  defaultLanguage: 'en',
  timeZone: 'UTC',
  channelCreation: 'everyone',
  groupCreation: 'admins',
  invitations: 'admins',
  emojiCreation: 'everyone',
  serviceAccountCreation: 'everyone',
  notifyAllMembers: 20,
  editWindowMinutes: 0,
  deleteWindowMinutes: 0,
  maxUploadSize: 25 * mib,
  maxAttachmentsPerMessage: 10,
  linkPreviews: true,
  encryptedChannels: false,
  mcpOAuth: 'on',
  mcpOAuthHosts: [],
  mcpOwnerReading: true,
  defaultAutonomy: 'act',
  autonomyHeld: false,
  pollOptions: 20,
  pollCreation: 'everyone',
  limits: { maxUploadSize: 25 * mib, maxAttachmentsPerMessage: 10 },
};

const state = { settings: initial, logo: undefined as ArrayBuffer | undefined };

/** Starts the mock with the initial workspace, or with change applied; tests call it. */
export function resetWorkspaceMock(change: Partial<Settings> = {}) {
  state.settings = { ...initial, ...change };
  state.logo = undefined;
}

/** Who may create groups now, for the groups mock. */
export function mockGroupCreation(): Settings['groupCreation'] {
  return state.settings.groupCreation;
}

/** Who may add custom emoji now, for the emoji mock. */
export function mockEmojiCreation(): Settings['emojiCreation'] {
  return state.settings.emojiCreation;
}

/** Who may create polls and with how many options, for the chat mock. */
export function mockPollRules(): Pick<Settings, 'pollCreation' | 'pollOptions'> {
  return { pollCreation: state.settings.pollCreation, pollOptions: state.settings.pollOptions };
}

/** Who may create service accounts now, for the identity mock. */
export function mockServiceAccountCreation(): Settings['serviceAccountCreation'] {
  return state.settings.serviceAccountCreation;
}

/** Whether the browser knows the zone; its list leaves out aliases such as UTC. */
function knownZone(timeZone: string): boolean {
  try {
    new Intl.DateTimeFormat('en', { timeZone });
    return true;
  } catch {
    return false;
  }
}

/** The first problem of a change, as the server's checks would find it. */
function invalid(change: Change): string | undefined {
  const { limits } = state.settings;
  if (change.name?.trim() === '') return 'name: 1 to 100 characters';
  if (change.timeZone !== undefined && !knownZone(change.timeZone))
    return 'timeZone: not an IANA time zone';
  if (
    change.maxUploadSize !== undefined &&
    (change.maxUploadSize < mib || change.maxUploadSize > limits.maxUploadSize)
  )
    return 'maxUploadSize: within the server bound';
  if (
    change.maxAttachmentsPerMessage !== undefined &&
    (change.maxAttachmentsPerMessage < 1 ||
      change.maxAttachmentsPerMessage > limits.maxAttachmentsPerMessage)
  )
    return 'maxAttachmentsPerMessage: within the server bound';
  return undefined;
}

function publicPart(s: Settings): components['schemas']['Workspace'] {
  const { name, defaultLanguage, timeZone, logoUpdatedAt } = s;
  return { name, defaultLanguage, timeZone, ...(logoUpdatedAt ? { logoUpdatedAt } : {}) };
}

/** Twelve weeks of plausible numbers, ending in the current one. */
function weeks(): Week[] {
  const monday = new Date();
  monday.setUTCHours(0, 0, 0, 0);
  monday.setUTCDate(monday.getUTCDate() - ((monday.getUTCDay() + 6) % 7));
  return Array.from({ length: 12 }, (_, i) => {
    const start = new Date(monday.getTime() - (11 - i) * 7 * 24 * 3600_000);
    return {
      start: start.toISOString(),
      members: 4 + Math.floor(i / 3),
      activeMembers: 2 + (i % 3),
      messages: 40 + ((i * 37) % 90),
      uploadedBytes: ((i * 7) % 5) * 1.5 * mib,
    };
  });
}

/** The logo's PNG with the headers the server sends with an image of it. */
function logoResponse(logo: ArrayBuffer, caching: Record<string, string>): Response {
  return new Response(logo, {
    headers: {
      'Content-Type': 'image/png',
      'X-Content-Type-Options': 'nosniff',
      'Content-Security-Policy': "default-src 'none'; sandbox",
      ...caching,
    },
  });
}

export const workspaceHandlers = [
  http.get('/workspace', ({ response }) => response(200).json(publicPart(state.settings))),
  http.get('/workspace/settings', ({ response }) => response(200).json(state.settings)),
  http.patch('/workspace/settings', async ({ request, response }) => {
    const change = await request.json();
    const problemText = invalid(change);
    if (problemText)
      return response('default').json(problem(422, problemText), {
        status: 422,
      });
    state.settings = {
      ...state.settings,
      ...change,
      ...(change.name ? { name: change.name.trim() } : {}),
    };
    mockRealtime.emit('directory', { type: 'workspace.updated' });
    return response(200).json(state.settings);
  }),
  http.put('/workspace/logo', async ({ request, response }) => {
    state.logo = await request.arrayBuffer();
    state.settings = { ...state.settings, logoUpdatedAt: new Date().toISOString() };
    mockRealtime.emit('directory', { type: 'workspace.updated' });
    return response(200).json(publicPart(state.settings));
  }),
  http.delete('/workspace/logo', ({ response }) => {
    state.logo = undefined;
    const next = { ...state.settings };
    delete next.logoUpdatedAt;
    state.settings = next;
    mockRealtime.emit('directory', { type: 'workspace.updated' });
    return response(204).empty();
  }),
  http.get('/workspace/logo', ({ response }) => {
    if (!state.logo) return response('default').json(problem(404, ''), { status: 404 });
    // The server re-encodes as PNG; the mock serves what it was given.
    return response.untyped(logoResponse(state.logo, { 'Cache-Control': 'public, max-age=86400' }));
  }),
  http.get('/workspace/app-manifest', ({ response }) => {
    const version = state.settings.logoUpdatedAt;
    const src = (icon: string, file: string) =>
      version
        ? `/api/v1/workspace/app-icons/${icon}?v=${encodeURIComponent(version)}`
        : `/icons/${file}.png`;
    const icon = (name: string, size: 192 | 512, purpose: 'any' | 'maskable') => ({
      src: src(name, name),
      sizes: size === 192 ? ('192x192' as const) : ('512x512' as const),
      type: 'image/png' as const,
      purpose,
    });
    const name = state.settings.name;
    const manifest: components['schemas']['AppManifest'] = {
      id: '/',
      name,
      short_name: shortName(name),
      start_url: '/',
      scope: '/',
      display: 'standalone',
      background_color: '#f4efe3',
      theme_color: '#f4efe3',
      icons: [
        icon('icon-192', 192, 'any'),
        icon('icon-512', 512, 'any'),
        icon('maskable-192', 192, 'maskable'),
        icon('maskable-512', 512, 'maskable'),
      ],
    };
    return response.untyped(
      new Response(JSON.stringify(manifest), {
        headers: {
          'Content-Type': 'application/manifest+json',
          'Cache-Control': 'public, no-cache',
          ETag: `"${version ?? 'none'}"`,
        },
      }),
    );
  }),
  http.get('/workspace/app-icons/{icon}', ({ response }) => {
    if (!state.logo) return response('default').json(problem(404, ''), { status: 404 });
    // The server draws each icon from the logo; the mock serves the logo.
    return response.untyped(
      logoResponse(state.logo, {
        'Cache-Control': 'public, no-cache',
        ETag: `"${state.settings.logoUpdatedAt ?? ''}"`,
      }),
    );
  }),
  http.get('/workspace/statistics', ({ response }) =>
    response(200).json({
      timeZone: state.settings.timeZone,
      storedBytes: 42 * mib,
      weeks: weeks(),
    }),
  ),
];
