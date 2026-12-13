// SPDX-License-Identifier: LicenseRef-PolyForm-Internal-Use-1.0.0
import type { components } from '../../../api/schema.gen';

type Server = components['schemas']['ConnectorServer'];
type Connection = components['schemas']['ConnectorConnection'];

// Google, the built-in connector, as the server has it: its catalog entry
// comes with Aiyori, and a person connects one or more accounts with what
// they let Aiyori use. The mock's Google grants every access asked for;
// the account is Ada's work address, then her private one, then a third,
// unless the sign-in named one to add accesses to.

/** What the catalog offers of Google, in the order the settings show it. */
export const googleAccesses = [
  'calendar',
  'calendarDetails',
  'calendarWrite',
  'drive',
  'driveWrite',
  'documents',
  'personalMail',
  'personalMailDrafts',
  'personalMailSend',
  'personalMailModify',
];

/** Google's catalog entry, on until an admin turns it off. */
export const googleServer = (createdBy: string, createdAt: string): Server => ({
  id: '0193f2a0-0000-7000-8000-00000000600e',
  name: 'google',
  title: 'Google',
  description: 'Video calls, calendar, Drive, documents and mail of your Google accounts',
  url: '',
  kind: 'builtin',
  auth: 'oauth',
  scopes: [],
  accesses: googleAccesses,
  channelsUseOrganization: false,
  enabled: true,
  ownApps: true,
  redirectUri: `${window.location.origin}/connectors/callback`,
  createdBy,
  createdAt,
});

/** The addresses Google signs in with, in turn. */
const addresses = ['ada@example.org', 'ada@example.net', 'ada.club@example.net'];

/** The account a sign-in connects: the one named, else the next of Ada's
 * not connected yet. */
export function accountFor(named: string | undefined, connected: Connection[]): string {
  if (named) return named;
  return addresses.find((a) => !connected.some((c) => c.account === a)) ?? addresses[0] ?? '';
}

/** A person's connection after a Google sign-in: what they let Aiyori use
 * before and what they asked for now, which the mock's Google grants. */
export function googleConnection(
  base: Omit<Connection, 'accesses' | 'granted' | 'scopes'>,
  before: Connection | undefined,
  asked: readonly string[],
): Connection {
  const granted = [...new Set([...(before?.granted ?? []), ...asked])].sort();
  const accesses = [...new Set([...(before?.accesses ?? []), ...asked])].sort();
  return { ...base, accesses, granted, scopes: ['openid', 'email', ...granted].join(' ') };
}
