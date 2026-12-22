// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';
import { bobPng, carlaPng } from './avatarSeed';
import { state as chat, seenByGuest } from '../../chat/mocks/chatState';
import { http } from '../../../mocks/http';
import {
  mockAccounts,
  mockAddable,
  mockDirectable,
  mockAllAccounts,
  mockDirectory,
  mockRemovedAccounts,
  mockRename,
} from '../../identity/mocks/identity';
import { mockRealtime } from '../../../mocks/realtime';
import { problem } from '../../../mocks/problem';
import { pageInOrder } from '../../../mocks/keyset';

type Profile = components['schemas']['Profile'];
type User = components['schemas']['User'];
type Details = Pick<Profile, 'title' | 'pronouns' | 'timeZone' | 'phone'> & {
  emailVisible: boolean;
  timeZoneHidden?: boolean;
  /** The upload, shown over the picture a Google sign-in took. */
  avatar?: Picture;
  google?: Picture;
};
interface Picture {
  version: string;
  bytes: ArrayBuffer;
}

// Profiles for `pnpm dev:mock` and the tests: Bob and Carla have a
// picture, Ada and Devika show initials. The signed-in person changes
// their own; an upload is kept as it came (the server re-encodes it).
const empty: Details = { title: '', pronouns: '', timeZone: '', phone: '', emailVisible: false };
let details = new Map<string, Details>();
let uploads = 0;

const me = () => mockAccounts()[0]?.id ?? '';

/** Starts the profiles over with the demo's; tests call it. */
export function resetProfilesMock() {
  const [, bob, carla, devika] = mockAccounts();
  uploads = 0;
  details = new Map();
  if (bob)
    details.set(bob.id, {
      ...empty,
      title: 'Backend engineer',
      pronouns: 'he/him',
      timeZone: 'America/New_York',
      avatar: { version: 'bob-1', bytes: bobPng },
    });
  if (carla)
    details.set(carla.id, {
      ...empty,
      title: 'Product designer',
      pronouns: 'she/her',
      timeZone: 'Europe/Madrid',
      phone: '+34 910 000 000',
      emailVisible: true,
      avatar: { version: 'carla-1', bytes: carlaPng },
    });
  if (devika)
    details.set(devika.id, { ...empty, title: 'Data scientist', timeZone: 'Asia/Kolkata' });
}
resetProfilesMock();

const detailsOf = (id: string) => details.get(id) ?? empty;

/** The picture shown, as the server: the upload, else Google's. */
const shownOf = (id: string) => {
  const { avatar, google } = detailsOf(id);
  return avatar ?? google;
};

/** Stores the picture a Google sign-in took for a person; tests call it. */
export function mockGooglePicture(id: string, bytes: ArrayBuffer) {
  change({ google: { version: `google-${String((uploads += 1))}`, bytes } }, id);
}

/** The avatar's fields of a profile: its version, and to the person
 * themselves its source. */
function avatarOf(id: string, self: boolean): Pick<Profile, 'avatarVersion' | 'avatarSource'> {
  const { avatar } = detailsOf(id);
  const shown = shownOf(id);
  if (!shown) return {};
  return {
    avatarVersion: shown.version,
    ...(self ? { avatarSource: avatar ? ('upload' as const) : ('signOn' as const) } : {}),
  };
}

/** The time zone, which one may hide from others. */
function zoneOf(id: string, self: boolean): Pick<Profile, 'timeZone' | 'timeZoneHidden'> {
  const { timeZone, timeZoneHidden = false } = detailsOf(id);
  return self ? { timeZone, timeZoneHidden } : { timeZone: timeZoneHidden ? '' : timeZone };
}

function profileOf(id: string): Profile | undefined {
  const user = mockAllAccounts().find((u) => u.id === id && !u.disabled);
  if (!user || seenByGuest()?.has(id) === false) return undefined;
  const { title, pronouns, phone, emailVisible } = detailsOf(id);
  const self = id === me();
  return {
    id,
    kind: user.kind,
    displayName: user.displayName,
    addable: mockAddable(user),
    directable: mockDirectable(user),
    ...(user.role === 'guest' ? { guest: true } : {}),
    title,
    pronouns,
    ...zoneOf(id, self),
    phone,
    ...(user.initials === undefined ? {} : { initials: user.initials }),
    ...(user.managedBy === undefined ? {} : { managedBy: user.managedBy }),
    ...(user.titleManaged ? { titleManaged: true } : {}),
    ...(user.ownerId === undefined ? {} : { ownerId: user.ownerId }),
    ...(user.email && (self || emailVisible) ? { email: user.email } : {}),
    ...(self ? { emailVisible } : {}),
    ...avatarOf(id, self),
  };
}

/** Of an admin's change, what differs from the stored profile: a change
 * of nothing writes nothing, as on the server. */
function differing(stored: Profile, body: { displayName?: string; title?: string }) {
  const displayName = body.displayName?.trim();
  const title = body.title?.trim();
  return {
    displayName: displayName === stored.displayName ? undefined : displayName,
    title: title === stored.title ? undefined : title,
  };
}

/** Why the identity provider refuses an admin's change, if it does. */
function managedOf(user: User, renamed: boolean, retitled: boolean) {
  if (renamed && user.managedBy) return `${user.managedBy} manages the name; change it there`;
  if (retitled && user.titleManaged)
    return `${user.managedBy ?? ''} manages the title; change it there`;
  return undefined;
}

/** Saves a person's details, the signed-in person's unless named, and
 * tells the other browsers. */
function change(update: Partial<Details>, id = me()) {
  details.set(id, { ...detailsOf(id), ...update });
  mockRealtime.emit('directory', { type: 'profile.updated', userId: id });
}

/** An account as the directory shows it. */
function entryOf(u: User) {
  const { id, kind, displayName, initials, disabled } = u;
  const { title } = detailsOf(id);
  const avatar = shownOf(id);
  return {
    id,
    kind,
    displayName,
    addable: !disabled && mockAddable(u),
    directable: !disabled && mockDirectable(u),
    ...(u.ownerId === undefined ? {} : { ownerId: u.ownerId }),
    ...(u.role === 'guest' ? { guest: true } : {}),
    ...(initials === undefined ? {} : { initials }),
    ...(title ? { title } : {}),
    ...(avatar ? { avatarVersion: avatar.version } : {}),
    ...(disabled ? { disabled } : {}),
    ...(u.runtime ? { runtime: u.runtime } : {}),
    ...(u.askable === undefined ? {} : { askable: u.askable }),
    ...(u.askers === undefined ? {} : { askers: u.askers }),
    ...(u.host ? { host: u.host } : {}),
  };
}

const notFound = () => problem(404);

export const profileHandlers = [
  http.get('/directory', ({ query, response }) => {
    const found = mockDirectory(query.get('q'), Number(query.get('limit') ?? 20));
    if (!found) return response('default').json(problem(422), { status: 422 });
    // As the server: a guest finds only the people of its channels.
    const seen = seenByGuest();
    return response(200).json({
      items: found.filter((u) => seen?.has(u.id) !== false).map(entryOf),
      removed: query.get('q') === null ? mockRemovedAccounts() : [],
    });
  }),
  // Disabled accounts too, marked, as the server names them by id.
  http.get('/directory/entries', ({ query, response }) => {
    const ids = new Set(query.getAll('id'));
    if (ids.size === 0 || ids.size > 100)
      return response('default').json(problem(400), { status: 400 });
    return response(200).json({
      items: mockAllAccounts()
        .filter((u) => ids.has(u.id) && seenByGuest()?.has(u.id) !== false)
        .map(entryOf),
      removed: mockRemovedAccounts().filter((id) => ids.has(id)),
    });
  }),
  http.get('/users/{userId}/profile', ({ params, response }) => {
    const profile = profileOf(params.userId);
    return profile
      ? response(200).json(profile)
      : response('default').json(notFound(), { status: 404 });
  }),
  http.patch('/me/profile', async ({ request, response }) => {
    const { displayName, ...rest } = await request.json();
    if (displayName !== undefined) mockRename(me(), displayName.trim());
    change(rest);
    return response(200).json(profileOf(me()) as Profile);
  }),
  // As the server: an admin changes a person's name or title, but what the
  // identity provider manages.
  http.patch('/users/{userId}/profile', async ({ params, request, response }) => {
    const self = mockAccounts()[0];
    if (self?.role !== 'admin') return response('default').json(problem(403), { status: 403 });
    // A disabled account has no profile: 404, as on the server.
    const user = mockAllAccounts().find((u) => u.id === params.userId);
    const stored = user && profileOf(user.id);
    if (!user || !stored) return response('default').json(notFound(), { status: 404 });
    const { displayName, title } = differing(stored, await request.json());
    if (displayName === undefined && title === undefined) return response(200).json(stored);
    const refused = managedOf(user, displayName !== undefined, title !== undefined);
    if (refused) return response('default').json(problem(409, refused), { status: 409 });
    if (displayName !== undefined) mockRename(user.id, displayName);
    change(title === undefined ? {} : { title }, user.id);
    return response(200).json(profileOf(params.userId) as Profile);
  }),
  http.put('/me/avatar', async ({ request, response }) => {
    const bytes = await request.arrayBuffer();
    uploads += 1;
    change({ avatar: { version: `upload-${String(uploads)}`, bytes } });
    return response(200).json(profileOf(me()) as Profile);
  }),
  http.delete('/me/avatar', ({ response }) => {
    // As the server: the upload goes, else the Google picture.
    const rest = { ...detailsOf(me()) };
    if (rest.avatar) delete rest.avatar;
    else delete rest.google;
    details.set(me(), rest);
    mockRealtime.emit('directory', { type: 'profile.updated', userId: me() });
    return response(204).empty();
  }),
  http.get('/users/{userId}/avatar', ({ params, response }) => {
    const avatar = shownOf(params.userId);
    if (!avatar) return response('default').json(notFound(), { status: 404 });
    return response.untyped(
      new Response(avatar.bytes, {
        headers: {
          'Content-Type': 'image/png',
          ETag: `"${avatar.version}"`,
          'Cache-Control': 'private, max-age=31536000, immutable',
          'Content-Disposition': 'inline; filename="avatar.png"',
          'X-Content-Type-Options': 'nosniff',
          'Content-Security-Policy': "default-src 'none'; sandbox",
        },
      }),
    );
  }),
  http.get('/users/{userId}/shared-channels', ({ params, query, response }) => {
    const shared = chat.channels.filter((c) => {
      const members = chat.members.get(c.id);
      return c.kind !== 'direct' && !c.archived && members?.has(me()) && members.has(params.userId);
    });
    return response(200).json(pageInOrder(shared, (c) => c.id, query));
  }),
];
