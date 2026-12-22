// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
// People in the app, as identity/people on the server: a person's page,
// editing one's own profile, one's preferences, and their events.
import type { QueryKey } from '@tanstack/react-query';
import { createRoute, lazyRouteComponent } from '@tanstack/react-router';

import { settingsRoute, signedInRoute } from '../../app/baseRoutes';
import type { RealtimeEvent } from '../../realtime/contract';
import { holdingKey } from '../../realtime/holding';
import { identityKeys } from '../identity';
import type { FeatureManifest } from '../slots';
import { profileKeys } from './queries';

const profileRoute = createRoute({
  getParentRoute: () => signedInRoute,
  path: '/people/$userId',
  component: lazyRouteComponent(() => import('./profile/ProfilePage'), 'ProfileRoute'),
});

const preferencesRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'preferences',
  component: lazyRouteComponent(() => import('./preferences/SettingsPage'), 'SettingsPage'),
});

const editProfileRoute = createRoute({
  getParentRoute: () => settingsRoute,
  path: 'profile',
  component: lazyRouteComponent(() => import('./profile/EditProfilePage'), 'EditProfilePage'),
});

/** Preferences changed on another device change those of this one. A
 * profile changes that profile with its directory entry (profileKeys.entry),
 * which names and avatars everywhere come from, and only the searches of
 * the directory, and who one is, that show the person; without a userId,
 * every profile. A new account is in no list yet: every search and every
 * profile may show it. */
function peopleEventKeys(event: RealtimeEvent): QueryKey[] | undefined {
  if (event.type === 'preferences.changed') return [identityKeys.preferences];
  // An agent's runtime, which its badge and the mention list read from its
  // entry, changed with its opt-in or webhook (ADR 0040).
  if (event.type === 'agent_runtime.changed')
    return event.userId
      ? [holdingKey(identityKeys.directory, event.userId), profileKeys.profile(event.userId)]
      : [];
  if (event.type === 'profile.updated' && event.userId)
    return [
      holdingKey(identityKeys.directory, event.userId),
      holdingKey(identityKeys.me, event.userId),
      profileKeys.profile(event.userId),
    ];
  if (event.type !== 'profile.updated' && event.type !== 'account.created') return undefined;
  return [
    identityKeys.directory,
    identityKeys.me,
    event.userId ? profileKeys.profile(event.userId) : profileKeys.all,
  ];
}

export const people = {
  routes: [profileRoute],
  settings: [
    { group: 'account', label: 'sections.settings.profile', route: editProfileRoute, guests: true },
    {
      group: 'account',
      label: 'sections.settings.preferences',
      route: preferencesRoute,
      guests: true,
    },
  ],
  // The offer to follow the device's time zone.
  notices: [
    lazyRouteComponent(() => import('./preferences/region/TimeZoneOffer'), 'TimeZoneOffer'),
  ],
  // A time zone for a profile without one.
  background: [
    lazyRouteComponent(() => import('./preferences/region/TakeTimeZone'), 'TakeTimeZone'),
  ],
  realtime: { keys: peopleEventKeys },
  mocks: import.meta.env.MODE === 'production' ? undefined : () => import('./mocks'),
} satisfies FeatureManifest;
